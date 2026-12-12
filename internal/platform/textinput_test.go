package platform

import "testing"

// TestTextInputKinds: each keyboardType reaches the platforms as the keyboard
// that fits it, and an unknown value falls back to plain text.
func TestTextInputKinds(t *testing.T) {
	const (
		text     = 0x1C001 // TEXT | sentences | autocorrect | autocomplete
		email    = 0x21    // TEXT | e-mail address
		number   = 0x3002  // NUMBER | signed | decimal
		phone    = 0x3
		datetime = 0x4
	)
	cases := []struct {
		kind    string
		android int32
		web     string
		sdl     int64
	}{
		{"text", text, "", 0},
		{"multiline", 0x7C001, "", 0}, // text plus both multi-line flags
		{"number", number, "numeric", 6},
		{"phone", phone, "tel", 0},
		{"datetime", datetime, "", 0},
		{"emailAddress", email, "email", 2},
		{"url", 0x11, "url", 0},
		{"visiblePassword", 0x91, "", 5},
		{"name", 0x1A061, "", 1},
		{"streetAddress", 0x71, "", 0},
		// Not a design value: an obscured field asks for it.
		{"password", 0x81, "", 4},
	}
	for _, c := range cases {
		got := textInputFor(c.kind)
		if got.android != c.android || got.web != c.web || got.sdl != c.sdl {
			t.Errorf("%s = android %#x web %q sdl %d, want %#x %q %d",
				c.kind, got.android, got.web, got.sdl, c.android, c.web, c.sdl)
		}
	}
	if got := textInputFor("banana"); got.android != text {
		t.Errorf("an unknown kind = %#x, want plain text", got.android)
	}
	if !textInputFor("multiline").multiline {
		t.Error("multiline does not ask SDL for a newline key")
	}
}
