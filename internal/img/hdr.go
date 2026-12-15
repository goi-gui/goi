package img

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// Radiance HDR (RGBE) decoding: header, resolution line and per-scanline
// new-style RLE or old flat pixels, tone-mapped to SDR sRGB for the RGBA
// renderer.
const (
	hdrExposure     = 0.6
	maxHDRPixels    = 32_000_000
	maxHDRDimension = 16384
)

func isHDR(b []byte) bool {
	return bytes.HasPrefix(b, []byte("#?RADIANCE")) || bytes.HasPrefix(b, []byte("#?RGBE"))
}

func decodeHDR(b []byte) (*Data, error) {
	r := bufio.NewReader(bytes.NewReader(b))
	first, err := r.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("img: hdr: %w", err)
	}
	switch strings.TrimSpace(first) {
	case "#?RADIANCE", "#?RGBE":
	default:
		return nil, fmt.Errorf("img: hdr: not a Radiance HDR file")
	}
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
	out := &Data{W: xSize, H: ySize, Pix: make([]byte, xSize*ySize*4)}
	row := make([]byte, xSize*4)
	scratch := make([]byte, xSize*4)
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
			rr, gg, bb := hdrPixel(row[x*4 : x*4+4])
			at := (dy*xSize + dx) * 4
			out.Pix[at] = rr
			out.Pix[at+1] = gg
			out.Pix[at+2] = bb
			out.Pix[at+3] = 255
		}
	}
	return out, nil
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
					return fmt.Errorf("invalid RLE run")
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
					return fmt.Errorf("invalid RLE literal")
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
				return fmt.Errorf("invalid old-style RLE run")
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

// hdrPixel tone-maps one RGBE pixel to sRGB bytes. RGBE stores a shared
// exponent: component * 2^(exponent-136) gives linear scene-referred values.
func hdrPixel(p []byte) (uint8, uint8, uint8) {
	e := p[3]
	if e == 0 {
		return 0, 0, 0
	}
	f := math.Ldexp(1, int(e)-136)
	return hdrChannel(float64(p[0]) * f), hdrChannel(float64(p[1]) * f), hdrChannel(float64(p[2]) * f)
}

func hdrChannel(v float64) uint8 {
	if v <= 0 || math.IsNaN(v) {
		return 0
	}
	if math.IsInf(v, 1) {
		return 255
	}
	x := v * hdrExposure
	// ACES filmic curve (Krzysztof Narkowicz fit), then linear to sRGB.
	y := (x * (2.51*x + 0.03)) / (x*(2.43*x+0.59) + 0.14)
	if y <= 0 {
		return 0
	}
	if y >= 1 {
		return 255
	}
	if y <= 0.0031308 {
		y *= 12.92
	} else {
		y = 1.055*math.Pow(y, 1/2.4) - 0.055
	}
	if y <= 0 {
		return 0
	}
	if y >= 1 {
		return 255
	}
	return uint8(math.Round(y * 255))
}
