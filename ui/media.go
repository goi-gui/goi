//go:build !js

package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/media"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// Media playback is split in two so the UI never waits for a decoder:
//
//   - a pump goroutine owns the ffmpeg process and fills a bounded queue;
//   - the frame loop takes from that queue when the clock says a frame is due.
//
// The queue is what "buffering" means here, and it is deliberately small: the
// player stays `buffer` seconds ahead, capped by a byte budget, so a long film
// never lands in RAM while a slow disk or a slow network still has room to
// breathe. When the queue is full the pump blocks, which is how backpressure
// works without a scheduler of our own.

const (
	// maxBufferSeconds caps the property: a minute of video in RAM is a bug,
	// not a feature.
	maxBufferSeconds = 10.0

	// audioRate and audioChannels are the format every decoder converts to, so
	// one device serves an mp3 and a 48 kHz film alike.
	audioRate     = 48000
	audioChannels = 2
	// Video and audio byte budgets. A buffer is measured in seconds, but memory
	// is what runs out, so the seconds are clamped to these.
	maxVideoBufferBytes = 16 << 20
	// maxLiveBufferBytes is the same budget for a live feed. A feed arrives in
	// segments with gaps between them, and opening the next HLS segment can
	// pause the decoder for a couple of seconds even on a fast connection: at
	// 720p a 32 MB queue held only ~0.3 s and 128 MB ~1.4 s, both shorter than
	// that pause. 256 MB holds nearly three seconds at 720p and the design's
	// full four seconds at lower resolutions.
	maxLiveBufferBytes = 256 << 20
	// minVideoFrames keeps a buffer useful at a low frame rate.
	minVideoFrames = 2
	// reserveSeconds is the cushion a live player keeps: the depth it steers
	// back to when the feed hands over segments with gaps between them.
	reserveSeconds = 3.0
	// liveStartSeconds is how little picture is gathered before the first frame
	// shows. The combined decoder keeps filling its queue while the picture
	// plays, so waiting for the whole cushion only added startup latency.
	liveStartSeconds = 0.25
	// liveDefaultBuffer is the default for a live feed. An HLS or DASH source
	// hands over a whole segment at a time and then waits, so 1.5 seconds cannot
	// cover the gap between two segments: the picture drains its queue and
	// freezes until the next one lands. Three seconds spans a segment plus the
	// playlist refresh, which is what makes the picture continuous.
	liveDefaultBuffer = 4.0
	// liveRetry is how long a dropped live feed is left alone before the
	// decoder is reopened; short enough to be a blink, long enough not to spin
	// on a server that is refusing the connection.
	liveRetry = time.Second
	// audioGateWait bounds how long the sound waits for a picture that never
	// arrives, so a stream the probe called video but decodes no frame is still
	// heard instead of staying silent.
	audioGateWait = 5 * time.Second
	// decoderStallTimeout reopens a live decoder that has produced nothing for
	// this long. A segment fetch can hang on the network, and the audio and
	// video decoders are separate connections: without this the sound keeps
	// playing while the picture stays frozen for good.
	//
	// It has to outlast a healthy HLS gap. Segments can be ten seconds long and
	// the playlist refreshes on the same order, so a five-second deadline killed
	// decoders that were merely waiting for the next segment and restarted them
	// behind the live edge. Twenty seconds covers the common target durations.
	decoderStallTimeout = 20 * time.Second
	// liveDrift is how far the sound may lead the shown frame on a live feed
	// before the picture skips ahead instead of playing the backlog late. A
	// network dip leaves stale frames queued while the device keeps playing;
	// past this guard the picture jumps to the frame nearest the sound.
	liveDrift = 300 * time.Millisecond
)

// mediaPlayer is one running decoder for one node.
type mediaPlayer struct {
	node tree.Node
	m    *tree.Media

	src     string
	referer string
	info    media.Info

	// frame is the current video frame, which is also what the node paints.
	frame *img.Data
	// canvas is the RGBA buffer the node paints, at the decoded size.
	// frameAt is when the next frame is due, from the wall clock.
	nextFrame time.Time

	// audio is the playback device; nil when the file has no sound or the
	// machine has none.
	audio *platform.AudioStream
	// audioQueued is every byte handed to the device, guarded by mu. The
	// device's played position is this minus what it still holds, which is the
	// master clock for a live picture.
	audioQueued int64
	// gated holds the device paused until the first picture is ready, so a
	// decoder that opens faster than the other cannot start playback ahead.
	gated bool
	// audioDead is set when the pump stops without leaving sound, so a gate
	// waiting for it does not wait forever.
	audioDead bool
	// audioStop ends the audio pump alone, which is what a track switch needs:
	// the picture keeps playing while the sound is reopened elsewhere.
	audioStop chan struct{}
	audioWG   sync.WaitGroup
	// track is the audio stream the pump is decoding. Only the UI goroutine
	// changes it; the pump is handed its index when it starts.
	track int
	// hardware is the decoder mode the running pump last used, published to the
	// node from the UI goroutine so paint never reads a field another goroutine
	// writes.
	hardware bool

	// budget is how many bytes this player may hold in buffered frames; zero
	// uses the defaults above. A 1080p frame is 8 MB, so this is what the
	// design's `buffer` seconds cost.
	budget int

	// Buffered frames. The pump decodes into a buffer from free and sends it to
	// frames; the UI takes from frames and hands the buffer back. Sending on a
	// full channel blocks, which is the whole flow control.
	frames chan []byte
	free   chan []byte

	mu      sync.Mutex
	ended   bool
	failure error
	stop    chan struct{}
	wg      sync.WaitGroup

	// opened is the offset the decoder started at, which a seek changes.
	opened time.Duration
	// buffer is the queue depth in seconds, from the design.
	buffer float64
	// live is a feed with no length: its decoder is retried after a drop, and
	// the newest frame is preferred over the oldest.
	live bool
	// combined is a live video with sound that decodes both from one ffmpeg
	// process, so both share a connection and a timeline.
	combined bool
	// av is the running combined decoder, for a track switch to interrupt it,
	// and restartAV tells its pump to reopen without the retry delay.
	av        *media.AV
	restartAV bool
	// behind is whether to ask an HLS feed to start behind the live edge; it
	// drops to false when the demuxer refuses the option.
	behind bool
	// hw is whether to ask ffmpeg for hardware decoding. It drops to false when
	// the attempt produced no frame, which is the fallback to software.
	hw bool
	// volume/muted are applied on the next chunk of audio.
	volume float64
	muted  bool

	// startAt is when the player began, shown is whether it has painted a frame
	// yet, and lastFrameAt is when the decoder last delivered one. Together they
	// time the live prefill without giving up on a thin stream.
	startAt     time.Time
	shown       bool
	lastFrameAt time.Time
	// liveClock is the content time of the frame at the head of a live queue.
	// With sound it is compared against the device's played position instead
	// of driving the rate from the queue depth.
	liveClock time.Duration
	// wake asks the frame loop to look again. The pump calls it when a frame
	// lands in an empty queue, so a player waiting for a frame resumes on that
	// frame instead of on the next scheduled tick.
	wake func()
}

// mediaSessionTick is how often a published audio player wakes the loop to
// advance its clock and repaint its bar. The device pulls the sound; this is
// the UI and session cadence.
const mediaSessionTick = 250 * time.Millisecond

