package schema

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
)

// TestKeyboardTypeValidates: the three text inputs take the Flutter-style
// keyboard names, and anything else is reported.
func TestKeyboardTypeValidates(t *testing.T) {
	values := []string{
		"text", "multiline", "number", "phone", "datetime",
		"emailAddress", "url", "visiblePassword", "name", "streetAddress",
	}
	for _, el := range []string{"TextField", "SearchBar", "TextArea"} {
		for _, v := range values {
			src := "Window { " + el + " { keyboardType: " + v + " } }"
			f, diag := syntax.ParseNamed([]byte(src), "Main.goi")
			if !diag.Empty() {
				t.Fatalf("%s/%s parse: %v", el, v, diag)
			}
			if _, diag := ValidateEntry(f); !diag.Empty() {
				t.Fatalf("%s rejects keyboardType: %s: %v", el, v, diag)
			}
		}
	}
	src := `Window { TextField { keyboardType: banana } }`
	f, _ := syntax.ParseNamed([]byte(src), "Main.goi")
	_, diag := ValidateEntry(f)
	found := false
	for _, item := range diag {
		if strings.Contains(item.Message, "keyboardType") {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %v, want keyboardType reported", diag)
	}
}
