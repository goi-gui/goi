//go:build ios

package media

/*
#cgo CFLAGS: -fobjc-arc -I${SRCDIR}
#cgo LDFLAGS: -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework Accelerate -framework Foundation
#include "media_ios.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unsafe"
)

// On iOS the decoder is AVFoundation instead of an ffmpeg child process: an
// iOS app cannot spawn an executable, while AVAssetReader decodes the same
// local files and network streams and hands back video frames and LPCM samples
// through this backend. The public surface matches the ffmpeg backend so ui's
// player loop stays unchanged.

// ErrNoFFmpeg is kept for API parity; iOS uses AVFoundation.
var ErrNoFFmpeg = errors.New("media: ffmpeg is not available on iOS (AVFoundation is used)")

// Info describes one media file.
type Info struct {
	Width, Height int
	FPS           float64
	Duration      time.Duration
	HasVideo      bool
	HasAudio      bool
	AudioTracks   int
}

// IsLive reports whether the source is a live feed: a network stream with no
// length.
func (i Info) IsLive(src string) bool { return i.Duration <= 0 && IsURL(src) }

// IsURL reports whether src is a remote URL rather than a local file.
func IsURL(src string) bool {
	i := strings.Index(src, "://")
	if i <= 0 {
		return false
	}
	scheme := strings.ToLower(src[:i])
	for _, r := range scheme {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '.' || r == '-') {
			return false
		}
	}
	return scheme != "file" && scheme != "goi"
}

// IsHLS reports whether src is an HLS playlist.
func IsHLS(src string) bool {
	u := strings.ToLower(src)
	if i := strings.IndexByte(u, '?'); i >= 0 {
		u = u[:i]
	}
	return strings.HasSuffix(u, ".m3u8") || strings.HasSuffix(u, ".m3u")
}

// FFmpeg is unavailable on iOS; Available is true because AVFoundation serves
// the same decoder role.
func FFmpeg() (string, error) { return "", ErrNoFFmpeg }

// Available reports whether the platform media backend is available.
func Available() bool { return true }

func cError(ptr *C.char) error {
	if ptr == nil {
		return errors.New("media: decode failed")
	}
	defer C.free(unsafe.Pointer(ptr))
	return errors.New(C.GoString(ptr))
}

// Probe reads stream properties through AVFoundation.
func Probe(src, referer string) (Info, error) {
	csrc := C.CString(src)
	defer C.free(unsafe.Pointer(csrc))
	var duration, fps C.double
	var width, height, hasVideo, hasAudio, audioTracks C.int
	var errPtr *C.char
	ok := C.goi_media_probe(csrc, &duration, &fps, &width, &height, &hasVideo, &hasAudio, &audioTracks, &errPtr)
	if ok == 0 {
		return Info{}, cError(errPtr)
	}
	return Info{
		Width:       int(width),
		Height:      int(height),
		FPS:         float64(fps),
		Duration:    time.Duration(float64(duration) * float64(time.Second)),
		HasVideo:    hasVideo != 0,
		HasAudio:    hasAudio != 0,
		AudioTracks: int(audioTracks),
	}, nil
}

// Video streams RGBA frames of exactly W by H pixels from AVAssetReader.
type Video struct {
	ptr        unsafe.Pointer
	W, H       int
	FrameBytes int
	info       Info
	lastErr    string
	timeout    time.Duration
}

// OpenVideo starts decoding src at w by h from offset. hw, behind and live
// are accepted for API parity; AVFoundation handles hardware decode and
// network streams itself.
func OpenVideo(src string, w, h int, offset time.Duration, hw, behind, live bool, referer string) (*Video, error) {
	if w < 2 || h < 2 {
		return nil, fmt.Errorf("media: video size %dx%d is too small", w, h)
	}
	csrc := C.CString(src)
	defer C.free(unsafe.Pointer(csrc))
	var errPtr *C.char
	ptr := C.goi_media_open_video(csrc, C.int(w), C.int(h), C.double(offset.Seconds()), &errPtr)
	if ptr == nil {
		return nil, cError(errPtr)
	}
	return &Video{ptr: ptr, W: w, H: h, FrameBytes: w * h * 4}, nil
}

func (v *Video) Info() Info     { return v.info }
func (v *Video) SetInfo(i Info) { v.info = i }

// Stderr returns the last decode error, for callers that report why a stream
// produced no frames.
func (v *Video) Stderr() string { return v.lastErr }

// SetReadTimeout is accepted for API parity; AVAssetReader reads block until a
// sample or the end of the stream.
func (v *Video) SetReadTimeout(d time.Duration) { v.timeout = d }

// Read fills p with one RGBA frame, returning io.EOF at the end.
func (v *Video) Read(p []byte) (int, error) {
	if v == nil || v.ptr == nil {
		return 0, io.EOF
	}
	if len(p) < v.FrameBytes {
		return 0, fmt.Errorf("media: frame buffer is %d bytes, want %d", len(p), v.FrameBytes)
	}
	var errPtr *C.char
	rc := C.goi_media_read_video(v.ptr, unsafe.Pointer(&p[0]), C.int(v.FrameBytes), &errPtr)
	switch rc {
	case 1:
		return v.FrameBytes, nil
	case 0:
		return 0, io.EOF
	default:
		err := cError(errPtr)
		v.lastErr = err.Error()
		return 0, err
	}
}

// Close cancels the reader.
func (v *Video) Close() error {
	if v != nil && v.ptr != nil {
		C.goi_media_close_video(v.ptr)
		v.ptr = nil
	}
	return nil
}

// AV is the desktop combined decoder's API on iOS, where it is not used: the
// player keeps AVFoundation's separate readers.
type AV struct{}

// CombinedSupported reports that iOS does not use the single-process decoder.
func CombinedSupported() bool { return false }

func OpenAV(src string, w, h, rate, channels int, offset time.Duration, hw, behind, live bool, track int, fps float64, referer string) (*AV, error) {
	return nil, fmt.Errorf("media: combined decoder is not supported on iOS")
}
func (a *AV) SetReadTimeout(d time.Duration)  {}
func (a *AV) Stderr() string                  { return "" }
func (a *AV) ReadVideo(b []byte) (int, error) { return 0, io.EOF }
func (a *AV) ReadAudio(b []byte) (int, error) { return 0, io.EOF }
func (a *AV) Close() error                    { return nil }

// PCM streams little-endian signed 16-bit samples decoded by AVFoundation.
type PCM struct {
	ptr      unsafe.Pointer
	Rate     int
	Channels int
	timeout  time.Duration
	lastErr  string
	closed   bool
}

// OpenPCM starts decoding track at rate and channels from offset.
func OpenPCM(src string, rate, channels int, offset time.Duration, track int, referer string) (*PCM, error) {
	if rate <= 0 {
		rate = 48000
	}
	if channels <= 0 {
		channels = 2
	}
	csrc := C.CString(src)
	defer C.free(unsafe.Pointer(csrc))
	var errPtr *C.char
	ptr := C.goi_media_open_pcm(csrc, C.int(rate), C.int(channels), C.double(offset.Seconds()), C.int(track), &errPtr)
	if ptr == nil {
		return nil, cError(errPtr)
	}
	return &PCM{ptr: ptr, Rate: rate, Channels: channels}, nil
}

func (p *PCM) SetReadTimeout(d time.Duration) { p.timeout = d }
func (p *PCM) Stderr() string                 { return p.lastErr }

// Read fills b with PCM samples, returning io.EOF when the stream ends. A
// short final read is returned with a nil error, matching the ffmpeg backend.
func (p *PCM) Read(b []byte) (int, error) {
	if p == nil || p.ptr == nil || len(b) == 0 {
		return 0, io.EOF
	}
	var eof C.int
	var errPtr *C.char
	n := C.goi_media_read_pcm(p.ptr, unsafe.Pointer(&b[0]), C.int(len(b)), &eof, &errPtr)
	if n < 0 {
		err := cError(errPtr)
		p.lastErr = err.Error()
		return 0, err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

// Close cancels the audio reader.
func (p *PCM) Close() error {
	if p != nil && p.ptr != nil {
		C.goi_media_close_pcm(p.ptr)
		p.ptr = nil
		p.closed = true
	}
	return nil
}