// loadMedia starts a player for every Audio and Video in a freshly built tree,
// the way loadImages does. Only a node that should play gets a decoder; the
// rest wait for Play, which keeps a page of paused players free.
func (a *App) loadMedia(tr *tree.Tree) {
	a.hasMedia = false
	a.media = a.media[:0]
	if tr == nil {
		return
	}
	for _, n := range tr.All() {
		if _, ok := tree.MediaNode(n); !ok {
			continue
		}
		a.hasMedia = true
		if a.lazyDeferred(n) {
			continue
		}
		m, _ := tree.MediaNode(n)
		m.RenderedSrc = m.Src.Get()
		a.loadSubtitles(m)
		if m.Src.Get() != "" {
			// Probe now, so the layout knows the aspect and the duration before
			// the first frame; the decoder itself starts only when playing.
			a.probeMedia(n, m)
		}
	}
}

// resolveMedia gives a src a form ffmpeg can open. A file inside the design's
// container has no path of its own, so it is materialised once into a temp file
// and remembered for the run; every other src is already a path or a URL.
func (a *App) resolveMedia(src string) (string, error) {
	if src == "" {
		return "", errors.New("ui: empty src")
	}
	if media.IsURL(src) || filepath.IsAbs(src) {
		return src, nil
	}
	if a.decoders.files == nil {
		a.decoders.files = map[string]string{}
	}
	if p, ok := a.decoders.files[src]; ok {
		return p, nil
	}
	// A `goi://` path reads the design's container; a bare relative path is
	// tried there first, then left to the working directory, which is what a
	// `src: "clip.mp4"` next to the design means.
	b, err := a.readSrc(assetScheme + strings.TrimPrefix(src, "./"))
	if err != nil {
		b, err = a.readSrc(src)
	}
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "goi-media-*"+filepath.Ext(src))
	if err != nil {
		return "", err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	a.decoders.files[src] = f.Name()
	return f.Name(), nil
}

// probeMedia starts reading the stream properties, so a video knows its size and
// a control bar its length. The probe is an ffmpeg process — a remote stream
// takes a second or more — so it runs in the background and the node shows the
// loading placeholder meanwhile, exactly as a remote image does. A cached src
// is applied straight away.
func (a *App) probeMedia(n tree.Node, m *tree.Media) {
	src := m.Src.Get()
	if src == "" {
		return
	}
	if info, ok := a.decoders.info[src]; ok {
		a.applyMediaInfo(n, m, src, info)
		return
	}
	path, err := a.resolveMedia(src)
	if err != nil {
		m.LoadErr = err
		m.Loading = false
		return
	}
	m.Loading = true
	m.LoadErr = nil
	a.pulsing = true
	if a.decoders.probes == nil {
		a.decoders.probes = map[string]bool{}
	}
	if a.decoders.probes[src] {
		return // one probe per src, however many nodes share it
	}
	a.decoders.probes[src] = true
	referer := m.Referer.Get()
	go func() {
		info, err := media.Probe(path, referer)
		a.Post(func() { a.finishProbe(src, info, err) })
	}()
}

// finishProbe applies a probe that ran in the background to every node still
// waiting for that src, then starts any player that asked to play early.
func (a *App) finishProbe(src string, info media.Info, err error) {
	delete(a.decoders.probes, src)
	if err == nil {
		if a.decoders.info == nil {
			a.decoders.info = map[string]media.Info{}
		}
		a.decoders.info[src] = info
	}
	if a.win == nil || a.win.tree == nil {
		return
	}
	a.win.tree.Walk(func(n tree.Node) {
		m, ok := tree.MediaNode(n)
		if !ok || m.Src.Get() != src || !m.Loading {
			return
		}
		m.Loading = false
		if err != nil {
			m.LoadErr = err
			m.Playing, m.Paused = false, false
			m.Base().MarkDirty(tree.DirtyLayout)
			return
		}
		a.applyMediaInfo(n, m, src, info)
		// A player that was pressed before the probe landed starts now.
		if m.Playing && !m.Paused && a.playerFor(n) == nil {
			if _, perr := a.startPlayer(n); perr != nil {
				m.LoadErr = perr
				m.Playing = false
				m.Base().MarkDirty(tree.DirtyLayout)
			}
		}
	})
	a.markDirty(tree.DirtyLayout)
}

// applyMediaInfo hands one node the probe result: the length, the stream count,
// whether the source is live, and a video's own frame size.
func (a *App) applyMediaInfo(n tree.Node, m *tree.Media, src string, info media.Info) {
	m.Duration = info.Duration
	m.AudioTracks = info.AudioTracks
	m.Live = info.IsLive(src)
	m.Loading = false
	m.Buffering = false
	m.LoadErr = nil
	if v, ok := n.(*tree.Video); ok && info.HasVideo {
		if v.FrameW != info.Width || v.FrameH != info.Height {
			v.Base().MarkDirty(tree.DirtyLayout)
		}
		v.FrameW, v.FrameH = info.Width, info.Height
	}
}

// playerFor returns the running player for a node, starting one when the node
// asked to play.
func (a *App) playerFor(n tree.Node) *mediaPlayer {
	for _, p := range a.media {
		if p.node == n {
			return p
		}
	}
	return nil
}

// startPlayer opens the decoders for a node and starts pumping.
func (a *App) startPlayer(n tree.Node) (*mediaPlayer, error) {
	m, ok := tree.MediaNode(n)
	if !ok {
		return nil, fmt.Errorf("ui: %s is not a media element", n.Kind())
	}
	src := m.Src.Get()
	if src == "" {
		return nil, fmt.Errorf("ui: %s has no src", n.Kind())
	}
	if p := a.playerFor(n); p != nil {
		return p, nil
	}
	path, err := a.resolveMedia(src)
	if err != nil {
		return nil, err
	}
	p := &mediaPlayer{node: n, m: m, src: path, referer: m.Referer.Get(), volume: 1, muted: m.Muted.Get(),
		stop: make(chan struct{}), audioStop: make(chan struct{}),
		track: int(m.AudioTrack.Get()), wake: a.wakeFrames}
	p.volume = clampUnit(m.Volume.Get())
	p.muted = m.Muted.Get()
	info := a.decoders.info[src]
	if info.Width == 0 && info.Height == 0 && !info.HasAudio {
		probed, err := media.Probe(path, p.referer)
		if err != nil {
			return nil, err
		}
		info = probed
	}
	p.info = info
	live := info.IsLive(src) || m.Live
	p.buffer = bufferSeconds(m.Buffer.Get())
	if live && p.buffer == DefaultBuffer {
		// The design did not ask for a depth, so give a live feed the one its
		// segments need.
		p.buffer = liveDefaultBuffer
	}
	m.Duration = info.Duration
	m.AudioTracks = info.AudioTracks
	m.Live = live
	p.live = live
	p.startAt = time.Now()
	p.behind = p.live
	// A live feed decodes in software: asking for a hardware device costs a
	// driver round trip before the first frame (measured at several seconds with
	// VAAPI) and a live player has no frames to spare. A file can wait.
	p.hw = !p.live
	if !p.live {
		// A live feed has no timeline to start at, so startAt is ignored.
		p.opened = time.Duration(m.StartAt.Get() * float64(time.Second))
	}

	// A video needs a canvas to paint into. It is decoded near the size it is
	// drawn at, so a 4K file in a 480dp box does not decode 8 megapixels a
	// frame.
	if v, ok := n.(*tree.Video); ok && info.HasVideo {
		w, h := decodeSize(info, v.Base().Bounds(), p.live)
		v.FrameW, v.FrameH = w, h
		if v.Data == nil || v.Data.W != w || v.Data.H != h {
			v.Data = &img.Data{W: w, H: h, Pix: make([]byte, w*h*4)}
		}
		p.frame = v.Data
		p.budget = a.videoBuffer
		p.openFrames(w * h * 4)
		// The decoder needs a moment before its first frame; until then the box
		// breathes instead of showing a black rectangle.
		m.Buffering = true
	}

	if info.HasAudio && !m.Muted.Get() {
		// A machine with no sound card returns nil, and the video still plays.
		p.audio = platform.OpenAudio(audioRate, audioChannels)
		if p.audio != nil && info.HasVideo {
			if _, isVideo := n.(*tree.Video); isVideo {
				// Hold the sound until the first frame is ready. Opening two
				// decoders takes a different time on every stream and protocol,
				// and without the gate whichever one wins starts ahead: audio
				// first while the picture is still decoding, or the picture
				// first while the sound is still connecting. The device queues
				// while paused, so the picture and the first sample start
				// together and from the same position.
				p.audio.Pause()
				p.gated = true
			}
		}
	}

	p.combined = p.live && p.frames != nil && p.info.HasAudio && p.audio != nil && media.CombinedSupported()

	a.media = append(a.media, p)
	p.start()
	return p, nil
}

