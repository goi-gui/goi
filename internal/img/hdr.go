package img

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/widecolor"
)

// Radiance HDR (RGBE) decoding: header, resolution line and per-scanline
// new-style RLE or old flat pixels. Values are kept as linear light in
// HDRImage and tone-mapped to sRGB for the RGBA renderer.
const (
	hdrExposure     = 0.6
	maxHDRPixels    = 8_000_000
	maxHDRDimension = 8192
)

// HDRDecodeOptions controls tone mapping of Radiance HDR images.
// Exposure <= 0 uses the default 0.6 scene exposure multiplier. ToneMap is
// "aces" (default), "reinhard", "filmic" or "linear".
type HDRDecodeOptions struct {
	Exposure float64
	ToneMap  string
}

// HDRImage holds linear scene-referred RGB values from one HDR image. The
// original values stay available so the app can tone-map again with another
// exposure or curve without re-reading the file.
type HDRImage struct {
	W, H int
	Pix  []float32 // tightly packed linear RGB, len = W*H*3
}

// IsHDR reports whether b begins with a Radiance HDR signature.
func IsHDR(b []byte) bool { return isHDR(b) }

func isHDR(b []byte) bool {
	return bytes.HasPrefix(b, []byte("#?RADIANCE")) || bytes.HasPrefix(b, []byte("#?RGBE"))
}

// toneMapFast is ToneMapValue with the exposure and curve already resolved, for
// the per-channel pixel loops.
func toneMapFast(v, exposure float64, mode int) float64 {
	if v <= 0 || math.IsNaN(v) {
		return 0
	}
	if math.IsInf(v, 1) {
		return 1
	}
	x := v * exposure
	if math.IsInf(x, 1) {
		return 1
	}
	var y float64
	switch mode {
	case 1:
		y = x / (1 + x)
	case 2:
		y = (x * (0.8*x + 0.05)) / (x*(0.9*x+0.75) + 0.14)
	case 3:
		y = x
	default:
		y = (x * (2.51*x + 0.03)) / (x*(2.43*x+0.59) + 0.14)
	}
	if math.IsNaN(y) || y <= 0 {
		return 0
	}
	if y >= 1 {
		return 1
	}
	return y
}

func validateToneMap(mode string) string {
	switch mode {
	case "", "aces":
		return "aces"
	case "reinhard", "filmic", "linear":
		return mode
	}
	return ""
}

// ToneMap converts linear HDR pixels to opaque sRGB RGBA bytes.
func (h *HDRImage) ToneMap(opt HDRDecodeOptions) (*Data, error) {
	mode := validateToneMap(opt.ToneMap)
	if mode == "" {
		return nil, fmt.Errorf("img: hdr: unknown tone map %q (use aces, reinhard, filmic or linear)", opt.ToneMap)
	}
	if h == nil || h.W <= 0 || h.H <= 0 || len(h.Pix) < h.W*h.H*3 {
		return nil, errors.New("img: hdr: empty image")
	}
	exposure := opt.Exposure
	if exposure <= 0 {
		exposure = hdrExposure
	}
	modeIdx := 0
	switch mode {
	case "reinhard":
		modeIdx = 1
	case "filmic":
		modeIdx = 2
	case "linear":
		modeIdx = 3
	}
	out := &Data{W: h.W, H: h.H, Pix: make([]byte, h.W*h.H*4)}
	for i := 0; i < h.W*h.H; i++ {
		r := toneMapFast(float64(h.Pix[i*3]), exposure, modeIdx)
		g := toneMapFast(float64(h.Pix[i*3+1]), exposure, modeIdx)
		b := toneMapFast(float64(h.Pix[i*3+2]), exposure, modeIdx)
		at := i * 4
		out.Pix[at] = uint8(math.Round(widecolor.LinearToSRGB(r) * 255))
		out.Pix[at+1] = uint8(math.Round(widecolor.LinearToSRGB(g) * 255))
		out.Pix[at+2] = uint8(math.Round(widecolor.LinearToSRGB(b) * 255))
		out.Pix[at+3] = 255
	}
	return out, nil
}

