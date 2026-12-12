package ui

import (
	"testing"
	"time"
)

// TestAdvanceImeEasesTowardsTheReportedHeight: the design's client area eases
// to the keyboard height over about a quarter of a second instead of landing on
// it in the frame the phone reports it.
func TestAdvanceImeEasesTowardsTheReportedHeight(t *testing.T) {
	d := &gpuDriver{}
	frame := (time.Second / 60).Seconds()
	if h, moved := d.advanceIme(0, frame); h != 0 || moved {
		t.Fatalf("no keyboard = %v %v", h, moved)
	}
	h, moved := d.advanceIme(300, frame)
	if !moved || h <= 0 || h > 100 {
		t.Fatalf("first frame = %v %v, want a small step", h, moved)
	}
	// Half a slide in, most of the distance is covered but not all of it.
	for i := 0; i < 7; i++ {
		h, _ = d.advanceIme(300, frame)
	}
	if h < 180 || h > 299 {
		t.Fatalf("after a quarter second = %v, want most but not all of 300", h)
	}
	// It settles, and then stops asking for frames.
	for i := 0; i < 60 && (moved || h != 300); i++ {
		h, moved = d.advanceIme(300, frame)
	}
	if h != 300 || moved {
		t.Fatalf("settled = %v %v, want 300 and still", h, moved)
	}
	if _, moved := d.advanceIme(300, frame); moved {
		t.Fatal("a resting keyboard asked for a frame")
	}
}

// TestAdvanceImeFollowsADrag: a keyboard dragged away reports many heights, and
// the design follows them down instead of restarting a slide each report.
func TestAdvanceImeFollowsADrag(t *testing.T) {
	d := &gpuDriver{}
	d.imeNow = 300
	frame := (time.Second / 60).Seconds()
	for target := 280.0; target >= 0; target -= 20 {
		h, _ := d.advanceIme(target, frame)
		if h < target {
			t.Fatalf("at target %v the design was at %v, below the keyboard", target, h)
		}
	}
	// Once the drag stops, so does the design, a few frames later.
	for i := 0; i < 30 && d.imeNow != 0; i++ {
		d.advanceIme(0, frame)
	}
	if d.imeNow != 0 {
		t.Fatalf("after the drag = %v, want 0", d.imeNow)
	}
}
