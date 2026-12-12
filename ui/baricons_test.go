package ui

import (
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/paint"
)

// TestBarIconsFollowTheBackdrop: a dark design behind the status bar gets light
// icons and a light one gets dark icons.
func TestBarIconsFollowTheBackdrop(t *testing.T) {
	d := &gpuDriver{barStatusLight: barIconsUnread, barNavLight: barIconsUnread}
	d.list.Ops = append(d.list.Ops,
		paint.Op{Kind: paint.Fill, Rect: [4]float32{0, 0, 400, 40}, Color: 0x101010FF},
		paint.Op{Kind: paint.Fill, Rect: [4]float32{0, 760, 400, 40}, Color: 0xFFFFFFFF},
	)
	if !d.barIconsLight(0, 24, d.barStatusLight, false) {
		t.Fatal("a dark backdrop wants light icons")
	}
	if d.barIconsLight(776, 800, d.barNavLight, true) {
		t.Fatal("a light backdrop wants dark icons")
	}
}

// TestBarIconsHysteresis: inside the band where both read well, the previous
// choice stands, so a scrolled gradient does not flicker the icons.
func TestBarIconsHysteresis(t *testing.T) {
	d := &gpuDriver{}
	// The sRGB value whose linear luminance sits in the middle of the band.
	grey := 1.055*math.Pow(0.5, 1/2.4) - 0.055
	g := uint32(math.Round(grey * 255))
	d.list.Ops = append(d.list.Ops, paint.Op{Kind: paint.Fill, Rect: [4]float32{0, 0, 400, 100}, Color: g<<24 | g<<16 | g<<8 | 0xFF})
	l := relativeLuminance(grey, grey, grey)
	if l <= barDarkBelow || l >= barLightAbove {
		t.Fatalf("band grey luminance = %v, not inside the band", l)
	}
	// Mid grey is inside the band, so the previous choice is kept both ways.
	if !d.barIconsLight(0, 40, 1, false) {
		t.Fatal("light icons were not kept")
	}
	if d.barIconsLight(0, 40, 0, true) {
		t.Fatal("dark icons were not kept")
	}
	// With no previous choice, the midpoint of the band takes the darker side:
	// the luminance has to be under it to ask for light icons.
	if d.barIconsLight(0, 40, barIconsUnread, false) {
		t.Fatal("the band's midpoint chose light icons")
	}
}

// TestBarIconsThemeFallback: a band nothing draws in shows the scheme's surface,
// which is what the theme's own dark mode says.
func TestBarIconsThemeFallback(t *testing.T) {
	d := &gpuDriver{}
	if !d.barIconsLight(0, 24, barIconsUnread, true) {
		t.Fatal("a dark theme's empty band wants light icons")
	}
	if d.barIconsLight(0, 24, barIconsUnread, false) {
		t.Fatal("a light theme's empty band wants dark icons")
	}
}
