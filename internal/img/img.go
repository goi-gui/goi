// Package img decodes image files into the one pixel format the renderer
// uploads, and packs several of them into a single GPU texture.
package img

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"  // register decoders for the file formats a design may use
	_ "image/jpeg" // register
	_ "image/png"  // register

	_ "golang.org/x/image/tiff" // register 8/16-bit TIFF

	webp "github.com/SeriousBug/webp-go-pure"
	"github.com/gen2brain/jxl"
)

// Data is a decoded image: tightly packed RGBA, straight (not premultiplied)
// alpha, ready to upload.
type Data struct {
	W, H int
	Pix  []byte
	// Gen counts in-place updates: an animation swaps Pix and bumps it, which
	// tells the renderer to upload this image's atlas region again instead of
	// packing a new one.
	Gen int
}

// Decode reads a PNG, JPEG, GIF, TIFF, WebP, JPEG XL or Radiance HDR file. HDR
// values are tone-mapped to sRGB for the RGBA renderer. Anything else is an
// error naming the format, so a typo in a path does not look like a decode failure.
func Decode(b []byte) (*Data, error) {
	if isHDR(b) {
		return decodeHDR(b)
	}
	if isWebP(b) {
		im, err := webp.Decode(b)
		if err != nil {
			return nil, fmt.Errorf("img: decode webp: %w", err)
		}
		return &Data{W: im.Width, H: im.Height, Pix: im.RGBA}, nil
	}
	if isJXL(b) {
		src, err := jxl.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("img: decode jxl: %w", err)
		}
		return FromImage(src), nil
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("img: decode: %w", err)
	}
	d := FromImage(src)
	applyICCColorSpace(d, b)
	return d, nil
}

// isWebP reports whether b starts with the RIFF/WEBP header. The decoder adds
// both still and animated WebP, which image.Decode does not know about.
func isWebP(b []byte) bool {
	return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
}

// isJXL reports whether b is a JPEG XL codestream or container. The decoder
// registers with image.Decode too, but a format check keeps the error clear.
func isJXL(b []byte) bool {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0x0A {
		return true
	}
	return len(b) >= 12 && string(b[:12]) == "\x00\x00\x00\x0cJXL \x0d\x0a\x87\x0a"
}

// FromImage converts any decoded image into the renderer's pixel format, which
// is what Image.SetImage accepts from Go.
func FromImage(src image.Image) *Data {
	if src == nil {
		return &Data{}
	}
	bd := src.Bounds()
	w, h := bd.Dx(), bd.Dy()
	if w <= 0 || h <= 0 {
		return &Data{}
	}
	// image.RGBA is premultiplied and may be a SubImage with a larger stride;
	// Data is tightly packed straight RGBA, so always convert through NRGBA.
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, bd.Min, draw.Src)
	return &Data{W: w, H: h, Pix: dst.Pix}
}

// Shelf is a simple rectangle packer: images are placed in rows on shelves, and
// when one does not fit the shelf is closed and a new one starts. It is exact
// for the common case of a few images of similar height, and cheap.
type Shelf struct {
	W, H     int
	x, y     int
	shelfH   int
	occupied bool
}

// Place returns the top-left corner for a w by h image, or false when it does
// not fit in the remaining space.
func (s *Shelf) Place(w, h int) (x, y int, ok bool) {
	if w <= 0 || h <= 0 || w > s.W {
		return 0, 0, false
	}
	if s.x+w > s.W {
		if !s.occupied {
			return 0, 0, false
		}
		s.y += s.shelfH
		s.x, s.shelfH = 0, 0
	}
	if s.y+h > s.H {
		return 0, 0, false
	}
	x, y = s.x, s.y
	s.x += w
	if h > s.shelfH {
		s.shelfH = h
	}
	s.occupied = true
	return x, y, true
}

// Region is a placement inside a packed texture.
type Region struct{ X, Y, W, H int }

// Scale returns a box-filtered copy of d at w by h. Nearest would look rough for
// a photo, and this only runs when an image is too large for the atlas.
func Scale(d *Data, w, h int) *Data {
	out := &Data{W: w, H: h, Pix: make([]byte, w*h*4)}
	ScaleInto(d, out)
	return out
}

// ScaleInto writes d into out, which must already be w by h. It is the same box
// filter Scale uses without the allocation, so a video frame can be scaled into
// a reused scratch buffer on every frame.
func ScaleInto(d, out *Data) {
	w, h := out.W, out.H
	if w <= 0 || h <= 0 || d.W <= 0 || d.H <= 0 ||
		len(d.Pix) < d.W*d.H*4 || len(out.Pix) < w*h*4 {
		return
	}
	sx, sy := float64(d.W)/float64(w), float64(d.H)/float64(h)
	for y := 0; y < h; y++ {
		y0, y1 := int(float64(y)*sy), int(float64(y+1)*sy)
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := int(float64(x)*sx), int(float64(x+1)*sx)
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, b, a uint32
			var n uint32
			for yy := y0; yy < y1 && yy < d.H; yy++ {
				for xx := x0; xx < x1 && xx < d.W; xx++ {
					i := (yy*d.W + xx) * 4
					r += uint32(d.Pix[i])
					g += uint32(d.Pix[i+1])
					b += uint32(d.Pix[i+2])
					a += uint32(d.Pix[i+3])
					n++
				}
			}
			if n == 0 {
				continue
			}
			i := (y*w + x) * 4
			out.Pix[i] = uint8(r / n)
			out.Pix[i+1] = uint8(g / n)
			out.Pix[i+2] = uint8(b / n)
			out.Pix[i+3] = uint8(a / n)
		}
	}
}
