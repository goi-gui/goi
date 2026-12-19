//go:build !ios

package media

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestAVDecodesBothStreams is the single-process contract: one ffmpeg command
// yields a video frame and PCM samples on its two outputs.
func TestAVDecodesBothStreams(t *testing.T) {
	path := fixture(t)
	dec, err := OpenAV(path, 80, 44, 48000, 2, 0, false, false, false, 0, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()

	frame := make([]byte, dec.FrameBytes)
	audio := make([]byte, 4096)
	var wg sync.WaitGroup
	var videoErr, audioErr error
	var audioN int
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, videoErr = dec.ReadVideo(frame)
	}()
	go func() {
		defer wg.Done()
		audioN, audioErr = dec.ReadAudio(audio)
	}()
	wg.Wait()
	if videoErr != nil {
		t.Fatalf("video read: %v", videoErr)
	}
	if audioErr != nil || audioN != len(audio) {
		t.Fatalf("audio read = %d, %v", audioN, audioErr)
	}
	bright := 0
	for i := 0; i < len(frame); i += 4 {
		if frame[i] > 40 || frame[i+1] > 40 || frame[i+2] > 40 {
			bright++
		}
	}
	if bright == 0 {
		t.Fatal("the combined decoder's first frame is black")
	}
	nonZeroAudio := false
	for _, b := range audio {
		if b != 0 {
			nonZeroAudio = true
			break
		}
	}
	if !nonZeroAudio {
		t.Fatal("the combined decoder returned silent PCM")
	}
}

// TestAVArgsHasOneInputAndTwoOutputs pins the point of the combined decoder:
// demuxing happens once, so both streams share one connection and timeline.
func TestAVArgsHasOneInputAndTwoOutputs(t *testing.T) {
	args := avArgs("https://example.com/live.m3u8", 640, 360, 48000, 2, 0, false, true, true, 0, 25, "https://livepush.io/",
		"tcp://127.0.0.1:1111", "tcp://127.0.0.1:2222")
	inputs := 0
	for _, a := range args {
		if a == "-i" {
			inputs++
		}
	}
	if inputs != 1 {
		t.Fatalf("combined decoder has %d inputs, want 1: %v", inputs, args)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "tcp://127.0.0.1:1111") || !strings.Contains(joined, "tcp://127.0.0.1:2222") {
		t.Fatalf("one output is missing: %v", args)
	}
	if !strings.Contains(joined, "-live_start_index -2") {
		t.Fatalf("the live start index is missing: %v", args)
	}
	if strings.Contains(joined, " -re ") {
		t.Fatalf("the combined decoder is paced by its bounded queue, not -re: %v", args)
	}
	if !strings.Contains(joined, "fps=25,scale=640:360") {
		t.Fatalf("the live video is not resampled to uniform frame times: %v", args)
	}
	if !strings.Contains(joined, "-referer https://livepush.io/") {
		t.Fatalf("the referer header is missing: %v", args)
	}
}

// TestAVCloseDoesNotWaitForStalledStream checks that closing the combined
// decoder kills a process stuck on the network instead of waiting for its read
// deadline.
func TestAVCloseDoesNotWaitForStalledStream(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg is not installed")
	}
	contacted := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case contacted <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer close(release)
	defer srv.Close()
	dec, err := OpenAV(srv.URL+"/live.m3u8", 320, 180, 48000, 2, 0, false, true, true, 0, 25, "")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-contacted:
	case <-time.After(5 * time.Second):
		_ = dec.Close()
		t.Fatal("the decoder never contacted the stream")
	}
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	_ = dec.Close()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("closing a stalled combined decoder took %v", d)
	}
}
