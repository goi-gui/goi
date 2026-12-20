package widecolor

import (
	"math"
	"testing"
)

func TestColorSpacesAndTransfer(t *testing.T) {
	// sRGB white stays D65 white in every space.
	for _, c := range []RGB{{1, 1, 1}, {0.5, 0.5, 0.5}} {
		p := SRGBToP3(c)
		if !closeRGB(p, c) {
			t.Errorf("gray sRGB->P3 = %+v, want %+v", p, c)
		}
		back := P3ToSRGB(p)
		if math.Abs(back.R-c.R) > 1e-5 || math.Abs(back.G-c.G) > 1e-5 || math.Abs(back.B-c.B) > 1e-5 {
			t.Errorf("sRGB->P3->sRGB = %+v, want %+v", back, c)
		}
		r := Rec2020ToSRGB(SRGBToRec2020(c))
		if math.Abs(r.R-c.R) > 1e-5 || math.Abs(r.G-c.G) > 1e-5 || math.Abs(r.B-c.B) > 1e-5 {
			t.Errorf("sRGB->2020->sRGB = %+v, want %+v", r, c)
		}
	}
	// Pure sRGB red is inside P3 but pushed toward the red primary.
	p := SRGBToP3(RGB{1, 0, 0})
	if p.R <= 0.7 || math.Abs(p.G) > 0.25 {
		t.Errorf("sRGB red in P3 = %+v", p)
	}
	// Transfer functions round-trip.
	for _, v := range []float64{0, 0.02, 0.2, 0.5, 0.9, 1} {
		if back := SRGBToLinear(LinearToSRGB(v)); math.Abs(back-v) > 1e-9 {
			t.Errorf("sRGB roundtrip %v -> %v", v, back)
		}
		if back := PQDecode(PQEncode(v)); math.Abs(back-v) > 2e-3 {
			t.Errorf("PQ roundtrip %v -> %v", v, back)
		}
		if back := HLGDecode(HLGEncode(v)); math.Abs(back-v) > 1e-9 {
			t.Errorf("HLG roundtrip %v -> %v", v, back)
		}
	}
	if got := PQEncode(0.0); got != 0 || PQEncode(1) < 0.5 {
		t.Errorf("PQ points = %v, %v", PQEncode(0), PQEncode(1))
	}
	if got := LinearToSRGB8(1); got != 255 {
		t.Errorf("LinearToSRGB8(1) = %d", got)
	}
	if a := ToneMapValue(1, 0.6, "aces"); a < 0.5 || a > 0.9 {
		t.Errorf("ACES(1) = %v", a)
	}
	if r := ToneMapValue(1, 0.6, "reinhard"); !(r > 0.3 && r < 0.5) {
		t.Errorf("Reinhard(1) = %v", r)
	}
	if l := ToneMapValue(2, 0.5, "linear"); l != 1 {
		t.Errorf("linear clamp = %v", l)
	}
}

func closeRGB(a, b RGB) bool {
	return math.Abs(a.R-b.R) < 1e-9 && math.Abs(a.G-b.G) < 1e-9 && math.Abs(a.B-b.B) < 1e-9
}

func TestNonFiniteTransfer(t *testing.T) {
	if got := LinearToSRGB(math.NaN()); got != 0 {
		t.Fatalf("LinearToSRGB(NaN) = %v, want 0", got)
	}
	if got := LinearToSRGB(math.Inf(1)); got != 1 {
		t.Fatalf("LinearToSRGB(+Inf) = %v, want 1", got)
	}
}

func TestHDRHeadroomSurvivesMatrix(t *testing.T) {
	p := P3ToSRGB(RGB{2, 2, 2})
	if p.R <= 1 || p.G <= 1 || p.B <= 1 {
		t.Fatalf("P3ToSRGB clipped HDR white: %+v", p)
	}
	r := Rec2020ToSRGB(RGB{2, 2, 2})
	if r.R <= 1 || r.G <= 1 || r.B <= 1 {
		t.Fatalf("Rec2020ToSRGB clipped HDR white: %+v", r)
	}
}