// bufferSeconds clamps the design's buffer to something a machine can hold.
func bufferSeconds(v float64) float64 {
	if v <= 0 {
		return DefaultBuffer
	}
	if v > maxBufferSeconds {
		return maxBufferSeconds
	}
	return v
}

// decodeSize picks the frame size a video decodes at: the file's own size,
// shrunk to what the box can actually show, and capped so a huge file cannot
// spend the whole frame budget on one picture.
//
// A live feed decodes at the drawn size rather than twice it. Its frames are
// what the buffer is made of, so halving each one doubles how many fit a fixed
// byte budget — and that buffer is the difference between riding out a segment
// gap and freezing.
func decodeSize(info media.Info, box tree.Rect, live bool) (int, int) {
	w, h := info.Width, info.Height
	if w <= 0 || h <= 0 {
		return 16, 16
	}
	// Twice the drawn size is enough for a sharp picture at any scale factor.
	detail := 2.0
	if live {
		detail = 1
	}
	maxW, maxH := 1280.0, 1280.0
	if box.W > 0 && box.H > 0 {
		if v := box.W * detail; v < maxW {
			maxW = max(max(v, 64), 2)
		}
		if v := box.H * detail; v < maxH {
			maxH = max(max(v, 64), 2)
		}
	}
	scale := min(1, min(maxW/float64(w), maxH/float64(h)))
	sw, sh := int(float64(w)*scale), int(float64(h)*scale)
	// Even numbers keep every codec's chroma happy, and 2 is the floor.
	sw &^= 1
	sh &^= 1
	if sw < 2 {
		sw = 2
	}
	if sh < 2 {
		sh = 2
	}
	return sw, sh
}

// openFrames sizes the frame queue: `buffer` seconds of video at the file's
// frame rate, then clamped so the bytes fit the budget.
func (p *mediaPlayer) openFrames(frameBytes int) {
	fps := p.info.FPS
	if fps <= 0 {
		fps = 30
	}
	n := int(p.buffer*fps + 0.5)
	if n < minVideoFrames {
		n = minVideoFrames
	}
	budget := p.budget
	if budget <= 0 {
		budget = maxVideoBufferBytes
		if p.live {
			budget = maxLiveBufferBytes
		}
	}
	if limit := budget / max(frameBytes, 1); n > limit {
		n = limit
	}
	if n < 1 {
		n = 1
	}
	p.frames = make(chan []byte, n)
	p.free = make(chan []byte, n)
	for i := 0; i < n; i++ {
		p.free <- make([]byte, frameBytes)
	}
}

// buffered is how much video is waiting, in frames.
func (p *mediaPlayer) buffered() int {
	if p.frames == nil {
		return 0
	}
	return len(p.frames)
}

// audioReady reports whether a gated player has sound to start with. A player
// with no sound, or one whose pump stopped without queuing any, lets the
// picture start alone instead of waiting on a decoder that will never deliver.
func (p *mediaPlayer) audioReady() bool {
	if !p.gated || p.audio == nil {
		return true
	}
	p.mu.Lock()
	dead := p.audioDead
	p.mu.Unlock()
	return dead || p.audio.Queued() > 0
}

// startPicture releases the sound held for the first frame, so both begin at
// the same moment and from the same position.
func (p *mediaPlayer) startPicture() {
	if !p.gated {
		return
	}
	p.gated = false
	if p.audio != nil {
		p.audio.Resume()
	}
}

// start launches the two pumps: video frames into the queue, audio into the
// device. A combined live player runs one pump for its one decoder.
func (p *mediaPlayer) start() {
	if p.combined {
		p.wg.Add(1)
		go p.pumpAV()
		return
	}
	p.wg.Add(1)
	go p.pumpVideo()
	p.startAudio(p.opened)
}

// startAudio runs the audio pump from at. A track switch reuses this on the
// same device, so only the sound is reopened.
func (p *mediaPlayer) startAudio(at time.Duration) {
	if p.audio == nil || !p.info.HasAudio {
		return
	}
	p.audioStop = make(chan struct{})
	p.mu.Lock()
	p.audioDead = false
	p.mu.Unlock()
	p.audioWG.Add(1)
	go p.pumpAudio(at, p.track)
}

// pumpVideo decodes frames and queues them; a live feed that drops is reopened
// instead of being taken as the end of a file, and a hardware decoder that
// produced nothing is retried in software.
func (p *mediaPlayer) pumpVideo() {
	defer p.wg.Done()
	if !p.info.HasVideo || p.frames == nil {
		return
	}
	for {
		stopped, frames := p.decodeVideo()
		if stopped {
			return
		}
		if frames == 0 && p.behind {
			// The demuxer refused the start-index option (a non-HLS live format,
			// or an older ffmpeg): play at the edge instead.
			p.behind = false
			continue
		}
		if frames == 0 && p.hw {
			// The device, the driver or the codec refused: software from here
			// on, for this file, without asking again.
			p.hw = false
			continue
		}
		if !p.live {
			return
		}
		select {
		case <-p.stop:
			return
		case <-time.After(liveRetry):
		}
	}
}

