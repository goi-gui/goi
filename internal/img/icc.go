package img

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/goi-gui/goi/internal/widecolor"
)

// profileColorSpace extracts an embedded ICC profile from PNG or JPEG data and
// returns "p3" for Display P3, "srgb" for sRGB, or "unknown".
func profileColorSpace(data []byte) string {
	profile := iccFromPNG(data)
	if profile == nil {
		profile = iccFromJPEG(data)
	}
	if profile == nil {
		return ""
	}
	return iccColorSpace(profile)
}

func iccFromPNG(b []byte) []byte {
	if len(b) < 8 || !bytes.Equal(b[:8], []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return nil
	}
	off := 8
	for off+12 <= len(b) {
		n := int(binary.BigEndian.Uint32(b[off : off+4]))
		typ := string(b[off+4 : off+8])
		if n < 0 || off+12+n > len(b) {
			return nil
		}
		data := b[off+8 : off+8+n]
		if typ == "iCCP" {
			// profile name, NUL, compression method (0), zlib stream.
			z := bytes.IndexByte(data, 0)
			if z < 0 || z+2 > len(data) || data[z+1] != 0 {
				return nil
			}
			zr, err := zlib.NewReader(bytes.NewReader(data[z+2:]))
			if err != nil {
				return nil
			}
			prof, err := io.ReadAll(io.LimitReader(zr, 4<<20))
			zr.Close()
			if err != nil {
				return nil
			}
			return prof
		}
		if typ == "IDAT" || typ == "IEND" {
			return nil
		}
		off += 12 + n
	}
	return nil
}

func iccFromJPEG(b []byte) []byte {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return nil
	}
	type chunk struct {
		seq, total int
		data       []byte
	}
	var chunks []chunk
	off := 2
	for off+4 <= len(b) {
		if b[off] != 0xFF {
			break
		}
		for off < len(b) && b[off] == 0xFF {
			off++
		}
		if off >= len(b) {
			break
		}
		marker := b[off]
		off++
		if marker == 0xD9 || marker == 0xDA {
			break
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if off+2 > len(b) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(b[off : off+2]))
		if segLen < 2 || off+segLen > len(b) {
			break
		}
		seg := b[off+2 : off+segLen]
		off += segLen
		if marker == 0xE2 && bytes.HasPrefix(seg, []byte("ICC_PROFILE\x00")) && len(seg) >= 14 {
			chunks = append(chunks, chunk{seq: int(seg[12]), total: int(seg[13]), data: seg[14:]})
		}
	}
	if len(chunks) == 0 {
		return nil
	}
	total := chunks[0].total
	if total <= 0 || total > 255 {
		return nil
	}
	parts := make([][]byte, total+1)
	for _, c := range chunks {
		if c.total != total || c.seq < 1 || c.seq > total {
			return nil
		}
		parts[c.seq] = c.data
	}
	var out bytes.Buffer
	for i := 1; i <= total; i++ {
		if parts[i] == nil {
			return nil
		}
		out.Write(parts[i])
	}
	return out.Bytes()
}

func iccColorSpace(profile []byte) string {
	if len(profile) < 132 || string(profile[36:40]) != "acsp" {
		return "unknown"
	}
	tagCount := int(binary.BigEndian.Uint32(profile[128:132]))
	if tagCount < 0 || tagCount > 256 || 132+tagCount*12 > len(profile) {
		return "unknown"
	}
	for i := 0; i < tagCount; i++ {
		at := 132 + i*12
		sig := string(profile[at : at+4])
		off := int(binary.BigEndian.Uint32(profile[at+4 : at+8]))
		size := int(binary.BigEndian.Uint32(profile[at+8 : at+12]))
		if sig != "desc" || off < 0 || size < 12 || off+size > len(profile) {
			continue
		}
		desc := iccDescription(profile[off : off+size])
		lower := strings.ToLower(desc)
		switch {
		case strings.Contains(lower, "display p3"), strings.Contains(lower, "dci-p3"), strings.Contains(lower, "p3-d65"):
			return "p3"
		case strings.Contains(lower, "srgb"):
			return "srgb"
		}
		return "unknown"
	}
	return "unknown"
}

func iccDescription(tag []byte) string {
	if len(tag) < 12 {
		return ""
	}
	typ := string(tag[:4])
	switch typ {
	case "desc":
		n := int(binary.BigEndian.Uint32(tag[8:12]))
		if n < 0 || 12+n > len(tag) {
			return ""
		}
		b := tag[12 : 12+n]
		if i := bytes.IndexByte(b, 0); i >= 0 {
			b = b[:i]
		}
		return string(b)
	case "mluc":
		if len(tag) < 28 {
			return ""
		}
		n := int(binary.BigEndian.Uint32(tag[8:12]))
		recSize := int(binary.BigEndian.Uint32(tag[12:16]))
		if n < 1 || recSize < 12 || 16+recSize > len(tag) {
			return ""
		}
		length := int(binary.BigEndian.Uint32(tag[20:24]))
		off := int(binary.BigEndian.Uint32(tag[24:28]))
		if length < 0 || off < 0 || off+length > len(tag) {
			return ""
		}
		u := make([]uint16, 0, length/2)
		for i := 0; i+1 < length; i += 2 {
			u = append(u, binary.BigEndian.Uint16(tag[off+i:off+i+2]))
		}
		return string(utf16.Decode(u))
	}
	return ""
}

// applyICCColorSpace converts decoded pixels from an embedded Display P3
// profile to sRGB. Other/unknown profiles are left as decoded.
func applyICCColorSpace(d *Data, data []byte) {
	if d == nil || profileColorSpace(data) != "p3" {
		return
	}
	for i := 0; i+3 < len(d.Pix); i += 4 {
		c := widecolor.RGB{
			R: widecolor.SRGBToLinear(float64(d.Pix[i]) / 255),
			G: widecolor.SRGBToLinear(float64(d.Pix[i+1]) / 255),
			B: widecolor.SRGBToLinear(float64(d.Pix[i+2]) / 255),
		}
		out := widecolor.P3ToSRGB(c)
		d.Pix[i] = widecolor.LinearToSRGB8(out.R)
		d.Pix[i+1] = widecolor.LinearToSRGB8(out.G)
		d.Pix[i+2] = widecolor.LinearToSRGB8(out.B)
	}
}
