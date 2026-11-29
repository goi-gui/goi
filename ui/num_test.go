package ui

import "testing"

// TestNumType: the pointer helper must infer a float, not the int an untyped
// constant would default to, or every inherited setter rejects ui.Num(-10).
func TestNumType(t *testing.T) {
	var p *float64 = Num(-10)
	if p == nil || *p != -10 {
		t.Fatalf("Num(-10) = %v", p)
	}
	if Num(0) == nil {
		t.Fatal("Num(0) is nil")
	}
}