// ToneMap16 converts linear HDR pixels to a 16-bit sRGB NRGBA64 image for
// higher-precision PNG export. It uses the same tone-mapping options as
// ToneMap.
func (h *HDRImage) ToneMap16(opt HDRDecodeOptions) (*image.NRGBA64, error) {
	mode := validateToneMap(opt.ToneMap)
	if mode == "" {
		return nil, fmt.Errorf("img: hdr: unknown tone map %q (use aces, reinhard, filmic or linear)", opt.ToneMap)
	}
	if h == nil || h.W <= 0 || h.H <= 0 || len(h.Pix) < h.W*h.H*3 {
		return nil, errors.New("img: hdr: empty image")
	}
	exposure := opt.Exposure
	if exposure <= 0 {
		exposure = hdrExposure
	}
	modeIdx := 0
	switch mode {
	case "reinhard":
		modeIdx = 1
	case "filmic":
		modeIdx = 2
	case "linear":
		modeIdx = 3
	}
	out := image.NewNRGBA64(image.Rect(0, 0, h.W, h.H))
	map16 := func(v float32) uint16 {
		y := toneMapFast(float64(v), exposure, modeIdx)
		return uint16(math.Round(widecolor.LinearToSRGB(y) * 65535))
	}
	for i := 0; i < h.W*h.H; i++ {
		at := i * 4
		r := map16(h.Pix[i*3])
		g := map16(h.Pix[i*3+1])
		b := map16(h.Pix[i*3+2])
		out.Pix[at] = byte(r >> 8)
		out.Pix[at+1] = byte(r)
		out.Pix[at+2] = byte(g >> 8)
		out.Pix[at+3] = byte(g)
		out.Pix[at+4] = byte(b >> 8)
		out.Pix[at+5] = byte(b)
		out.Pix[at+6], out.Pix[at+7] = 0xFF, 0xFF
	}
	return out, nil
}

// DecodeHDR parses a Radiance HDR file into linear pixels without tone mapping.
func DecodeHDR(b []byte) (*HDRImage, error) { return decodeHDRLinear(b) }

// decodeHDR decodes and tone-maps with default options for img.Decode.
func decodeHDR(b []byte) (*Data, error) {
	h, err := decodeHDRLinear(b)
	if err != nil {
		return nil, err
	}
	return h.ToneMap(HDRDecodeOptions{})
}

func decodeHDRLinear(b []byte) (*HDRImage, error) {
	r := bufio.NewReader(bytes.NewReader(b))
	first, err := r.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("img: hdr: %w", err)
	}
	switch strings.TrimSpace(first) {
	case "#?RADIANCE", "#?RGBE":
	default:
		return nil, errors.New("img: hdr: not a Radiance HDR file")
	}
	headerExposure := 1.0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("img: hdr: header: %w", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			break
		}
		if strings.HasPrefix(line, "FORMAT=") && line != "FORMAT=32-bit_rle_rgbe" {
			return nil, fmt.Errorf("img: hdr: unsupported format %q", line)
		}
		if strings.HasPrefix(line, "EXPOSURE=") {
			if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, "EXPOSURE=")), 64); err == nil && v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) {
				headerExposure *= v
			}
		}
	}
	resLine, err := r.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("img: hdr: resolution: %w", err)
	}
	fields := strings.Fields(resLine)
	if len(fields) != 4 {
		return nil, fmt.Errorf("img: hdr: malformed resolution line %q", strings.TrimSpace(resLine))
	}
	ySign, yAxis, err := parseHDRAxisToken(fields[0])
	if err != nil {
		return nil, err
	}
	ySize, err := strconv.Atoi(fields[1])
	if err != nil || ySize <= 0 {
		return nil, fmt.Errorf("img: hdr: malformed resolution token %q", fields[1])
	}
	xSign, xAxis, err := parseHDRAxisToken(fields[2])
	if err != nil {
		return nil, err
	}
	xSize, err := strconv.Atoi(fields[3])
	if err != nil || xSize <= 0 {
		return nil, fmt.Errorf("img: hdr: malformed resolution token %q", fields[3])
	}
	if yAxis != 'Y' || xAxis != 'X' {
		return nil, fmt.Errorf("img: hdr: unsupported orientation %q", strings.TrimSpace(resLine))
	}
	if ySize > maxHDRDimension || xSize > maxHDRDimension || int64(xSize)*int64(ySize) > maxHDRPixels {
		return nil, fmt.Errorf("img: hdr: image %dx%d is too large", xSize, ySize)
	}
	out := &HDRImage{W: xSize, H: ySize, Pix: make([]float32, xSize*ySize*3)}
	row := make([]byte, xSize*4)
	scratch := make([]byte, xSize*4)
	invExposure := 1.0 / headerExposure
	for y := 0; y < ySize; y++ {
		if err := readHDRRow(r, row, scratch, xSize); err != nil {
			return nil, fmt.Errorf("img: hdr: row %d: %w", y, err)
		}
		dy := y
		if ySign > 0 {
			dy = ySize - 1 - y
		}
		for x := 0; x < xSize; x++ {
			dx := x
			if xSign < 0 {
				dx = xSize - 1 - x
			}
			rr, gg, bb := hdrLinear(row[x*4 : x*4+4])
			at := (dy*xSize + dx) * 3
			out.Pix[at] = float32(sanitizeHDR(rr * invExposure))
			out.Pix[at+1] = float32(sanitizeHDR(gg * invExposure))
			out.Pix[at+2] = float32(sanitizeHDR(bb * invExposure))
		}
	}
	return out, nil
}

