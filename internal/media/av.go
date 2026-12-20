//go:build !ios

package media

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AV decodes picture and sound from one ffmpeg process, so a live feed uses one
// connection and one timeline for both. Two separate decoders could start at
// different segments or reconnect apart, which no amount of pacing could make
// lip-synced. Each output writes raw bytes to a loopback TCP connection: ffmpeg
// has no second stdout, and extra file descriptors are not portable to Windows.
type AV struct {
	cmd           *exec.Cmd
	videoListener net.Listener
	audioListener net.Listener
	videoCh       <-chan tcpAccept
	audioCh       <-chan tcpAccept
	connMu        sync.Mutex
	closed        bool
	videoConn     net.Conn
	audioConn     net.Conn
	audioBuf      *bufio.Reader

	W, H       int
	FrameBytes int
	Rate       int
	Channels   int

	stderr      *stderrTail
	closeOnce   sync.Once
	acceptWG    sync.WaitGroup
	done        chan struct{}
	waitErr     error
	readTimeout time.Duration
}

type tcpAccept struct {
	conn net.Conn
	err  error
}

// CombinedSupported reports whether one decoder can supply both streams. iOS
// uses AVFoundation, whose video and audio readers are opened jointly by the
// player instead.
func CombinedSupported() bool { return true }

// OpenAV starts one ffmpeg process for the video at w by h and the audio at rate
// and channels. track selects the audio stream, 0 being the first, and fps is
// the nominal picture rate used to resample live video to uniform frame times.
// It returns before the streams connect so the caller can still cancel a
// stalled open.
func OpenAV(src string, w, h, rate, channels int, offset time.Duration, hw, behind, live bool, track int, fps float64, referer string) (*AV, error) {
	bin, err := FFmpeg()
	if err != nil {
		return nil, err
	}
	if w < 2 || h < 2 {
		return nil, fmt.Errorf("media: video size %dx%d is too small", w, h)
	}
	if rate <= 0 {
		rate = 48000
	}
	if channels <= 0 {
		channels = 2
	}
	w &^= 1
	h &^= 1
	videoListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	audioListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = videoListener.Close()
		return nil, fmt.Errorf("media: %w", err)
	}
	videoURL := "tcp://" + videoListener.Addr().String()
	audioURL := "tcp://" + audioListener.Addr().String()
	args := avArgs(src, w, h, rate, channels, offset, hw, behind, live, track, fps, referer, videoURL, audioURL)
	cmd := exec.Command(bin, args...)
	stderr := &stderrTail{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = videoListener.Close()
		_ = audioListener.Close()
		return nil, fmt.Errorf("media: %w", err)
	}
	a := &AV{
		cmd:           cmd,
		videoListener: videoListener,
		audioListener: audioListener,
		W:             w,
		H:             h,
		FrameBytes:    w * h * 4,
		Rate:          rate,
		Channels:      channels,
		stderr:        stderr,
		done:          make(chan struct{}),
	}
	a.videoCh = a.acceptTCP(videoListener)
	a.audioCh = a.acceptTCP(audioListener)
	go func() {
		a.waitErr = cmd.Wait()
		close(a.done)
	}()
	return a, nil
}

func (a *AV) acceptTCP(l net.Listener) <-chan tcpAccept {
	ch := make(chan tcpAccept, 1)
	a.acceptWG.Add(1)
	go func() {
		defer a.acceptWG.Done()
		c, err := l.Accept()
		_ = l.Close()
		if err != nil {
			ch <- tcpAccept{err: err}
			return
		}
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		a.connMu.Lock()
		closed := a.closed
		a.connMu.Unlock()
		if closed {
			_ = c.Close()
			ch <- tcpAccept{err: io.EOF}
			return
		}
		ch <- tcpAccept{conn: c}
	}()
	return ch
}

