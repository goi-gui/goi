package gosetup

import (
	"strings"
	"testing"
)

// TestCheckSetupEffectRules: the editor refuses an effect without a dependency,
// a dependency that is not an address, and a call outside onMount.
func TestCheckSetupEffectRules(t *testing.T) {
	code := `var name string
var other string

func onMount() {
	effect(func() {})
	effect(func() {}, name)
	effect(func() {}, &name)
}

func helper() {
	effect(func() {}, &other)
}`
	got := CheckSetup(code, nil)
	want := []string{
		"at least one dependency",
		"write &name",
		"from onMount",
	}
	for _, w := range want {
		found := false
		for _, item := range got {
			if strings.Contains(item.Msg, w) {
				found = true
			}
		}
		if !found {
			t.Errorf("no diagnostic mentions %q: %+v", w, got)
		}
	}
	// Valid calls report nothing.
	clean := CheckSetup(`var name string
func onMount() {
	effect(func() {}, &name)
}
`, nil)
	if len(clean) != 0 {
		t.Fatalf("a valid effect call was reported: %+v", clean)
	}
}

// TestCheckSetupEffectIsReserved: a setup function called effect would shadow
// the generated helper.
func TestCheckSetupEffectIsReserved(t *testing.T) {
	got := CheckSetup("func effect(fn func(), deps ...any) {}\n", nil)
	if len(got) == 0 || !strings.Contains(got[0].Msg, "collides") {
		t.Fatalf("diagnostics = %+v, want a collision", got)
	}
}
