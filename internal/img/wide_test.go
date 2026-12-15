package img

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/goi-gui/goi/internal/widecolor"
)

func makeICC(desc string) []byte {
	var p bytes.Buffer
	header := make([]byte, 128)
	binary.BigEndian.PutUint32(header[0:4], 132+12+8+uint32(len(desc))+1)
	copy(header[36:40], "acsp")
	p.Write(header)
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], 1)
	p.Write(count[:])
	off := 132 + 12
	tagLen := 12 + len(desc) + 1
	entry := make([]byte, 12)
	copy(entry[0:4], "desc")
	binary.BigEndian.PutUint32(entry[4:8], uint32(off))
	binary.BigEndian.PutUint32(entry[8:12], uint32(tagLen))
	p.Write(entry)
	p.WriteString("desc")
	p.Write([]byte{0, 0, 0, 0})
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(desc)+1))
	p.Write(n[:])
	p.WriteString(desc)
	p.WriteByte(0)
	return p.Bytes()
}

func pngWithICC(t *testing.T, img image.Image, profile []byte) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	b := raw.Bytes()
	// iCCP data: "prof\0" + compression method 0 + zlib(profile).
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(profile)
	zw.Close()
	data := append([]byte("prof\x00\x00"), z.Bytes()...)
	var chunk bytes.Buffer
	binary.Write(&chunk, binary.BigEndian, uint32(len(data)))
	chunk.WriteString("iCCP")
	chunk.Write(data)
	binary.Write(&chunk, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("iCCP"), data...)))
	// Insert after the 8-byte signature and 25-byte IHDR.
	ins := 8 + 25
	out := append([]byte{}, b[:ins]...)
	out = append(out, chunk.Bytes()...)
	out = append(out, b[ins:]...)
	return out
}

func TestICCProfileDetectionAndP3Conversion(t *testing.T) {
	for desc, want := range map[string]string{
		"Display P3":       "p3",
		"DCI-P3 D65":       "p3",
		"sRGB IEC61966":    "srgb",
		"Adobe RGB (1998)": "unknown",
	} {
		if got := iccColorSpace(makeICC(desc)); got != want {
			t.Errorf("iccColorSpace(%q) = %q, want %q", desc, got, want)
		}
	}
	if got := iccColorSpace([]byte("bad")); got != "unknown" {
		t.Errorf("bad ICC = %q", got)
	}
	// A P3-tagged mid gray differs from plain sRGB after conversion.
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 64, G: 160, B: 96, A: 255})
	p3, err := Decode(pngWithICC(t, src, makeICC("Display P3")))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Decode(pngWithICC(t, src, makeICC("sRGB IEC61966")))
	if err != nil {
		t.Fatal(err)
	}
	if p3.Pix[0] == plain.Pix[0] || p3.Pix[1] == plain.Pix[1] {
		t.Errorf("P3 conversion was not applied: p3=%v plain=%v", p3.Pix[:3], plain.Pix[:3])
	}
	lin := widecolor.RGB{
		R: widecolor.SRGBToLinear(64.0 / 255),
		G: widecolor.SRGBToLinear(160.0 / 255),
		B: widecolor.SRGBToLinear(96.0 / 255),
	}
	want := widecolor.P3ToSRGB(lin)
	wr, wg, wb := widecolor.LinearToSRGB8(want.R), widecolor.LinearToSRGB8(want.G), widecolor.LinearToSRGB8(want.B)
	if p3.Pix[0] != wr || p3.Pix[1] != wg || p3.Pix[2] != wb {
		t.Errorf("P3 pixel = %v, want %d,%d,%d", p3.Pix[:3], wr, wg, wb)
	}
	// JPEG APP2 ICC chunks are concatenated.
	prof := makeICC("Display P3")
	jpg := []byte{0xFF, 0xD8}
	for i, part := range [][]byte{prof[:20], prof[20:]} {
		seg := append([]byte("ICC_PROFILE\x00"), byte(i+1), 2)
		seg = append(seg, part...)
		jpg = append(jpg, 0xFF, 0xE2)
		jpg = append(jpg, byte((len(seg)+2)>>8), byte(len(seg)+2))
		jpg = append(jpg, seg...)
	}
	jpg = append(jpg, 0xFF, 0xD9)
	got := iccFromJPEG(jpg)
	if !bytes.Equal(got, prof) {
		t.Errorf("JPEG ICC = %d bytes, want %d", len(got), len(prof))
	}
}

func TestHDRToneMapOptions(t *testing.T) {
	body := flatPixels(
		hdrPixelBytes{128, 0, 0, 129},
		hdrPixelBytes{0, 0, 0, 0},
	)
	raw1 := hdrBytes("FORMAT=32-bit_rle_rgbe\nEXPOSURE=1.0", "-Y 2 +X 1", body)
	raw2 := hdrBytes("FORMAT=32-bit_rle_rgbe\nEXPOSURE=2.0", "-Y 2 +X 1", body)
	h1, err := DecodeHDR(raw1)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := DecodeHDR(raw2)
	if err != nil {
		t.Fatal(err)
	}
	if h1.W != 1 || h1.H != 2 || len(h1.Pix) != 6 {
		t.Fatalf("HDRImage = %dx%d pix=%d", h1.W, h1.H, len(h1.Pix))
	}
	if h2.Pix[0] >= h1.Pix[0] || h2.Pix[0] < h1.Pix[0]*0.49 {
		t.Errorf("EXPOSURE header not applied: %v vs %v", h1.Pix[0], h2.Pix[0])
	}
	// Tone map modes and exposure produce distinct valid images.
	aces, err := h1.ToneMap(HDRDecodeOptions{Exposure: 1, ToneMap: "aces"})
	if err != nil {
		t.Fatal(err)
	}
	rein, err := h1.ToneMap(HDRDecodeOptions{Exposure: 1, ToneMap: "reinhard"})
	if err != nil {
		t.Fatal(err)
	}
	lin, err := h1.ToneMap(HDRDecodeOptions{Exposure: 2, ToneMap: "linear"})
	if err != nil {
		t.Fatal(err)
	}
	if aces.Pix[0] == rein.Pix[0] || lin.Pix[0] != 255 {
		t.Errorf("tone map modes: aces=%d rein=%d linear=%d", aces.Pix[0], rein.Pix[0], lin.Pix[0])
	}
	if _, err := h1.ToneMap(HDRDecodeOptions{ToneMap: "bogus"}); err == nil {
		t.Error("unknown tone map was accepted")
	}
	img16, err := h1.ToneMap16(HDRDecodeOptions{})
	if err != nil || img16.Bounds().Dx() != 1 {
		t.Fatalf("ToneMap16 = %v err=%v", img16, err)
	}
}