// decodeVideo runs one decoder to its end and reports whether the player was
// closed while it ran, plus how many frames it produced.
func (p *mediaPlayer) decodeVideo() (stopped bool, frames int) {
	dec, err := media.OpenVideo(p.src, p.frame.W, p.frame.H, p.opened, p.hw, p.behind, p.live, p.referer)
	if err != nil {
		if !p.hw {
			p.fail(err)
			return true, 0
		}
		return false, 0
	}
	stopWatch := closeDecOnStop(dec, p.stop)
	defer stopWatch()
	defer dec.Close()
	if p.live {
		dec.SetReadTimeout(decoderStallTimeout)
	}
	for {
		// Take a free buffer; a full queue blocks here, which is the
		// backpressure that keeps memory flat.
		var buf []byte
		select {
		case <-p.stop:
			return
		case buf = <-p.free:
		}
		if _, err := dec.Read(buf); err != nil {
			select {
			case p.free <- buf:
			default:
			}
			switch {
			case p.live:
				// A live feed that drops has not ended; pumpVideo reopens it.
			case err == io.EOF || err == io.ErrUnexpectedEOF:
				// A decoder that produced nothing did not play a zero-length
				// file: its own output says why, and a player that says "ended"
				// instead hides a broken build.
				if frames == 0 && p.info.HasVideo {
					if msg := dec.Stderr(); msg != "" {
						p.fail(fmt.Errorf("media: %s", lastLine(msg)))
						return false, 0
					}
				}
				p.mu.Lock()
				p.ended = true
				p.mu.Unlock()
			case frames > 0:
				// A decoder that produced frames and then failed is a real
				// failure, not a hardware one to retry.
				p.fail(err)
			}
			return false, frames
		}
		if frames == 0 {
			p.mu.Lock()
			p.hardware = p.hw
			p.mu.Unlock()
		}
		frames++
		p.mu.Lock()
		p.lastFrameAt = time.Now()
		p.mu.Unlock()
		select {
		case <-p.stop:
			return true, frames
		case p.frames <- buf:
		}
		if len(p.frames) == 1 && p.wake != nil {
			p.wake()
		}
	}
}

// pumpAudio streams PCM into the device, staying one buffer ahead. Sleeping
// while the device's queue is full is what keeps a two hour podcast from
// decoding into memory all at once. A live feed is reopened after a drop, the
// way the video pump is.
func (p *mediaPlayer) pumpAudio(at time.Duration, track int) {
	defer p.audioWG.Done()
	if p.audio == nil {
		return
	}
	defer func() {
		p.mu.Lock()
		p.audioDead = true
		p.mu.Unlock()
	}()
	for {
		if stopped := p.decodeAudio(at, track); stopped || !p.live {
			return
		}
		select {
		case <-p.stop:
			return
		case <-p.audioStop:
			return
		case <-time.After(liveRetry):
		}
	}
}

// decodeAudio feeds one decoder's samples into the device, and reports whether
// the pump was stopped while it ran.
func (p *mediaPlayer) decodeAudio(at time.Duration, track int) (stopped bool) {
	dec, err := media.OpenPCM(p.src, audioRate, audioChannels, at, track, p.referer)
	if err != nil {
		return true // a silent file is not a failure
	}
	stopWatch := closeDecOnStop(dec, p.stop, p.audioStop)
	defer stopWatch()
	defer dec.Close()
	if p.live {
		dec.SetReadTimeout(decoderStallTimeout)
	}
	chunk := make([]byte, 16*1024)
	leadBytes := p.audioLead()
	for {
		if p.haltAudio() {
			return true
		}
		for p.audio.Queued() > leadBytes {
			select {
			case <-p.stop:
				return true
			case <-p.audioStop:
				return true
			case <-time.After(5 * time.Millisecond):
			}
		}
		n, err := dec.Read(chunk)
		if n > 0 {
			p.queueAudio(volumeScale(chunk[:n], p.volume, p.muted))
		}
		if err != nil {
			return false
		}
	}
}

// pumpAV runs the single live decoder, reopening it after a drop the way the
// two-stream pumps do. It also marks the sound dead when it exits, so the gate
// waiting on a silent start is never held forever.
func (p *mediaPlayer) pumpAV() {
	defer p.wg.Done()
	defer func() {
		p.mu.Lock()
		p.audioDead = true
		p.mu.Unlock()
	}()
	if p.frames == nil || p.audio == nil {
		return
	}
	for {
		stopped, frames := p.decodeAV()
		if stopped {
			return
		}
		if p.takeAVRestart() {
			continue
		}
		if frames == 0 && p.behind {
			p.behind = false
			continue
		}
		if frames == 0 && p.hw {
			p.hw = false
			continue
		}
		if !p.live {
			return
		}
		select {
		case <-p.stop:
			return
		case <-time.After(liveRetry):
		}
	}
}

func (p *mediaPlayer) setAV(dec *media.AV) {
	p.mu.Lock()
	p.av = dec
	p.mu.Unlock()
}

func (p *mediaPlayer) takeAVRestart() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	restart := p.restartAV
	p.restartAV = false
	return restart
}

func (p *mediaPlayer) avRestartPending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.restartAV
}

