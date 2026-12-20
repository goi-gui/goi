package csscolor

import "testing"

// TestGradientDPStops: a stop position above 1 is a dp length, while the old
// 0..1 fraction spelling and percentages still work.
func TestGradientDPStops(t *testing.T) {
	g, ok := ParseGradient("linear-gradient(90deg, red 0, blue 100, green 260)")
	if !ok {
		t.Fatal("not parsed")
	}
	if g.Stops[0].At != 0 || g.Stops[1].Len != 100 || g.Stops[2].Len != 260 {
		t.Fatalf("stops before resolve = %+v", g.Stops)
	}
	g.Resolve(260, 100)
	if g.Stops[1].At != 100.0/260 || g.Stops[2].At != 1 {
		t.Fatalf("resolved stops = %+v", g.Stops)
	}

	g, ok = ParseGradient("linear-gradient(90deg, red 0.5, blue 100dp)")
	if !ok || g.Stops[0].At != 0.5 || g.Stops[1].Len != 100 {
		t.Fatalf("fraction and dp stops = %+v", g.Stops)
	}
	if _, ok := ParseGradient("linear-gradient(90deg, red 0, blue 100, green)"); !ok {
		t.Fatal("a missing position should parse")
	}
}

// TestGradientRadialLengths uses the same radius the shader does: half the
// box diagonal.
func TestGradientRadialLengths(t *testing.T) {
	g, ok := ParseGradient("radial-gradient(circle, red 0%, blue 250)")
	if !ok {
		t.Fatal("not parsed")
	}
	g.Resolve(300, 400) // half the diagonal is 250
	if g.Stops[1].At != 1 {
		t.Fatalf("radial stop = %v, want 1", g.Stops[1].At)
	}
}

// TestValueGradientPercents reads the blur gradient from the documentation.
func TestValueGradientPercents(t *testing.T) {
	g, ok := ParseValueGradient("linear-gradient(90deg, 0 0%, 6 60%, 0 100%)")
	if !ok {
		t.Fatal("not parsed")
	}
	if len(g.Stops) != 3 || g.Stops[1].Value != 6 || g.Stops[1].At != 0.6 {
		t.Fatalf("stops = %+v", g.Stops)
	}
	if max := g.Max(); max != 6 {
		t.Fatalf("max = %v, want 6", max)
	}
	if g.Stops[0].At != 0 || g.Stops[2].At != 1 {
		t.Fatalf("positions = %+v", g.Stops)
	}
}

// TestValueGradientDPStops reads the dp form and resolves it against the box.
func TestValueGradientDPStops(t *testing.T) {
	g, ok := ParseValueGradient("linear-gradient(90deg, 0 0, 6 100, 0 260)")
	if !ok {
		t.Fatal("not parsed")
	}
	resolved := g.Resolve(260, 100)
	if resolved[1].At != 100.0/260 || resolved[2].At != 1 {
		t.Fatalf("resolved = %+v", resolved)
	}
	if _, ok := ParseValueGradient("radial-gradient(circle, 0 0%, 6 60%, 0 100%)"); !ok {
		t.Fatal("radial form did not parse")
	}
	if _, ok := ParseValueGradient("linear-gradient(90deg, 0, 6)"); !ok {
		t.Fatal("missing positions should parse")
	}
	if _, ok := ParseValueGradient("linear-gradient(90deg, -1 0%, 6 100%)"); ok {
		t.Fatal("a negative radius parsed")
	}
}

// TestGradientResolveIsReusable re-resolves a gradient with a missing stop for
// a new box: the missing stop must be interpolated again, not frozen at the
// first resolution.
func TestGradientResolveIsReusable(t *testing.T) {
	g, ok := ParseGradient("linear-gradient(90deg, red 50dp, blue, green 200dp)")
	if !ok {
		t.Fatal("not parsed")
	}
	g.Resolve(400, 50)
	first := g.Stops[1].At
	g.Resolve(200, 50)
	// The explicit stops move with the box, and the missing stop between them
	// must be interpolated again instead of staying at its old fraction.
	if first != 0.3125 || g.Stops[1].At != 0.625 {
		t.Fatalf("resolved missing stop first=%v second=%v, want 0.3125 then 0.625", first, g.Stops[1].At)
	}
}

// TestGradientZeroDPPosition keeps an explicit 0dp from reading as missing.
func TestGradientZeroDPPosition(t *testing.T) {
	g, ok := ParseGradient("linear-gradient(90deg, red 50dp, blue 0dp, green 100dp)")
	if !ok {
		t.Fatal("not parsed")
	}
	g.Resolve(100, 50)
	if g.Stops[1].At != 0 {
		t.Fatalf("0dp stop resolved to %v, want 0", g.Stops[1].At)
	}
	if !g.Stops[1].hasLen {
		t.Fatal("0dp was not recorded as a length")
	}
}

// TestValueGradientZeroDPPosition covers the same sentinel on scalar stops.
func TestValueGradientZeroDPPosition(t *testing.T) {
	g, ok := ParseValueGradient("linear-gradient(90deg, 0 50dp, 6 0dp, 0 100dp)")
	if !ok {
		t.Fatal("not parsed")
	}
	out := g.Resolve(100, 50)
	if out[1].At != 0 {
		t.Fatalf("0dp stop resolved to %v, want 0", out[1].At)
	}
	if _, ok := ParseValueGradient("linear-gradient(90deg, 0 0%, 6 nope)"); ok {
		t.Fatal("a stop with an invalid position parsed")
	}
}

func TestParseRejectsNonFiniteNumbers(t *testing.T) {
	for _, in := range []string{
		"rgb(NaN 0 0)",
		"rgb(Inf 0 0)",
		"hsl(0 100% NaN)",
		"red / NaN",
		"linear-gradient(NaNdeg, red, blue)",
	} {
		if _, ok := Parse(in); ok {
			t.Errorf("Parse(%q) accepted a non-finite value", in)
		}
		if _, ok := ParseWithOpacity(in); ok {
			t.Errorf("ParseWithOpacity(%q) accepted a non-finite value", in)
		}
	}
}
