package ui

import "testing"

// TestNormalisePermission: a design writes "camera"; Android wants the manifest
// name, and a dotted name is already one.
func TestNormalisePermission(t *testing.T) {
	cases := map[string]string{
		"camera":                           "android.permission.CAMERA",
		" microphone ":                     "android.permission.MICROPHONE",
		"android.permission.READ_CONTACTS": "android.permission.READ_CONTACTS",
		"com.example.CUSTOM":               "com.example.CUSTOM",
		"":                                 "",
	}
	for in, want := range cases {
		if got := normalisePermission(in); got != want {
			t.Errorf("normalisePermission(%q) = %q, want %q", in, got, want)
		}
	}
}
