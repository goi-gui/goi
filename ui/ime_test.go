package ui

import (
	"testing"
	"time"
)

// TestAdvanceImeFollowsTheKeyboard: the design's client area starts from rest,
// accelerates towards the reported keyboard height and settles there in about a
// quarter of a second, without overshooting.
func TestAdvanceImeFollowsTheKeyboard(t *testing.T) {
	d := &gpuDriver{}
	frame := (time.Second / 60).Seconds()
	if h, moved := d.advanceIme(0, frame); h != 0 || moved {
		t.Fatalf("no keyboard = %v %v", h, moved)
	}
	// The first frame is a few pixels, not most of the way: an instant step is
	// what a phone shows as a jump.
	prev, _ := d.advanceIme(300, frame)
	if prev <= 0 || prev > 300/10 {
		t.Fatalf("first frame = %v, want a tenth of the slide at most", prev)
	}
	// It rises smoothly and never leaves more room than the keyboard takes.
	for i := 0; i < 8; i++ {
		h, _ := d.advanceIme(300, frame)
		if h < prev || h > 300 {
			t.Fatalf("frame %d = %v after %v, want a rise towards 300", i, h, prev)
		}
		prev = h
	}
	if prev < 120 {
		t.Fatalf("after about a sixth of a second = %v, want the slide under way", prev)
	}
	// A quarter of a second in, it is nearly there and still moving.
	var h float64
	for i := 0; i < 7; i++ {
		h, _ = d.advanceIme(300, frame)
	}
	if h < 200 || h > 299 {
		t.Fatalf("after a quarter second = %v, want most but not all of 300", h)
	}
	// It settles, and then stops asking for frames.
	for i := 0; i < 60 && (d.imeNow != 300 || d.imeVel != 0); i++ {
		d.advanceIme(300, frame)
	}
	if d.imeNow != 300 || d.imeVel != 0 {
		t.Fatalf("settled = %v, want 300 at rest", d.imeNow)
	}
	if _, moved := d.advanceIme(300, frame); moved {
		t.Fatal("a resting keyboard asked for a frame")
	}
}

// TestAdvanceImeNeverOvershoots: closing the keyboard brings the design back to
// zero without leaving a negative hole, and a keyboard dragged away reports many
// heights that the design follows without restarting a slide.
func TestAdvanceImeNeverOvershoots(t *testing.T) {
	d := &gpuDriver{}
	frame := (time.Second / 60).Seconds()
	for i := 0; i < 120; i++ {
		d.advanceIme(300, frame)
	}
	if d.imeNow != 300 {
		t.Fatalf("opened to %v, want 300", d.imeNow)
	}
	for i := 0; i < 120; i++ {
		h, _ := d.advanceIme(0, frame)
		if h < 0 {
			t.Fatalf("frame %d = %v, below the keyboard", i, h)
		}
	}
	if d.imeNow != 0 || d.imeVel != 0 {
		t.Fatalf("closed = %v %v, want 0 at rest", d.imeNow, d.imeVel)
	}
	// A drag reports a smaller height every frame; the design stays above the
	// keyboard all the way down and follows it,
	for i := 0; i < 120; i++ {
		d.advanceIme(300, frame)
	}
	for target := 280.0; target >= 0; target -= 20 {
		h, _ := d.advanceIme(target, frame)
		if h < target {
			t.Fatalf("at target %v the design was at %v, below the keyboard", target, h)
		}
	}
}
