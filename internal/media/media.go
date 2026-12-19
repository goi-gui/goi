//go:build !ios

// Package media decodes audio and video with the ffmpeg command line tool.
//
// ffmpeg is the only decoder the framework needs: it covers every container and
// codec a desktop app meets, it is available on Linux, macOS and Windows, and
// running it as a child process keeps the decoder out of the framework.
// platform layer. A machine without ffmpeg still runs an app: the components
// report a missing backend instead of failing the frame.
//
// The two decoders here are deliberately dumb: they stream raw bytes at a fixed
// rate and let the caller decide what is late. That is what keeps a video from
// slowing the UI down — a frame the painter never asked for is dropped instead
// of queued.
package media

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrNoFFmpeg is returned when no ffmpeg binary can be found. An app that shows
// a player should surface it and carry on; nothing else needs ffmpeg.
var ErrNoFFmpeg = errors.New(`media: ffmpeg not found; install it, or point the GOI_FFMPEG environment variable at the binary`)

// Info describes one media file.
type Info struct {
	Width, Height int
	// FPS is the video frame rate; 0 for an audio-only file.
	FPS float64
	// Duration is the length of the file, or 0 when the container does not say.
	Duration time.Duration
	HasVideo bool
	HasAudio bool
	// AudioTracks is how many audio streams the file carries, which is what a
	// player offers as a choice. A file has 1 when it has sound, 0 when not.
	AudioTracks int
}

// IsLive reports whether the source is a live feed: a network stream with no
// length. A file with no duration is unusual enough that "network and no
// duration" is the right test for "cannot be seeked, has no end".
func (i Info) IsLive(src string) bool { return i.Duration <= 0 && IsURL(src) }

// IsURL reports whether src is opened by ffmpeg itself — a network stream or
// another protocol — rather than read from this machine. `file://` and the
// design's own `goi://` name local assets and are not streams.
func IsURL(src string) bool {
	m := schemeRe.FindStringSubmatch(src)
	if m == nil {
		return false
	}
	s := strings.ToLower(m[1])
	return s != "file" && s != "goi"
}

// IsHLS reports whether src is an HLS playlist, which is the only live format
// that accepts the start-index option.
func IsHLS(src string) bool {
	u := strings.ToLower(src)
	if i := strings.IndexByte(u, '?'); i >= 0 {
		u = u[:i]
	}
	return strings.HasSuffix(u, ".m3u8") || strings.HasSuffix(u, ".m3u")
}

// netArgs are the options an http(s) source needs to survive a flaky network.
// They are http-protocol options, so they are only added for such a URL; every
// other protocol rejects them.
func netArgs(src string) []string {
	if !strings.HasPrefix(strings.ToLower(src), "http") {
		return nil
	}
	return []string{
		"-reconnect", "1",
		"-reconnect_streamed", "1",
		"-reconnect_delay_max", "5",
	}
}

// httpArgs adds the option that makes a segment fetch fail instead of hanging:
// a ten second read timeout. ffmpeg rejects the whole input when it does not
// know an option, so this list only holds options a current ffmpeg has —
// http_persistent, which used to be here, no longer exists and made every http
// source fail to open.
func httpArgs(src string) []string {
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		return nil
	}
	return []string{"-rw_timeout", "10000000"}
}

// refererArgs passes the design's Referer header to an HTTP input, which some
// CDNs require before serving a stream.
func refererArgs(src, referer string) []string {
	if referer == "" || (!strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://")) {
		return nil
	}
	return []string{"-referer", referer}
}

var (
	lookOnce sync.Once
	ffmpegAt string
)

// FFmpeg returns the ffmpeg binary to run: GOI_FFMPEG when it names one, else the
// first ffmpeg on PATH.
func FFmpeg() (string, error) {
	lookOnce.Do(func() {
		if p := os.Getenv("GOI_FFMPEG"); p != "" {
			if _, err := os.Stat(p); err == nil {
				ffmpegAt = p
				return
			}
		}
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			ffmpegAt = p
		}
	})
	if ffmpegAt == "" {
		return "", ErrNoFFmpeg
	}
	return ffmpegAt, nil
}

// Available reports whether an ffmpeg binary was found.
func Available() bool {
	_, err := FFmpeg()
	return err == nil
}

// probeTimeout bounds the banner read, which ffmpeg prints and then exits. A
// network stream may need a few seconds before it says anything, so it gets a
// longer grace than a file, whose banner is instant.
const (
	probeTimeout     = 10 * time.Second
	streamProbeLimit = 30 * time.Second
)

