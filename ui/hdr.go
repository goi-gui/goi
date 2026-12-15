package ui

import (
	"image"
	"image/png"
	"io"

	"github.com/goi-gui/goi/internal/img"
)

// HDRDecodeOptions controls HDR tone mapping and exposure. See
// [DecodeHDRImage] and [EncodeHDRPNG].
type HDRDecodeOptions = img.HDRDecodeOptions

// HDRImage holds linear scene-referred pixels from a Radiance HDR file. The
// original values stay in memory, so callers can tone-map again with another
// exposure or curve without decoding the file again.
type HDRImage struct {
	p *img.HDRImage
}

// DecodeHDR parses Radiance HDR (.hdr / RGBE) bytes into linear pixels.
func DecodeHDR(data []byte) (*HDRImage, error) {
	h, err := img.DecodeHDR(data)
	if err != nil {
		return nil, err
	}
	return &HDRImage{p: h}, nil
}

// Size returns the HDR image dimensions.
func (h *HDRImage) Size() (int, int) {
	if h == nil || h.p == nil {
		return 0, 0
	}
	return h.p.W, h.p.H
}

// ToneMap converts the HDR pixels to an opaque sRGB RGBA image. Exposure <= 0
// uses 0.6; ToneMap is "aces" (default), "reinhard" or "linear".
func (h *HDRImage) ToneMap(opt HDRDecodeOptions) (*image.RGBA, error) {
	if h == nil || h.p == nil {
		return nil, ErrHDRInvalid
	}
	d, err := h.p.ToneMap(opt)
	if err != nil {
		return nil, err
	}
	return &image.RGBA{Pix: d.Pix, Stride: d.W * 4, Rect: image.Rect(0, 0, d.W, d.H)}, nil
}

// ToneMap16 converts the HDR pixels to a 16-bit sRGB NRGBA64 image for PNG
// export without the banding of 8-bit output.
func (h *HDRImage) ToneMap16(opt HDRDecodeOptions) (*image.NRGBA64, error) {
	if h == nil || h.p == nil {
		return nil, ErrHDRInvalid
	}
	return h.p.ToneMap16(opt)
}

// IsHDRImage reports whether data starts with a Radiance HDR header.
func IsHDRImage(data []byte) bool { return img.IsHDR(data) }

// DecodeHDRImage parses and tone-maps a Radiance HDR file in one call.
func DecodeHDRImage(data []byte, opt HDRDecodeOptions) (*image.RGBA, error) {
	h, err := DecodeHDR(data)
	if err != nil {
		return nil, err
	}
	return h.ToneMap(opt)
}

// EncodeHDRPNG writes a tone-mapped 16-bit PNG of the HDR image. SDR
// tone-mapped output is the default; the file remains sRGB-encoded 16-bit PNG.
func EncodeHDRPNG(w io.Writer, h *HDRImage, opt HDRDecodeOptions) error {
	if h == nil || h.p == nil {
		return ErrHDRInvalid
	}
	img16, err := h.p.ToneMap16(opt)
	if err != nil {
		return err
	}
	return png.Encode(w, img16)
}

var ErrHDRInvalid = hdrInvalidError{}

type hdrInvalidError struct{}

func (hdrInvalidError) Error() string { return "ui: HDR image is empty or invalid" }
