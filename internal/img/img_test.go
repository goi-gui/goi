package img

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/gen2brain/jxl"
)

func TestDecodePNGAndScale(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			src.Set(x, y, color.RGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	d, err := Decode(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if d.W != 8 || d.H != 4 || len(d.Pix) != 8*4*4 {
		t.Fatalf("decoded %dx%d with %d bytes", d.W, d.H, len(d.Pix))
	}
	if d.Pix[0] != 10 || d.Pix[3] != 255 {
		t.Fatalf("pixel = %v", d.Pix[:4])
	}

	small := Scale(d, 2, 1)
	if small.W != 2 || small.H != 1 {
		t.Fatalf("scaled to %dx%d", small.W, small.H)
	}
	if small.Pix[0] != 10 || small.Pix[3] != 255 {
		t.Fatalf("scaled pixel = %v", small.Pix[:4])
	}

	if _, err := Decode([]byte("not an image")); err == nil {
		t.Fatal("garbage decoded")
	}
}

// TestDecodeWebP wires the WebP decoder into the formats a design can use: a
// still WebP decodes like any bitmap and is not mistaken for an animation.
func TestDecodeWebP(t *testing.T) {
	b, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvA0AAAAdQiirUo/+BiOh/AAA=")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if d.W != 4 || d.H != 2 || len(d.Pix) != 4*2*4 {
		t.Fatalf("decoded %dx%d with %d bytes", d.W, d.H, len(d.Pix))
	}
	if d.Pix[0] != 10 || d.Pix[1] != 20 || d.Pix[2] != 30 || d.Pix[3] != 255 {
		t.Fatalf("pixel = %v", d.Pix[:4])
	}
	if first, anim, err := DecodeAnimated(b); err != nil || anim != nil || first.W != 4 {
		t.Fatalf("DecodeAnimated = %v,%v,%v, want a still WebP", first, anim, err)
	}
}

// TestDecodeJXL round-trips a still JPEG XL through the decoder a design uses.
func TestDecodeJXL(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			src.Set(x, y, color.NRGBA{R: 200, G: 40, B: 10, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jxl.Encode(&buf, src, jxl.EncodeOptions{Lossless: true}); err != nil {
		t.Fatal(err)
	}
	d, err := Decode(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if d.W != 4 || d.H != 3 || len(d.Pix) != 4*3*4 {
		t.Fatalf("decoded %dx%d with %d bytes", d.W, d.H, len(d.Pix))
	}
	if d.Pix[0] != 200 || d.Pix[1] != 40 || d.Pix[2] != 10 || d.Pix[3] != 255 {
		t.Fatalf("pixel = %v", d.Pix[:4])
	}
	if first, anim, err := DecodeAnimated(buf.Bytes()); err != nil || anim != nil || first.W != 4 {
		t.Fatalf("DecodeAnimated = %v,%v,%v, want a still JPEG XL", first, anim, err)
	}
}

func TestShelfWrapsRows(t *testing.T) {
	s := Shelf{W: 10, H: 10}
	if x, y, ok := s.Place(6, 4); !ok || x != 0 || y != 0 {
		t.Fatalf("first = %d,%d %v", x, y, ok)
	}
	// 6 wide does not fit beside the first, so it moves to a new shelf.
	if x, y, ok := s.Place(6, 4); !ok || x != 0 || y != 4 {
		t.Fatalf("second = %d,%d %v", x, y, ok)
	}
	if _, _, ok := s.Place(6, 6); ok {
		t.Fatal("placed an image past the bottom")
	}
	if _, _, ok := s.Place(11, 1); ok {
		t.Fatal("placed an image wider than the atlas")
	}
}

// BenchmarkScaleVsScaleInto is the video frame's per-frame cost: the allocating
// form re-sizes a 1280x720 frame to its packed 640x360 copy, and the scratch
// form writes into the buffer the renderer already has.
func BenchmarkScaleVsScaleInto(b *testing.B) {
	src := &Data{W: 1280, H: 720, Pix: make([]byte, 1280*720*4)}
	b.Run("Scale", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = Scale(src, 640, 360)
		}
	})
	dst := &Data{W: 640, H: 360, Pix: make([]byte, 640*360*4)}
	b.Run("ScaleInto", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			ScaleInto(src, dst)
		}
	})
}

func TestFromImageStraightAlphaAndSubImage(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	src.SetNRGBA(1, 1, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	d := FromImage(src)
	pix := d.Pix[(1*4+1)*4:]
	if pix[0] != 200 || pix[1] != 100 || pix[2] != 50 || pix[3] != 128 {
		t.Fatalf("straight pixel = %v, want 200,100,50,128", pix[:4])
	}
	// A sub-image with a non-tight stride must still decode at the right size.
	big := image.NewRGBA(image.Rect(0, 0, 4, 4))
	big.SetRGBA(2, 2, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	sub := big.SubImage(image.Rect(1, 1, 3, 3))
	sd := FromImage(sub)
	if sd.W != 2 || sd.H != 2 || len(sd.Pix) != 16 {
		t.Fatalf("sub-image = %dx%d len %d", sd.W, sd.H, len(sd.Pix))
	}
	sp := sd.Pix[(1*2+1)*4:]
	if sp[0] != 255 || sp[3] != 255 {
		t.Fatalf("sub-image pixel = %v", sp[:4])
	}
}