// stderrTailBytes is how much of ffmpeg's error output a decoder keeps. The
// message is on the last line, and a faulty live stream writes one per segment:
// keeping all of it would grow for as long as the stream is open.
const stderrTailBytes = 4 << 10

// stderrTail is a writer that keeps only its last stderrTailBytes. ffmpeg
// writes from its own goroutine while a read may ask for the message, so the
// buffer is guarded.
type stderrTail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *stderrTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - stderrTailBytes; extra > 0 {
		t.buf = append(t.buf[:0], t.buf[extra:]...)
	}
	t.mu.Unlock()
	return len(p), nil
}

func (t *stderrTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

var (
	durationRe = regexp.MustCompile(`Duration:\s*(\d+):(\d+):(\d+(?:\.\d+)?)`)
	videoRe    = regexp.MustCompile(`Stream #\d+:\d+(?:\[[^\]]*\])?.*?: Video: .*?(\d{2,5})x(\d{2,5})`)
	schemeRe   = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.\-]*)://`)
	fpsRe      = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*fps`)
	audioRe    = regexp.MustCompile(`Stream #\d+:\d+(?:\[[^\]]*\])?.*?: Audio: `)
)

// Probe reads the stream properties from ffmpeg's banner. It is one short-lived
// process per file, run once when a media node loads.
func Probe(src, referer string) (Info, error) {
	bin, err := FFmpeg()
	if err != nil {
		return Info{}, err
	}
	args := []string{"-nostdin", "-hide_banner"}
	if IsURL(src) {
		// A network stream keeps its input open, so it gets an output that
		// stops at once; the input banner is already printed after the stream
		// is opened. A short analyze window avoids downloading seconds of a
		// live feed before the player can start.
		args = append(args, "-analyzeduration", "1000000", "-probesize", "500000")
		args = append(args, refererArgs(src, referer)...)
		args = append(args, "-i", src, "-t", "0", "-f", "null", "-")
	} else {
		args = append(args, "-i", src)
	}
	cmd := exec.Command(bin, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	limit := probeTimeout
	if IsURL(src) {
		limit = streamProbeLimit
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Run()
		close(done)
	}()
	timedOut := false
	select {
	case <-done:
	case <-time.After(limit):
		timedOut = true
		_ = cmd.Process.Kill()
		<-done
	}
	text := stderr.String()
	var info Info
	if m := durationRe.FindStringSubmatch(text); m != nil {
		h, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		sec, _ := strconv.ParseFloat(m[3], 64)
		info.Duration = time.Duration((float64(h*3600+min*60) + sec) * float64(time.Second))
	}
	if m := videoRe.FindStringSubmatch(text); m != nil {
		info.Width, _ = strconv.Atoi(m[1])
		info.Height, _ = strconv.Atoi(m[2])
		info.HasVideo = info.Width > 0 && info.Height > 0
		if f := fpsRe.FindStringSubmatch(text); f != nil {
			info.FPS, _ = strconv.ParseFloat(f[1], 64)
		}
	}
	info.AudioTracks = len(audioRe.FindAllString(text, -1))
	info.HasAudio = info.AudioTracks > 0
	if !info.HasVideo && !info.HasAudio {
		if timedOut {
			return Info{}, fmt.Errorf("media: %s: no answer after %s", filepath.Base(src), limit)
		}
		// ffmpeg writes the reason in its banner.
		msg := firstLine(text)
		if msg == "" {
			msg = "no audio or video stream"
		}
		return Info{}, fmt.Errorf("media: %s: %s", filepath.Base(src), msg)
	}
	return info, nil
}

// firstLine returns the banner line that explains a failure ("No such file…").
// Progress chatter — a network source prints every playlist it opens — is not a
// failure, so those lines are skipped.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "",
			strings.HasPrefix(line, "ffmpeg version"),
			strings.HasPrefix(line, "built with"),
			strings.HasPrefix(line, "configuration:"),
			strings.HasPrefix(line, "lib"),
			strings.Contains(line, "] Opening '"),
			strings.HasPrefix(line, "Input #"),
			strings.HasPrefix(line, "Output #"),
			strings.HasPrefix(line, "Metadata:"),
			strings.HasPrefix(line, "Stream #"):
			continue
		}
		return line
	}
	return ""
}

// Video streams raw RGBA frames of exactly W by H pixels.
type Video struct {
	cmd *exec.Cmd
	out io.ReadCloser
	// W, H and FrameBytes are the decoded frame size.
	W, H       int
	FrameBytes int
	info       Info
	stderr     *stderrTail
	closeOnce  sync.Once
	// readTimeout bounds a read that is stuck on the network; a live pump sets
	// it so a decoder waiting forever for a segment can be reopened.
	readTimeout time.Duration
}

