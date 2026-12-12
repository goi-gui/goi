package schema

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
)

func validateSource(t *testing.T, src string) syntax.Diagnostics {
	t.Helper()
	f, diag := syntax.ParseNamed([]byte(src), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("parse: %v", diag)
	}
	_, diag = ValidateEntry(f)
	return diag
}

// TestAppInsetNamesValidate: a design pads with the system bar heights, and a
// misspelling is reported with the names it could have meant.
func TestAppInsetNamesValidate(t *testing.T) {
	good := `Window {
		Column {
			paddingTop:    app.statusBarHeight
			paddingBottom: app.navigationBarHeight
			paddingLeft:   app.safeAreaLeft
			paddingRight:  app.safeAreaRight
			marginBottom:  app.keyboardHeight
			Text { text: "x" fontSize: 16 * app.textScale }
		}
	}`
	if diag := validateSource(t, good); !diag.Empty() {
		t.Fatalf("the inset names were reported: %v", diag)
	}

	bad := `Window { Column { paddingTop: app.statusBarHeigth } }`
	diag := validateSource(t, bad)
	found := false
	for _, item := range diag {
		if strings.Contains(item.Message, "no property") && item.Hint == "statusBarHeight" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %v, want the unknown name reported with a hint", diag)
	}
}

// TestWindowBarIconsValidates: the property takes the three modes and nothing
// else.
func TestWindowBarIconsValidates(t *testing.T) {
	for _, mode := range []string{"auto", "light", "dark"} {
		src := "Window { barIcons: " + mode + " Text { text: \"x\" } }"
		if diag := validateSource(t, src); !diag.Empty() {
			t.Fatalf("%s: %v", mode, diag)
		}
	}
	if diag := validateSource(t, `Window { barIcons: banana Text { text: "x" } }`); diag.Empty() {
		t.Fatal("an unknown barIcons value was accepted")
	}
}
