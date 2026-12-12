package ui

import "testing"

// TestAndroidMime: a filter's pattern becomes the MIME type the phone filters
// by, and an unknown pattern shows every file.
func TestAndroidMime(t *testing.T) {
	cases := []struct {
		filters []FileFilter
		want    string
	}{
		{nil, "*/*"},
		{[]FileFilter{{Patterns: []string{"*.PNG"}}}, "image/png"},
		{[]FileFilter{{Patterns: []string{"*.jpg", "*.png"}}}, "image/jpeg"},
		{[]FileFilter{{Patterns: []string{"*.pdf"}}}, "application/pdf"},
		{[]FileFilter{{Patterns: []string{"*.weird"}}}, "*/*"},
		// A wildcard filter falls through to the first type it does know.
		{[]FileFilter{{Name: "All", Patterns: []string{"*"}}, {Patterns: []string{"*.png"}}}, "image/png"},
	}
	for _, c := range cases {
		if got := androidMime(c.filters); got != c.want {
			t.Errorf("androidMime(%v) = %q, want %q", c.filters, got, c.want)
		}
	}
}