// OpenVideo starts decoding src at w by h, from offset. A zero offset starts at
// the beginning. hw asks ffmpeg for hardware decoding; the caller falls back by
// opening again without it, because a machine, a driver or a codec may refuse.
// behind asks an HLS feed to start a few segments back from the live edge, which
// is what gives the player a backlog to play through. live paces a network
// source at its native rate instead of reading ahead: an HLS playlist publishes
// a whole segment at a time, and without this ffmpeg decodes the backlog as fast
// as the network allows, fills the small byte-capped queue in a fraction of a
// second, and then has nowhere to put the next segment — the picture freezes
// between playlist refreshes while the sound keeps real time.
func OpenVideo(src string, w, h int, offset time.Duration, hw, behind, live bool, referer string) (*Video, error) {
	bin, err := FFmpeg()
	if err != nil {
		return nil, err
	}
	if w < 2 || h < 2 {
		return nil, fmt.Errorf("media: video size %dx%d is too small", w, h)
	}
	w &^= 1 // yuv420 wants even dimensions; rgba does not care, but the scaler does
	h &^= 1
	args := videoArgs(src, w, h, offset, hw, behind, live, referer)
	cmd := exec.Command(bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	stderr := &stderrTail{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	return &Video{cmd: cmd, out: stdout, W: w, H: h, FrameBytes: w * h * 4, stderr: stderr}, nil
}

// inputArgs builds the ffmpeg options that open src at the right place for a
// decoder. Every decoder, single-stream or combined, starts from this so a live
// feed is opened the same way on every path.
func inputArgs(src, referer string, offset time.Duration, hw, behind, live bool) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	// A network source that drops should reconnect itself: without this a dead
	// socket freezes the picture until the player is reopened.
	args = append(args, netArgs(src)...)
	args = append(args, httpArgs(src)...)
	args = append(args, refererArgs(src, referer)...)
	if IsURL(src) {
		// The default five-second analyze reads several seconds of a live feed
		// before the first output packet. One to two seconds is enough to find
		// the streams and cuts the startup wait.
		args = append(args, "-analyzeduration", "1500000", "-probesize", "1000000")
	}
	if live && IsURL(src) {
		// Pacing an HLS input at its native rate keeps the decoder from using
		// the whole buffer on one playlist burst. The player still starts behind
		// the live edge, so there is a segment in hand when playback begins.
		args = append(args, "-re")
	}
	if behind && IsHLS(src) {
		// Without this ffmpeg stays pinned to the live edge and can only deliver
		// what the playlist has published, so the picture is always one segment
		// away from a freeze. Two segments back gives it a backlog without -3's
		// start mismatch on playlists whose audio timestamps precede video: at
		// -3 ffmpeg began video a whole segment earlier than audio, starving the
		// sound and stalling the picture.
		args = append(args, "-live_start_index", "-2")
	}
	if hw {
		// "auto" asks for whatever the platform offers (VideoToolbox, D3D11,
		// VAAPI, NVDEC) and falls back to software when the device cannot be
		// opened. Frames are downloaded to system memory for the rgba output.
		args = append(args, "-hwaccel", "auto")
	}
	if offset > 0 {
		args = append(args, "-ss", strconv.FormatFloat(offset.Seconds(), 'f', 3, 64))
	}
	return append(args, "-i", src)
}

// videoArgs builds the ffmpeg command line for one video decoder.
func videoArgs(src string, w, h int, offset time.Duration, hw, behind, live bool, referer string) []string {
	return append(inputArgs(src, referer, offset, hw, behind, live),
		"-an",
		"-vf", fmt.Sprintf("scale=%d:%d", w, h),
		"-f", "rawvideo", "-pix_fmt", "rgba",
		"pipe:1",
	)
}

// Info returns the stream properties a previous Probe found.
func (v *Video) Info() Info { return v.info }

// SetInfo records the probe result, so a caller can keep the duration and the
// frame rate next to the decoder.
func (v *Video) SetInfo(i Info) { v.info = i }

// Stderr returns the decoder's error output. A process that produced no frames
// and exited cleanly explains itself here — a build without an encoder, a codec
// it cannot run — which is otherwise indistinguishable from an empty file.
func (v *Video) Stderr() string { return strings.TrimSpace(v.stderr.String()) }

// SetReadTimeout makes a read that produces nothing fail after d, so a live
// pump can reopen a decoder stuck on a segment fetch. Zero keeps reads
// unbounded, which is what a file wants.
func (v *Video) SetReadTimeout(d time.Duration) { v.readTimeout = d }

// setReadDeadline arms a read timeout on a decoder pipe. The pipe from
// exec.StdoutPipe is pollable, so a stalled read returns os.ErrDeadlineExceeded
// instead of blocking the pump forever.
func setReadDeadline(r io.Reader, d time.Duration) {
	if d <= 0 {
		return
	}
	if x, ok := r.(interface{ SetReadDeadline(time.Time) error }); ok {
		_ = x.SetReadDeadline(time.Now().Add(d))
	}
}

// Read fills p with one frame. It returns io.EOF at the end of the file and
// io.ErrUnexpectedEOF when the decoder stopped in the middle of a frame.
func (v *Video) Read(p []byte) (int, error) {
	if len(p) < v.FrameBytes {
		return 0, fmt.Errorf("media: frame buffer is %d bytes, want %d", len(p), v.FrameBytes)
	}
	setReadDeadline(v.out, v.readTimeout)
	n, err := io.ReadFull(v.out, p[:v.FrameBytes])
	if err == io.EOF {
		return 0, io.EOF
	}
	if err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return n, fmt.Errorf("media: decoder stalled: %w", err)
		}
		// A killed process is a seek or a stop, not a decode failure.
		if msg := strings.TrimSpace(v.stderr.String()); msg != "" {
			return n, fmt.Errorf("media: %s", firstLine(msg))
		}
		return n, io.ErrUnexpectedEOF
	}
	return n, nil
}

