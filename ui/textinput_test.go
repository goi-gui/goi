package ui

import "testing"

// TestKeyboardTypeFor: a hidden value and a text area take the keyboard their
// content implies when the design named none, and an explicit choice wins.
func TestKeyboardTypeFor(t *testing.T) {
	cases := []struct {
		kind                string
		obscured, multiline bool
		want                string
	}{
		{"", false, false, "text"},
		{"text", false, false, "text"},
		{"text", false, true, "multiline"},
		{"text", true, false, "password"},
		{"", true, true, "password"},
		{"emailAddress", false, false, "emailAddress"},
		{"emailAddress", true, false, "emailAddress"},
		{"number", false, true, "number"},
	}
	for _, c := range cases {
		if got := keyboardTypeFor(c.kind, c.obscured, c.multiline); got != c.want {
			t.Errorf("keyboardTypeFor(%q, %v, %v) = %q, want %q", c.kind, c.obscured, c.multiline, got, c.want)
		}
	}
}
