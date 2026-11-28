package layout_test

import (
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// wrapMeasurer grows the height with the number of wrapped lines, which is what
// a real font measurer does and what FakeMeasurer deliberately does not.
type wrapMeasurer struct{}

func (wrapMeasurer) Measure(text string, fontSize, maxWidth float64) (float64, float64) {
	w := float64(len([]rune(text))) * fontSize * 0.55
	lines := 1.0
	if maxWidth > 0 && w > maxWidth {
		lines = math.Ceil(w / maxWidth)
		w = maxWidth
	}
	return w, fontSize * 1.2 * lines
}

func (wrapMeasurer) MeasureWeight(text string, fontSize float64, weight int) (float64, float64) {
	return wrapMeasurer{}.Measure(text, fontSize, 0)
}

// TestNaturalHeightFollowsFlexWidth is the device screen's shape: a row of
// flex columns wraps more once each gets half the row. The auto-height column
// around it must reserve that laid-out height, or it becomes a scroll box and
// scrolls instead of hugging its content.
func TestNaturalHeightFollowsFlexWidth(t *testing.T) {
	const src = `Window { Column {
		height: 200
		Column {
			id: inner
			Column {
				Row {
					id: row
					Column { id: left flex: 1 Text { wrap: true text: "a moderately long line of text" } }
					Column { flex: 1 Text { wrap: true text: "another moderately long line" } }
				}
				Rectangle { height: 50 }
			}
		}
	} }`
	tr, diag := tree.BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(wrapMeasurer{}).Layout(tr.Root, 400, 200)
	inner, ok := tr.ByID("inner")
	if !ok {
		t.Fatal("no inner")
	}
	row, ok := tr.ByID("row")
	if !ok {
		t.Fatal("no row")
	}
	left, ok := tr.ByID("left")
	if !ok {
		t.Fatal("no left column")
	}
	if h := left.Base().Bounds().H; h < 30 {
		t.Fatalf("flex column height = %v, want the wrapped two lines", h)
	}
	if got := row.Base().ScrollMaxFor(tree.AxisY); got != 0 {
		t.Fatalf("the row scrolls by %v; it must reserve its wrapped height", got)
	}
	if got := inner.Base().ScrollMaxFor(tree.AxisY); got != 0 {
		t.Fatalf("auto-height column scrolls by %v; it must hug its content", got)
	}
	if h := inner.Base().Bounds().H; h < 50+16 {
		t.Fatalf("inner height = %v, want the wrapped row plus the block", h)
	}
}

// TestNaturalWidthClampsToMaxWidth keeps a wrapped box measured at the width it
// is actually laid out at: `maxWidth` narrows it, so the rows wrap sooner and
// the saved height has to include the extra lines.
func TestNaturalWidthClampsToMaxWidth(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Column {
			height: 600
			Column {
				id:       inner
				maxWidth: 200
				Wrap {
					for range 5 {
						Rectangle { width: 80 height: 20 }
					}
				}
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	layout.New(nil).Layout(tr.Root, 600, 600)
	inner, ok := tr.ByID("inner")
	if !ok {
		t.Fatal("no inner")
	}
	if h := inner.Base().Bounds().H; h < 60 {
		t.Fatalf("inner height = %v, want three rows of 20", h)
	}
}