// Close stops the decoder and reaps the process.
func (v *Video) Close() error {
	var err error
	v.closeOnce.Do(func() {
		if v.out != nil {
			_ = v.out.Close()
		}
		if v.cmd != nil && v.cmd.Process != nil {
			_ = v.cmd.Process.Kill()
		}
		if v.cmd != nil {
			err = v.cmd.Wait()
		}
	})
	return err
}

// PCM streams little-endian signed 16-bit samples.
type PCM struct {
	cmd       *exec.Cmd
	out       io.ReadCloser
	buf       *bufio.Reader
	Rate      int
	Channels  int
	stderr    *stderrTail
	closeOnce sync.Once
	// readTimeout is the live pump's stall bound, like Video's.
	readTimeout time.Duration
}

// OpenPCM starts decoding the audio of src at rate and channels, from offset.
// track selects the audio stream, 0 being the first, which is how a film's
// language tracks are offered.
func OpenPCM(src string, rate, channels int, offset time.Duration, track int, referer string) (*PCM, error) {
	bin, err := FFmpeg()
	if err != nil {
		return nil, err
	}
	if rate <= 0 {
		rate = 48000
	}
	if channels <= 0 {
		channels = 2
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	args = append(args, httpArgs(src)...)
	args = append(args, refererArgs(src, referer)...)
	if offset > 0 {
		args = append(args, "-ss", strconv.FormatFloat(offset.Seconds(), 'f', 3, 64))
	}
	mapArg := "0:a:0"
	if track > 0 {
		mapArg = "0:a:" + strconv.Itoa(track)
	}
	args = append(args,
		"-i", src,
		"-vn",
		"-map", mapArg,
		"-f", "s16le",
		"-acodec", "pcm_s16le",
		"-ar", strconv.Itoa(rate),
		"-ac", strconv.Itoa(channels),
		"pipe:1",
	)
	cmd := exec.Command(bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	stderr := &stderrTail{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("media: %w", err)
	}
	return &PCM{cmd: cmd, out: stdout, buf: bufio.NewReaderSize(stdout, 64*1024),
		Rate: rate, Channels: channels, stderr: stderr}, nil
}

// SetReadTimeout makes a read that produces nothing fail after d, so a live
// pump can reopen a sound decoder stuck on a segment fetch.
func (p *PCM) SetReadTimeout(d time.Duration) { p.readTimeout = d }

// Stderr returns the sound decoder's error output, for a run that produced no
// samples.
func (p *PCM) Stderr() string { return strings.TrimSpace(p.stderr.String()) }

// Read fills b with samples. It blocks until the buffer is full, so a caller
// always hands the audio device whole chunks; the end of the file comes back as
// a short read.
func (p *PCM) Read(b []byte) (int, error) {
	setReadDeadline(p.out, p.readTimeout)
	return io.ReadFull(p.buf, b)
}

// Close stops the decoder and reaps the process.
func (p *PCM) Close() error {
	var err error
	p.closeOnce.Do(func() {
		if p.out != nil {
			_ = p.out.Close()
		}
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		if p.cmd != nil {
			err = p.cmd.Wait()
		}
	})
	return err
}