// decodeAV reads one combined decoder's video queue and audio device in two
// goroutines; either failing closes the process so both stop together and the
// pump reopens one fresh connection from the live edge, keeping sound and
// picture on the same timeline.
func (p *mediaPlayer) decodeAV() (stopped bool, frames int) {
	p.mu.Lock()
	track := p.track
	p.mu.Unlock()
	fps := p.info.FPS
	if fps <= 0 {
		fps = 30
	}
	dec, err := media.OpenAV(p.src, p.frame.W, p.frame.H, audioRate, audioChannels, p.opened, p.hw, p.behind, p.live, track, fps, p.referer)
	if err != nil {
		if !p.hw {
			p.fail(err)
			return true, 0
		}
		return false, 0
	}
	stopWatch := closeDecOnStop(dec, p.stop)
	defer stopWatch()
	defer dec.Close()
	if p.avRestartPending() {
		_ = dec.Close()
		return false, 0
	}
	if p.live {
		dec.SetReadTimeout(decoderStallTimeout)
	}
	p.setAV(dec)
	defer p.setAV(nil)

	var frameCount atomic.Int64
	localStop := make(chan struct{})
	var finishOnce sync.Once
	finish := func() {
		finishOnce.Do(func() {
			close(localStop)
			_ = dec.Close()
		})
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for {
			var buf []byte
			select {
			case <-p.stop:
				return
			case <-localStop:
				return
			case buf = <-p.free:
			}
			if _, err := dec.ReadVideo(buf); err != nil {
				select {
				case p.free <- buf:
				default:
				}
				finish()
				return
			}
			if frameCount.Add(1) == 1 {
				p.mu.Lock()
				p.hardware = p.hw
				p.mu.Unlock()
			}
			p.mu.Lock()
			p.lastFrameAt = time.Now()
			p.mu.Unlock()
			select {
			case <-p.stop:
				select {
				case p.free <- buf:
				default:
				}
				return
			case <-localStop:
				select {
				case p.free <- buf:
				default:
				}
				return
			case p.frames <- buf:
			}
			if len(p.frames) == 1 && p.wake != nil {
				p.wake()
			}
		}
	}()
	go func() {
		defer wg.Done()
		chunk := make([]byte, 16*1024)
		leadBytes := p.audioLead()
		for {
			if p.haltAudio() {
				return
			}
			for p.audio.Queued() > leadBytes {
				select {
				case <-p.stop:
					return
				case <-localStop:
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
			n, err := dec.ReadAudio(chunk)
			if n > 0 {
				p.queueAudio(volumeScale(chunk[:n], p.volume, p.muted))
			}
			if err != nil {
				finish()
				return
			}
		}
	}()
	wg.Wait()
	select {
	case <-p.stop:
		return true, int(frameCount.Load())
	default:
	}
	return false, int(frameCount.Load())
}

// haltAudio reports whether the pump should stop: the whole player closed, or
// the audio alone (a track switch, a seek).
func (p *mediaPlayer) haltAudio() bool {
	select {
	case <-p.stop:
		return true
	case <-p.audioStop:
		return true
	default:
		return false
	}
}

// queueAudio counts bytes as they enter the device so the UI can tell how much
// has been played, then hands them over.
func (p *mediaPlayer) queueAudio(pcm []byte) {
	if p.audio == nil || len(pcm) == 0 {
		return
	}
	p.mu.Lock()
	n := int64(len(pcm))
	p.audioQueued += n
	if err := p.audio.Queue(pcm); err != nil {
		p.audioQueued -= n
	}
	p.mu.Unlock()
}

// audioPlayed is how much sound the device has consumed since it was opened:
// every byte queued minus the bytes it still holds. Pausing leaves it still,
// which is what the picture follows, and a flush does not move it back.
func (p *mediaPlayer) audioPlayed() time.Duration {
	if p.audio == nil {
		return 0
	}
	p.mu.Lock()
	total := p.audioQueued
	queued := int64(p.audio.Queued())
	p.mu.Unlock()
	if queued > total {
		queued = total
	}
	if total <= queued {
		return 0
	}
	return time.Duration(float64(total-queued) / float64(audioRate*audioChannels*2) * float64(time.Second))
}

// audioMaster reports whether the sound device can be the live clock. A pump
// that stopped and left no sound behind hands pacing back to the queue, so the
// picture does not freeze at the position the sound died.
func (p *mediaPlayer) audioMaster() bool {
	if p.audio == nil || !p.info.HasAudio {
		return false
	}
	p.mu.Lock()
	dead := p.audioDead
	p.mu.Unlock()
	return !dead || p.audio.Queued() > 0
}

// audioLead is how many bytes of sound the device may hold: the design's buffer
// in seconds, which the property already clamps to ten seconds of sound.
func (p *mediaPlayer) audioLead() int {
	bytes := int(p.buffer * float64(audioRate*audioChannels*2))
	if min := audioRate * audioChannels * 2 / 10; bytes < min {
		bytes = min // at least 100ms, or the device runs dry between chunks
	}
	return bytes
}

// volumeScale applies the design's volume to a chunk of 16-bit stereo PCM. It
// runs on the pump goroutine, so a volume change never costs a frame.
func volumeScale(pcm []byte, volume float64, muted bool) []byte {
	if muted || volume <= 0.001 {
		return make([]byte, len(pcm))
	}
	if volume >= 0.999 {
		return pcm
	}
	for i := 0; i+1 < len(pcm); i += 2 {
		s := int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8)
		v := int32(float64(s) * volume)
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		pcm[i] = byte(v)
		pcm[i+1] = byte(v >> 8)
	}
	return pcm
}

// lastLine is the final line of a decoder's error output, which is the one that
// names the reason.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func (p *mediaPlayer) fail(err error) {
	p.mu.Lock()
	if p.failure == nil {
		p.failure = err
	}
	p.mu.Unlock()
}

// close stops both pumps and the device.
func (p *mediaPlayer) close() {
	select {
	case <-p.stop:
	default:
		close(p.stop)
	}
	// A pump blocked on a full queue is released by the stop case, but a pump
	// blocked handing a frame over is not holding the queue; draining here just
	// makes the wait prompt.
	p.haltAudioPump()
	p.wg.Wait()
	if p.audio != nil {
		p.audio.Close()
		p.audio = nil
	}
}

// haltAudioPump stops the audio goroutine, waiting for it so the device is not
// closed underneath a write.
func (p *mediaPlayer) haltAudioPump() {
	select {
	case <-p.audioStop:
	default:
		close(p.audioStop)
	}
	p.audioWG.Wait()
}

// switchAudio reopens the sound at another stream, in place: the picture keeps
// playing and only the decoder changes.
func (p *mediaPlayer) switchAudio(track int, at time.Duration) {
	if p.audio == nil {
		p.track = track
		return
	}
	if track == p.track {
		return
	}
	if p.combined {
		p.mu.Lock()
		p.track = track
		p.restartAV = true
		dec := p.av
		p.mu.Unlock()
		p.audio.Flush()
		if dec != nil {
			_ = dec.Close()
		}
		return
	}
	p.haltAudioPump()
	p.track = track
	p.audio.Flush()
	p.startAudio(at)
}

// MediaRequest runs one playback method a design called by id.
// playMedia starts or resumes a player.
func (a *App) playMedia(n tree.Node) {
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	if m.Ended {
		a.seekMedia(n, 0)
	}
	if m.Loading {
		// The probe is still running; the player starts when it lands, so a
		// design can autoplay a remote stream without freezing the window.
		m.Playing, m.Paused, m.Ended = true, false, false
		m.Base().MarkDirty(tree.DirtyPaint)
		a.markDirty(tree.DirtyPaint)
		a.needsFrame = true
		return
	}
	p, err := a.startPlayer(n)
	if err != nil {
		m.LoadErr = err
		m.Buffering = false
		m.Base().MarkDirty(tree.DirtyLayout)
		return
	}
	m.Playing, m.Paused, m.Ended = true, false, false
	if p.audio != nil && !p.gated {
		p.audio.Resume()
	}
	m.Playback.Emit(true)
	m.Base().MarkDirty(tree.DirtyPaint)
	a.markDirty(tree.DirtyPaint)
	a.needsFrame = true
}

// pauseAllMedia pauses every player that is running, for a phone that took the
// surface away, and returns the nodes so the caller can resume exactly those.
func (a *App) pauseAllMedia() []tree.Node {
	if a.win == nil || a.win.tree == nil {
		return nil
	}
	var paused []tree.Node
	a.win.tree.Walk(func(n tree.Node) {
		m, ok := tree.MediaNode(n)
		if !ok || !m.Playing || m.Paused {
			return
		}
		// A published audio is the phone's background player: the foreground
		// service keeps it alive, so the lifecycle must not pause it.
		if audio, ok := n.(*tree.Audio); ok && audio.Session.Get() {
			return
		}
		a.pauseMedia(n)
		paused = append(paused, n)
	})
	return paused
}

// resumeMedia restarts the players pauseAllMedia stopped.
func (a *App) resumeMedia(nodes []tree.Node) {
	for _, n := range nodes {
		a.playMedia(n)
	}
}

// pauseMedia stops the clock and the sound, keeping the position.
func (a *App) pauseMedia(n tree.Node) {
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	if p := a.playerFor(n); p != nil && p.audio != nil {
		p.audio.Pause()
	}
	if !m.Playing || m.Paused {
		return
	}
	m.Paused = true
	m.Playback.Emit(false)
	m.Base().MarkDirty(tree.DirtyPaint)
	a.markDirty(tree.DirtyPaint)
}

