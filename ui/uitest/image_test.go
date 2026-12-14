//go:build !js && !wasip1 && !nogpu

package uitest_test

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/ui/uitest"
)

const imageDesign = `Window {
	width: 120
	height: 80
	background: #112233ff
	Column {
		padding: 10
		Rectangle {
			width: 40
			height: 30
			radius: 4
			background: #ff0000ff
		}
		Text {
			text: "Hi"
			fontSize: 16
			color: #ffffffff
		}
	}
}`

func TestHeadlessImage(t *testing.T) {
	snap, err := uitest.Build([]byte(imageDesign), 120, 80)
	if err != nil {
		t.Fatal(err)
	}
	img, err := snap.Image()
	if err != nil {
		if strings.Contains(err.Error(), "headless adapter") ||
			strings.Contains(err.Error(), "headless device") ||
			strings.Contains(err.Error(), "headless instance") {
			t.Skipf("headless GPU unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 120 || img.Bounds().Dy() != 80 {
		t.Fatalf("image size = %v", img.Bounds())
	}
	at := func(x, y int) (r, g, b, a byte) {
		i := y*img.Stride + x*4
		return img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]
	}
	if r, g, b, _ := at(1, 1); r != 0x11 || g != 0x22 || b != 0x33 {
		t.Fatalf("background pixel = %02x%02x%02x, want 112233", r, g, b)
	}
	if r, g, b, _ := at(20, 20); r < 200 || g > 20 || b > 20 {
		t.Fatalf("red rectangle pixel = %02x%02x%02x", r, g, b)
	}
	white := 0
	for y := 40; y < 78; y++ {
		for x := 10; x < 80; x++ {
			r, g, b, _ := at(x, y)
			if r > 180 && g > 180 && b > 180 {
				white++
			}
		}
	}
	if white == 0 {
		t.Fatal("text did not draw any light pixels")
	}
	uitest.GoldenImage(t, "image_design", img)
}