const maxHDRLinear = 65504

// sanitizeHDR keeps a linear channel finite and inside the half-float ceiling,
// so a corrupt exponent or header cannot poison tone mapping with NaN or Inf.
func sanitizeHDR(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if math.IsInf(v, 1) || v > maxHDRLinear {
		return maxHDRLinear
	}
	return v
}

func parseHDRAxisToken(s string) (sign int, axis byte, err error) {
	if len(s) != 2 {
		return 0, 0, fmt.Errorf("img: hdr: malformed resolution token %q", s)
	}
	switch s[0] {
	case '-':
		sign = -1
	case '+':
		sign = 1
	default:
		return 0, 0, fmt.Errorf("img: hdr: malformed resolution token %q", s)
	}
	return sign, s[1], nil
}

func readHDRRow(r *bufio.Reader, row, scratch []byte, w int) error {
	if w < 8 || w > 32767 {
		return readHDRFlat(r, row, w, 0)
	}
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return err
	}
	newRLE := head[0] == 2 && head[1] == 2 && head[2]&0x80 == 0 && int(head[2])<<8|int(head[3]) == w
	if !newRLE {
		copy(row[:4], head[:])
		return readHDRFlat(r, row, w, 1)
	}
	for c := 0; c < 4; c++ {
		x := 0
		base := c * w
		for x < w {
			b, err := r.ReadByte()
			if err != nil {
				return err
			}
			count := int(b)
			if count > 128 {
				count -= 128
				if count == 0 || x+count > w {
					return errors.New("invalid RLE run")
				}
				val, err := r.ReadByte()
				if err != nil {
					return err
				}
				for i := 0; i < count; i++ {
					scratch[base+x] = val
					x++
				}
			} else {
				if count == 0 || x+count > w {
					return errors.New("invalid RLE literal")
				}
				for i := 0; i < count; i++ {
					val, err := r.ReadByte()
					if err != nil {
						return err
					}
					scratch[base+x] = val
					x++
				}
			}
		}
	}
	for x := 0; x < w; x++ {
		row[x*4] = scratch[x]
		row[x*4+1] = scratch[w+x]
		row[x*4+2] = scratch[2*w+x]
		row[x*4+3] = scratch[3*w+x]
	}
	return nil
}

func readHDRFlat(r *bufio.Reader, row []byte, w, start int) error {
	x := start
	for x < w {
		var px [4]byte
		if _, err := io.ReadFull(r, px[:]); err != nil {
			return err
		}
		if px[0] == 1 && px[1] == 1 && px[2] == 1 && x > 0 {
			count := int(px[3])
			if count == 0 || x+count > w {
				return errors.New("invalid old-style RLE run")
			}
			prev := row[(x-1)*4 : x*4]
			for i := 0; i < count; i++ {
				copy(row[x*4:x*4+4], prev)
				x++
			}
			continue
		}
		copy(row[x*4:x*4+4], px[:])
		x++
	}
	return nil
}

func hdrLinear(p []byte) (float64, float64, float64) {
	e := p[3]
	if e == 0 {
		return 0, 0, 0
	}
	f := math.Ldexp(1, int(e)-136)
	return float64(p[0]) * f, float64(p[1]) * f, float64(p[2]) * f
}

// hdrPixel is the legacy tone-mapped helper kept for tests.
func hdrPixel(p []byte) (uint8, uint8, uint8) {
	r, g, b := hdrLinear(p)
	h := &HDRImage{W: 1, H: 1, Pix: []float32{float32(r), float32(g), float32(b)}}
	d, _ := h.ToneMap(HDRDecodeOptions{})
	return d.Pix[0], d.Pix[1], d.Pix[2]
}