// stopMedia rewinds and holds the first frame.
func (a *App) stopMedia(n tree.Node) {
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	if p := a.playerFor(n); p != nil {
		p.close()
		a.dropPlayer(n)
	}
	m.Playing, m.Paused, m.Ended = false, false, false
	m.Position = 0
	if v, ok := n.(*tree.Video); ok {
		m.Buffering = false
		if v.Data != nil && len(v.Data.Pix) > 0 {
			for i := range v.Data.Pix {
				v.Data.Pix[i] = 0
			}
			v.Data.Gen++
		}
	}
	m.Playback.Emit(false)
	m.Base().MarkDirty(tree.DirtyPaint)
	a.markDirty(tree.DirtyPaint)
}

// seekMedia restarts the decoders at an offset, which is the only seek ffmpeg
// offers without a custom protocol handler. A live feed has no offsets, so the
// request is ignored.
func (a *App) seekMedia(n tree.Node, at time.Duration) {
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	if m.Live {
		return
	}
	if at < 0 {
		at = 0
	}
	if m.Duration > 0 && at > m.Duration {
		at = m.Duration
	}
	playing := m.Playing && !m.Paused
	if p := a.playerFor(n); p != nil {
		p.close()
		a.dropPlayer(n)
	}
	m.Position = at
	m.Ended = false
	m.Seeked.Emit(at)
	if playing {
		a.playMedia(n)
	} else {
		m.Base().MarkDirty(tree.DirtyPaint)
		a.markDirty(tree.DirtyPaint)
	}
}

// setFullscreen puts a video over the whole window. The window itself follows
// in syncVideoFullscreen, which also covers a design that writes
// `fullscreen: true` and never calls the method.
func (a *App) setMediaAudioTrack(n tree.Node, track int) {
	m, ok := tree.MediaNode(n)
	if !ok {
		return
	}
	if track < 0 {
		track = 0
	}
	if m.AudioTracks > 0 && track >= m.AudioTracks {
		track = m.AudioTracks - 1
	}
	m.AudioTrack.Set(float64(track))
	if p := a.playerFor(n); p != nil && m.Playing && !m.Paused {
		p.switchAudio(track, m.Position)
	} else if p != nil {
		p.track = track
	}
	m.Base().MarkDirty(tree.DirtyPaint)
	a.markDirty(tree.DirtyPaint)
}

// setMediaVolume applies a new volume, clamped to 0..1.
func (a *App) setMediaVolume(n tree.Node, v float64) {
	if m, ok := tree.MediaNode(n); ok {
		m.Volume.Set(clampUnit(v))
		if p := a.playerFor(n); p != nil {
			p.mu.Lock()
			p.volume = clampUnit(v)
			p.mu.Unlock()
		}
	}
}

// dropPlayer forgets a player without closing it again.
func (a *App) dropPlayer(n tree.Node) {
	for i, p := range a.media {
		if p.node == n {
			a.media = append(a.media[:i], a.media[i+1:]...)
			return
		}
	}
}

// syncMedia follows the design: a src change restarts the player, a muted or
// volume change is applied to the running one, and an autoplay node starts on
// the frame it appears.
func (a *App) syncMedia() bool {
	if a.win == nil || a.win.tree == nil || (!a.hasMedia && a.win.tree.StructureVersion() == a.seenStructure) {
		return false
	}
	changed := false
	a.hasMedia = false
	a.win.tree.Walk(func(n tree.Node) {
		m, ok := tree.MediaNode(n)
		if !ok {
			return
		}
		a.hasMedia = true
		src := m.Src.Get()
		if src != m.RenderedSrc && a.lazyDeferred(n) {
			return
		}
		if src != m.RenderedSrc {
			if p := a.playerFor(n); p != nil {
				p.close()
				a.dropPlayer(n)
			}
			m.RenderedSrc = src
			m.LoadErr = nil
			m.Loading = false
			m.Live = false
			m.Duration = 0
			m.Position = 0
			m.AudioTracks = 0
			m.Hardware = false
			m.AudioTrack.Set(0)
			m.Playing, m.Paused, m.Ended = false, false, false
			if src != "" {
				a.probeMedia(n, m)
			}
			changed = true
		}
		if m.Subtitles.Get() != m.RenderedSubtitles {
			a.loadSubtitles(m)
			m.Base().MarkDirty(tree.DirtyPaint)
			changed = true
		}
		if p := a.playerFor(n); p != nil {
			p.mu.Lock()
			p.volume, p.muted = clampUnit(m.Volume.Get()), m.Muted.Get()
			p.mu.Unlock()
			// A track the design or Go changed is applied to the running
			// player, without restarting the picture.
			if track := int(m.AudioTrack.Get()); track != p.track {
				a.setMediaAudioTrack(n, track)
				changed = true
			}
		}
		// Autoplay starts a node once. Without the Ended check a finished file
		// restarts on every frame — and each restart opens a sound device, which
		// a phone turns into a crash instead of a silent loop.
		if m.Autoplay.Get() && !m.Playing && !m.Paused && !m.Ended && src != "" &&
			m.LoadErr == nil && !m.Loading && !a.lazyDeferred(n) {
			a.playMedia(n)
			changed = true
		}
	})
	a.syncMediaSession()
	return changed
}

