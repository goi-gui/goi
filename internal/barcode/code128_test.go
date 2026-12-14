package barcode

import (
	"testing"
)

func TestModulesCode128(t *testing.T) {
	m, err := Modules("GOI-128")
	if err != nil {
		t.Fatal(err)
	}
	if len(m) < 20 || m[0] || m[len(m)-1] {
		t.Fatalf("quiet zones missing: len=%d first=%v last=%v", len(m), m[0], m[len(m)-1])
	}
	// Code B start symbol is 211214: 2 dark, 1 light, 1 dark, 2 light, 1 dark, 4 light.
	if !m[10] || !m[11] || m[12] || !m[13] || m[14] || m[15] || !m[16] || m[17] || m[18] || m[19] || m[20] {
		t.Fatalf("start B pattern is wrong: %v", m[10:21])
	}
}

func TestModulesCodeCAndErrors(t *testing.T) {
	c, err := Modules("123456")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Modules("123456")
	if err != nil || len(c) != len(b) {
		t.Fatal("deterministic length expected")
	}
	// Start C is 211232: 2 dark, 1 light, 1 dark, 2 light, 3 dark, 2 light.
	if !c[10] || !c[11] || c[12] || !c[13] || c[14] || c[15] || !c[16] || !c[17] || !c[18] || c[19] || c[20] {
		t.Fatalf("start C pattern is wrong: %v", c[10:21])
	}
	if _, err := Modules(""); err == nil {
		t.Fatal("empty data accepted")
	}
	if _, err := Modules("café"); err == nil {
		t.Fatal("non-ASCII data accepted")
	}
}