// avArgs builds the ffmpeg command line for the combined decoder: two raw
// outputs in one process, so demuxing and packet order share one timeline.
// The bounded frame queue is the pace, not -re: pacing by wall clock left the
// cushion only half full, while blocking the output fills it so segment gaps
// and network jitter do not starve the picture. The fps filter resamples to
// the nominal rate, so a stream whose banner reports 25 fps but delivers 23.5
// still advances one uniform frame period per shown frame instead of drifting
// ahead of the sound.
func avArgs(src string, w, h, rate, channels int, offset time.Duration, hw, behind, live bool, track int, fps float64, referer, videoURL, audioURL string) []string {
	args := inputArgs(src, referer, offset, hw, behind, false)
	mapArg := "0:a:0"
	if track > 0 {
		mapArg = "0:a:" + strconv.Itoa(track)
	}
	videoFilter := fmt.Sprintf("scale=%d:%d", w, h)
	if live && fps > 0 {
		videoFilter = fmt.Sprintf("fps=%s,scale=%d:%d", strconv.FormatFloat(fps, 'f', -1, 64), w, h)
	}
	return append(args,
		"-map", "0:v:0", "-an",
		"-vf", videoFilter,
		"-f", "rawvideo", "-pix_fmt", "rgba", videoURL,
		"-map", mapArg, "-vn",
		"-f", "s16le", "-acodec", "pcm_s16le",
		"-ar", strconv.Itoa(rate), "-ac", strconv.Itoa(channels), audioURL,
	)
}

// SetReadTimeout bounds a read that produces no bytes, so a stalled live
// decoder is reopened.
func (a *AV) SetReadTimeout(d time.Duration) { a.readTimeout = d }

// Stderr returns the decoder's error output.
func (a *AV) Stderr() string { return strings.TrimSpace(a.stderr.String()) }

func (a *AV) waitConn(ch <-chan tcpAccept, slot *net.Conn) (net.Conn, error) {
	a.connMu.Lock()
	if *slot != nil {
		c := *slot
		a.connMu.Unlock()
		return c, nil
	}
	if a.closed {
		a.connMu.Unlock()
		return nil, io.EOF
	}
	a.connMu.Unlock()
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		a.connMu.Lock()
		if a.closed {
			a.connMu.Unlock()
			_ = r.conn.Close()
			return nil, io.EOF
		}
		*slot = r.conn
		a.connMu.Unlock()
		return r.conn, nil
	case <-a.done:
		if msg := strings.TrimSpace(a.stderr.String()); msg != "" {
			return nil, fmt.Errorf("media: %s", firstLine(msg))
		}
		return nil, io.EOF
	}
}

// ReadVideo fills b with one RGBA frame.
func (a *AV) ReadVideo(b []byte) (int, error) {
	if len(b) < a.FrameBytes {
		return 0, fmt.Errorf("media: frame buffer is %d bytes, want %d", len(b), a.FrameBytes)
	}
	conn, err := a.waitConn(a.videoCh, &a.videoConn)
	if err != nil {
		return 0, err
	}
	if a.readTimeout > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(a.readTimeout))
	}
	n, err := io.ReadFull(conn, b[:a.FrameBytes])
	return n, avReadError(err)
}

// ReadAudio fills b with little-endian signed 16-bit PCM.
func (a *AV) ReadAudio(b []byte) (int, error) {
	conn, err := a.waitConn(a.audioCh, &a.audioConn)
	if err != nil {
		return 0, err
	}
	a.connMu.Lock()
	if a.audioBuf == nil {
		a.audioBuf = bufio.NewReaderSize(conn, 64*1024)
	}
	buf := a.audioBuf
	a.connMu.Unlock()
	if a.readTimeout > 0 {
		_ = conn.SetReadDeadline(time.Now().Add(a.readTimeout))
	}
	n, err := io.ReadFull(buf, b)
	return n, avReadError(err)
}

func avReadError(err error) error {
	if err == nil || err == io.EOF {
		return err
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fmt.Errorf("media: decoder stalled: %w", err)
	}
	return err
}

// Close stops the decoder and reaps the process. It is safe to call from the
// stop watcher while a reader is blocked.
func (a *AV) Close() error {
	var err error
	a.closeOnce.Do(func() {
		_ = a.videoListener.Close()
		_ = a.audioListener.Close()
		a.connMu.Lock()
		a.closed = true
		vc, ac := a.videoConn, a.audioConn
		a.connMu.Unlock()
		if vc != nil {
			_ = vc.Close()
		}
		if ac != nil {
			_ = ac.Close()
		}
		if a.cmd != nil && a.cmd.Process != nil {
			_ = a.cmd.Process.Kill()
		}
		if a.done != nil {
			<-a.done
		}
		a.acceptWG.Wait()
		for _, ch := range []<-chan tcpAccept{a.videoCh, a.audioCh} {
			select {
			case r := <-ch:
				if r.conn != nil {
					_ = r.conn.Close()
				}
			default:
			}
		}
		err = a.waitErr
	})
	return err
}
