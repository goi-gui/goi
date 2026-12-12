package img

import (
	"image"
	"image/color"
	"testing"
)

// TestAverageIsTheMeanColour: a picture of two halves averages them, and the
// value is cached until Gen says the pixels changed.
func TestAverageIsTheMeanColour(t *testing.T) {
	d := &Data{W: 4, H: 2, Pix: make([]byte, 4*2*4)}
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			i := (y*4 + x) * 4
			c := color.RGBA{R: 255, A: 255}
			if x >= 2 {
				c = color.RGBA{B: 255, A: 255}
			}
			d.Pix[i], d.Pix[i+1], d.Pix[i+2], d.Pix[i+3] = c.R, c.G, c.B, c.A
		}
	}
	r, g, b := d.Average()
	if r < 0.45 || r > 0.55 || b < 0.45 || b > 0.55 || g > 0.01 {
		t.Fatalf("average = %v %v %v, want about half red and half blue", r, g, b)
	}
	// The cache follows Gen: a changed picture is read again.
	for i := 0; i < len(d.Pix); i += 4 {
		d.Pix[i], d.Pix[i+1], d.Pix[i+2] = 0, 255, 0
	}
	d.Gen++
	r, g, b = d.Average()
	if g < 0.9 || r > 0.1 || b > 0.1 {
		t.Fatalf("after a new generation average = %v %v %v, want green", r, g, b)
	}
}

var _ = image.Rect
