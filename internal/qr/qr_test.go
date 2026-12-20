package qr

import (
	"strings"
	"testing"
)

func TestEncodeSizesAndFinders(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		lvl  Level
		size int
	}{
		{"v1", "HELLO WORLD", Medium, 21},
		{"v2", "https://goi.kaanksc.com", High, 29},
		{"v7", strings.Repeat("abcd", 35), Low, 45},
		{"v10", strings.Repeat("0123456789", 20), Medium, 57},
		{"utf8", "merhaba dünya ışık", Medium, 25},
	} {
		m, err := Encode([]byte(tc.data), tc.lvl)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(m) != tc.size {
			t.Fatalf("%s: size = %d, want %d", tc.name, len(m), tc.size)
		}
		for _, corner := range [][2]int{{0, 0}, {0, tc.size - 7}, {tc.size - 7, 0}} {
			// The 7x7 finder has a dark outer ring and a 3x3 dark centre.
			if !m[corner[0]][corner[1]] || !m[corner[0]+3][corner[1]+3] {
				t.Fatalf("%s: finder at %v is missing its dark pattern", tc.name, corner)
			}
			if m[corner[0]+1][corner[1]+1] || m[corner[0]+1][corner[1]+5] {
				t.Fatalf("%s: finder at %v is missing its light ring", tc.name, corner)
			}
		}
		if !m[tc.size-8][8] {
			t.Fatalf("%s: dark module at (8, size-8) is light", tc.name)
		}
	}
}

func TestEncodeTooLong(t *testing.T) {
	if _, err := Encode([]byte(strings.Repeat("a", 272)), Low); err != ErrTooLong {
		t.Fatalf("272 bytes at low = %v, want ErrTooLong", err)
	}
	if _, err := Encode([]byte(strings.Repeat("a", 271)), Low); err != nil {
		t.Fatalf("271 bytes at low should fit version 10: %v", err)
	}
	if _, err := Encode([]byte(strings.Repeat("a", 214)), Medium); err != ErrTooLong {
		t.Fatalf("214 bytes at medium = %v, want ErrTooLong", err)
	}
}

func TestParseLevelNormalizes(t *testing.T) {
	cases := map[string]Level{
		"low": Low, "L": Low, " LOW ": Low, "l": Low,
		"medium": Medium, "M": Medium, "unknown": Medium,
		"quartile": Quartile, "Q": Quartile,
		"high": High, "h": High, " HIGH ": High,
	}
	for in, want := range cases {
		if got := ParseLevel(in); got != want {
			t.Errorf("ParseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestEncodeInvalidLevel(t *testing.T) {
	if _, err := Encode([]byte("x"), Level(99)); err != ErrInvalidLevel {
		t.Fatalf("invalid level error = %v, want ErrInvalidLevel", err)
	}
}

func TestUTF8ECIOnlyForValidUTF8(t *testing.T) {
	if needsUTF8ECI([]byte("ascii")) {
		t.Fatal("ASCII asked for ECI")
	}
	if !needsUTF8ECI([]byte("merhaba dünya")) {
		t.Fatal("valid UTF-8 did not ask for ECI")
	}
	if needsUTF8ECI([]byte{0xFF, 0xFE}) {
		t.Fatal("invalid UTF-8 was mislabeled as UTF-8")
	}
}
