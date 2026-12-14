package uitest_test

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/ui/uitest"
)

const smallDesign = `Window {
	background: theme.surface
	Column {
		padding: 16
		spacing: 12
		Text {
			id:   title
			text: "Hello"
			role: titleMedium
		}
		Button {
			id:      save
			label:   "Save"
			variant: filled
			width:   120
			height:  40
		}
	}
}`

func TestBuildSnapshot(t *testing.T) {
	snap, err := uitest.Build([]byte(smallDesign), 320, 200)
	if err != nil {
		t.Fatal(err)
	}
	s := snap.String()
	for _, want := range []string{
		"size 320x200 theme=light",
		"Window",
		"Column",
		"Text #title",
		"Button #save",
		`text "Save"`,
		"fill ",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("snapshot missing %q:\n%s", want, s)
		}
	}
	if snap.Layout() == "" || snap.DisplayList() == "" {
		t.Fatal("Layout or DisplayList was empty")
	}
	again, err := uitest.Build([]byte(smallDesign), 320, 200)
	if err != nil {
		t.Fatal(err)
	}
	if again.String() != s {
		t.Fatal("snapshot is not deterministic")
	}
}

func TestBuildDarkTheme(t *testing.T) {
	snap, err := uitest.Build([]byte(`Window {
	theme: dark
	Rectangle { width: 20 height: 20 background: theme.surface }
}`), 100, 100)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snap.String(), "theme=dark") {
		t.Fatalf("dark snapshot header missing:\n%s", snap.String())
	}
}

func TestBuildRejectsBadInput(t *testing.T) {
	if _, err := uitest.Build([]byte(`Window { Button { label: "x" } }`), 0, 100); err == nil {
		t.Fatal("zero width accepted")
	}
	if _, err := uitest.Build([]byte(`Window { Unknown { } }`), 100, 100); err == nil {
		t.Fatal("unknown element accepted")
	}
}

func TestGoldenSmallDesign(t *testing.T) {
	snap, err := uitest.Build([]byte(smallDesign), 320, 200)
	if err != nil {
		t.Fatal(err)
	}
	uitest.Golden(t, "small_design", snap.String())
}