// tickMedia advances every playing node by dt seconds and reports whether a
// frame is due, plus how long the loop may sleep.
func (a *App) tickMedia(dt float64) (bool, time.Duration) {
	if len(a.media) == 0 {
		return false, 0
	}
	var changed bool
	var wait time.Duration
	for i := 0; i < len(a.media); i++ {
		p := a.media[i]
		m := p.m
		// The control bar follows the pointer: it hides once the pointer has
		// rested on the picture or left it for controlsHide. The remaining time
		// is the loop's wake-up, so a paused player still drops its bar without
		// needing input.
		if m.ControlsShown && isVideo(m.Base().Node()) {
			m.ControlsIdle += time.Duration(dt * float64(time.Second))
			if m.ControlsIdle >= controlsHide {
				m.ControlsShown = false
				m.Base().MarkDirty(tree.DirtyPaint)
				a.mediaCursorIdle(m.Base().Node())
				changed = true
			} else if d := controlsHide - m.ControlsIdle; wait == 0 || d < wait {
				wait = d
			}
		}
		// The decoder reports its mode from its own goroutine; the node is
		// written here, on the one goroutine paint reads from.
		p.mu.Lock()
		hw := p.hardware
		p.mu.Unlock()
		if m.Hardware != hw {
			m.Hardware = hw
		}
		if !m.Playing || m.Paused {
			continue
		}
		if p.gated && time.Since(p.startAt) > audioGateWait {
			p.mu.Lock()
			noFrame := p.lastFrameAt.IsZero()
			p.mu.Unlock()
			if noFrame {
				// The decoder never delivered a frame; let the sound play
				// rather than keep the device paused forever.
				p.startPicture()
			}
		}
		if m.Scrubbing {
			// The pointer owns the position until it lets go.
			continue
		}
		m.Position += time.Duration(dt * float64(time.Second))
		if m.Duration > 0 && m.Position >= m.Duration {
			if m.Loop.Get() {
				p.close()
				a.dropPlayer(p.node)
				m.Position = 0
				a.playMedia(p.node)
				changed = true
				continue
			}
			p.close()
			a.dropPlayer(p.node)
			m.Playing, m.Paused, m.Ended = false, false, true
			m.Position = m.Duration
			m.End.Emit(m.Duration)
			m.Base().MarkDirty(tree.DirtyPaint)
			changed = true
			i--
			continue
		}

		// A video paints the next decoded frame when its time comes; whatever
		// else is queued stays buffered for the frames after it.
		if v, ok := p.node.(*tree.Video); ok && p.info.HasVideo {
			if p.live && p.audioMaster() {
				// A live feed with sound follows the device's played position,
				// not the frame queue: the queue only decides when a frame is
				// waiting. A dip that drains it leaves the sound playing, so
				// past liveDrift the picture drops the stale frames and rejoins
				// the sound instead of running late until the queue refills.
				now := time.Now()
				period := p.framePeriod()
				if !p.shown {
					if p.waitingForReserve() || !p.audioReady() {
						if wait == 0 || wait > frameRetry {
							wait = frameRetry
						}
						continue
					}
					if p.takeFrame() {
						v.Data.Gen++
						m.Buffering = false
						p.shown = true
						p.startPicture()
						v.Base().MarkDirty(tree.DirtyPaint)
						changed = true
						p.liveClock = period
						p.nextFrame = now
					}
				} else {
					played := p.audioPlayed()
					drop, due := liveAudioStep(played, p.liveClock, period)
					if drop > 0 {
						dropped := p.dropFrames(drop)
						p.liveClock += time.Duration(dropped) * period
					}
					if due && len(p.frames) > 0 {
						starved := len(p.frames) == 1
						if p.takeFrame() {
							v.Data.Gen++
							m.Buffering = false
							p.shown = true
							v.Base().MarkDirty(tree.DirtyPaint)
							changed = true
							if starved {
								// The decoder ran dry: the frame that just
								// arrived is the live picture now, so anchor
								// the clock to the sound rather than carrying
								// a stale nominal cadence.
								p.liveClock = played + period
							} else {
								p.liveClock += period
							}
							p.nextFrame = now
						}
					}
				}
				if !p.shown {
					if wait == 0 || wait > frameRetry {
						wait = frameRetry
					}
				} else if d := p.liveClock - p.audioPlayed(); d > 0 {
					if wait == 0 || d < wait {
						wait = d
					}
				} else if wait == 0 || wait > frameRetry {
					// Due but nothing decoded: the pump wakes the loop when a
					// frame lands; this is the fallback for a lost wake-up.
					wait = frameRetry
				}
				if got := time.Duration(float64(p.buffered()) * float64(p.framePeriod())); got != m.Buffered {
					m.Buffered = got
					m.Base().MarkDirty(tree.DirtyPaint)
				}
				continue
			}
			if p.live {
				// A live feed without a sound clock is paced by the rate it
				// actually delivers, not by the container's claim and not by
				// "as fast as frames arrive": the first drains the buffer (24
				// fps reported as 25), the second shows a segment in half its
				// duration and then freezes. The deadline is absolute for the
				// same reason a file's is.
				now := time.Now()
				period := p.livePeriod()
				if p.nextFrame.IsZero() {
					if p.waitingForReserve() || !p.audioReady() {
						if wait == 0 || wait > frameRetry {
							wait = frameRetry
						}
						continue
					}
					if p.takePacedLiveFrame() {
						v.Data.Gen++
						m.Buffering = false
						p.shown = true
						p.startPicture()
						v.Base().MarkDirty(tree.DirtyPaint)
						changed = true
						p.nextFrame = now.Add(period)
					}
				} else if !now.Before(p.nextFrame) {
					if p.takePacedLiveFrame() {
						v.Data.Gen++
						m.Buffering = false
						p.shown = true
						v.Base().MarkDirty(tree.DirtyPaint)
						changed = true
						next := p.nextFrame.Add(period)
						if next.Before(now.Add(-2 * period)) {
							next = now.Add(period)
						}
						p.nextFrame = next
					}
				}
				if d := time.Until(p.nextFrame); d > 0 {
					if wait == 0 || d < wait {
						wait = d
					}
				} else if wait == 0 || wait > frameRetry {
					// Due but nothing decoded: the pump wakes the loop when a
					// frame lands; this is the fallback for a lost wake-up.
					wait = frameRetry
				}
				if got := time.Duration(float64(p.buffered()) * float64(p.framePeriod())); got != m.Buffered {
					m.Buffered = got
					m.Base().MarkDirty(tree.DirtyPaint)
				}
				continue
			}
			period := p.framePeriod()
			now := time.Now()
			if p.nextFrame.IsZero() && !p.audioReady() {
				// The first frame waits for the sound, so a fast decoder does
				// not show the picture while the audio is still connecting.
				if wait == 0 || wait > frameRetry {
					wait = frameRetry
				}
				continue
			}
			if p.nextFrame.IsZero() {
				// The first frame is shown as soon as one exists, which is what
				// makes a stall recover without a waiting period.
				if p.takeFrame() {
					v.Data.Gen++
					m.Buffering = false
					p.shown = true
					p.startPicture()
					v.Base().MarkDirty(tree.DirtyPaint)
					changed = true
					p.nextFrame = now.Add(period)
				}
			} else if !now.Before(p.nextFrame) {
				if p.takeFrame() {
					v.Data.Gen++
					m.Buffering = false
					p.shown = true
					v.Base().MarkDirty(tree.DirtyPaint)
					changed = true
					// The deadline moves by exactly one period, not by "one
					// period from now": counting from the tick lets the display
					// rate quantize the stream rate, which is what played a
					// 25 fps film at 21 fps. A deadline more than a period late
					// is a real stall, so the cadence restarts from now instead
					// of sprinting through the frames that were missed.
					next := p.nextFrame.Add(period)
					if next.Before(now.Add(-period)) {
						next = now.Add(period)
					}
					p.nextFrame = next
				}
			}
			// The buffer is what the bar draws behind the position, so the
			// reader can see how far ahead the file really is.
			fps := p.info.FPS
			if fps <= 0 {
				fps = 30
			}
			if got := time.Duration(float64(p.buffered()) / fps * float64(time.Second)); got != m.Buffered {
				m.Buffered = got
				m.Base().MarkDirty(tree.DirtyPaint)
			}
			if d := time.Until(p.nextFrame); d > 0 {
				if wait == 0 || d < wait {
					wait = d
				}
			} else if p.nextFrame.IsZero() || !time.Now().Before(p.nextFrame) {
				// The frame is due but has not decoded yet. The pump wakes the
				// loop the moment it lands; the short fallback keeps a dropped
				// wake-up from freezing the picture.
				if wait == 0 || wait > frameRetry {
					wait = frameRetry
				}
			}
		}

		// A published audio keeps the loop awake often enough to move its
		// clock, refresh the media session and repaint the control bar. The
		// device pulls the sound; this only paces the state around it.
		if audio, ok := p.node.(*tree.Audio); ok && audio.Session.Get() && m.Playing && !m.Paused {
			if wait == 0 || wait > mediaSessionTick {
				wait = mediaSessionTick
			}
			changed = true
		}
		// An audio player only watches for the end; the device pulls the sound.
		if p.audio != nil {
			queued := time.Duration(float64(p.audio.Queued()) / float64(audioRate*audioChannels*2) * float64(time.Second))
			if queued != m.Buffered {
				m.Buffered = queued
				m.Base().MarkDirty(tree.DirtyPaint)
			}
		}
		if p.audio != nil && p.audio.Queued() == 0 && p.reachedEnd() {
			// The queue emptying after the file ended is the real end of
			// playback, which is what a listener hears.
			if m.Loop.Get() {
				p.close()
				a.dropPlayer(p.node)
				m.Position = 0
				a.playMedia(p.node)
				changed = true
			} else {
				p.close()
				a.dropPlayer(p.node)
				m.Playing, m.Paused, m.Ended = false, false, true
				m.End.Emit(m.Position)
				changed = true
			}
			i--
			continue
		}
		if err := p.err(); err != nil {
			m.LoadErr = err
			m.Playing, m.Paused = false, false
			p.close()
			a.dropPlayer(p.node)
			m.Base().MarkDirty(tree.DirtyLayout)
			changed = true
			i--
			continue
		}
	}
	// A paused player keeps a bar ticking nothing, so the loop may sleep.
	return changed, wait
}

