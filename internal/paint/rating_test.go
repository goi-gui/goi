package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// TestRatingPaintsStars: two filled stars, three outlines, and a disabled row
// loses its colour.
func TestRatingPaintsStars(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Rating { id: r value: 2 stars: 5 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 200)
	l := &List{}
	l.Build(tr, 300, 200)
	stars, outlines := 0, 0
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Kind != Text || !op.Icon {
			continue
		}
		switch op.Text {
		case "star":
			stars++
			if !op.FilledIcon {
				t.Error("an active star is drawn outlined, want filled")
			}
			if op.Color != l.Theme.Colors.Primary {
				t.Errorf("filled star colour = %#x, want primary", op.Color)
			}
		case "star_border":
			outlines++
			if op.FilledIcon {
				t.Error("an inactive star is drawn filled, want outline")
			}
		}
	}
	if stars != 2 || outlines != 3 {
		t.Fatalf("stars = %d filled, %d outline, want 2 and 3", stars, outlines)
	}

	tr, diag = tree.BuildSource([]byte(`Window {
	Column {
		Rating { id: r value: 2 stars: 5 disabled: true }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 300, 200)
	l = &List{}
	l.Build(tr, 300, 200)
	want := withAlpha(l.Theme.Colors.Primary, m3.DisabledOpacity)
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Kind == Text && op.Icon && op.Text == "star" && op.Color != want {
			t.Errorf("disabled star colour = %#x, want %#x", op.Color, want)
		}
	}
}