// wakeFrames asks for the frame that will draw a decoded picture. It runs on the
// UI goroutine, posted by the pump, and only needs to flag a repaint.
func (a *App) wakeFrames() {
	a.Post(func() {
		a.needsFrame = true
		a.markDirty(tree.DirtyPaint)
	})
}

// waitingForReserve reports whether a live player should keep filling before it
// shows its first frame. Playing the first frame that lands spends the cushion
// the first segment gap would have needed, so the player waits for a couple of
// seconds of picture — unless the feed stalls with something already in hand, in
// which case a thin stream is better than a loading pulse forever.
func (p *mediaPlayer) waitingForReserve() bool {
	if p.frames == nil {
		return false
	}
	want := p.liveTargetFrames()
	if start := int(liveStartSeconds / p.framePeriod().Seconds()); start < want {
		want = start
	}
	if want < 1 || len(p.frames) >= want {
		return false
	}
	p.mu.Lock()
	stalled := !p.lastFrameAt.IsZero() && time.Since(p.lastFrameAt) > 2*time.Second
	p.mu.Unlock()
	return !stalled
}

// liveTargetFrames is the queue depth the live clock steers to. The cushion is
// named in seconds, but the live buffer is a byte budget and a 720p RGBA frame
// is 3.7 MB: 32 MB holds well under a second of picture, not the three seconds
// the reserve names. A target left in seconds then sits above the whole queue,
// every depth reads as "behind", and the trim pins the period to its slow end —
// the picture lags the sound at 2/3 speed. Half the queue leaves room for a
// segment burst and for the clock to correct in both directions.
func (p *mediaPlayer) liveTargetFrames() int {
	if p.frames == nil {
		return 0
	}
	target := int(reserveSeconds / p.framePeriod().Seconds())
	if limit := cap(p.frames) / 2; target > limit {
		target = limit
	}
	if target < 1 {
		target = 1
	}
	return target
}

// liveAudioStep decides what a live picture does with the frame at the head of
// its queue when the sound device is the clock. next is that frame's content
// time, played is how far the device has played, and period is one frame's
// duration. Under normal play the frame is due when the sound reaches it; once
// the sound has run more than liveDrift ahead, drop says how many stale frames
// to skip so the picture rejoins the sound instead of playing a backlog late.
func liveAudioStep(played, next, period time.Duration) (drop int, due bool) {
	if period <= 0 || played < next {
		return 0, false
	}
	if played-next > liveDrift {
		return int((played - next) / period), true
	}
	return 0, true
}

// livePeriod is the frame period a live feed without a sound clock is paced at.
// The container's rate is a starting point, not the truth: a stream that runs a
// little faster than it claims would drain the buffer a frame at a time, and
// one that runs slower would fill it until the picture lagged forever. So the
// queue depth is the feedback — above half means the player is behind and plays
// faster, below half means it is ahead and slows down — which settles the
// picture at the source's real rate without measuring it.
func (p *mediaPlayer) livePeriod() time.Duration {
	period := p.framePeriod()
	if p.frames == nil {
		return period
	}
	// The queue depth is the whole clock. Measuring the decoder's arrival rate
	// cannot work here: the pump is flow-controlled by this very queue, so once
	// it is full the "arrival rate" is the display rate and the measurement
	// chases its own tail. A proportional trim on the depth instead settles at
	// whatever rate keeps the cushion: the container's nominal rate is the
	// starting point (this stream claims 25 and delivers 23.5), and the trim
	// settles a little above it with the queue a little below target, without
	// either drifting.
	target := p.liveTargetFrames()
	if target < 1 {
		return period
	}
	trim := min(max(1+0.8*(float64(target)-float64(len(p.frames)))/float64(target), 0.85), 1.5)
	return time.Duration(float64(period) * trim)
}

// framePeriod is how long one frame of the stream stays on screen.
func (p *mediaPlayer) framePeriod() time.Duration {
	fps := p.info.FPS
	if fps <= 0 {
		fps = 30
	}
	return time.Duration(float64(time.Second) / fps)
}

// dropFrames throws away frames from the head of the queue and reports how
// many it actually dropped, so a caller keeping a frame clock can advance it.
func (p *mediaPlayer) dropFrames(n int) int {
	dropped := 0
	for ; dropped < n; dropped++ {
		select {
		case buf := <-p.frames:
			p.free <- buf
		default:
			return dropped
		}
	}
	return dropped
}

// takePacedLiveFrame takes a frame for a live feed with no sound clock, where
// the queue depth is the only pacing feedback. A queue above the cushion is lag
// to shed near the live edge rather than drift away with; shedding it in
// eighths of the excess, one take at a time, is a frame skip here and there
// instead of a jump of a second when the queue hits a threshold.
func (p *mediaPlayer) takePacedLiveFrame() bool {
	if p.frames != nil {
		target := p.liveTargetFrames()
		if n := len(p.frames); n > target+8 {
			p.dropFrames((n - target + 7) / 8)
		}
	}
	return p.takeFrame()
}

// takeFrame moves a decoded frame into the node's canvas.
func (p *mediaPlayer) takeFrame() bool {
	if p.frames == nil || p.frame == nil {
		return false
	}
	var buf []byte
	select {
	case buf = <-p.frames:
	default:
		return false
	}
	if len(buf) != len(p.frame.Pix) {
		p.free <- buf
		return false
	}
	// Swap instead of copying: the decoded buffer becomes the canvas and the
	// old canvas goes back to the pump. Every buffer in the pool is the same
	// size, so this moves a frame with two pointer writes.
	p.frame.Pix, buf = buf, p.frame.Pix
	p.free <- buf
	return true
}

// ended reports whether the decoder reached the end of the file.
func (p *mediaPlayer) reachedEnd() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended
}

// err returns the decoder failure, if any.
func (p *mediaPlayer) err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failure
}

// closeMedia stops every player, for a window closing or a hot reload.
func (a *App) closeMedia() {
	for _, p := range a.media {
		p.close()
	}
	a.media = nil
	a.hasMedia = false
	// The temp files exist only to give ffmpeg a path; they go with the app.
	for _, path := range a.decoders.files {
		os.Remove(path)
	}
	a.decoders.files = nil
}
