package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/tree"
)

// TestPaginationPaintsTheCurrentPage: the current page is filled, the last page
// is shown with a gap, and the previous arrow is disabled on the first page.
func TestPaginationPaintsTheCurrentPage(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
	Column {
		Pagination { id: p pages: 20 page: 0 width: 400 }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 420, 300)
	l := &List{}
	l.Build(tr, 420, 300)
	col := l.Theme.Colors

	first := labelOp(l, "1")
	if first == nil {
		t.Fatal("the first page number is missing")
	}
	if first.Color != col.OnPrimary {
		t.Errorf("current page colour = %#x, want on-primary %#x", first.Color, col.OnPrimary)
	}
	if op := labelOp(l, "20"); op == nil {
		t.Fatal("the last page number is missing")
	} else if op.Color != col.OnSurfaceVariant {
		t.Errorf("other page colour = %#x, want on-surface-variant %#x", op.Color, col.OnSurfaceVariant)
	}
	var gap, prev bool
	wantPrev := withAlpha(col.OnSurface, m3.DisabledOpacity)
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Kind != Text || !op.Icon {
			continue
		}
		if op.Text == "more_horiz" {
			gap = true
		}
		if op.Text == "chevron_left" && op.Color == wantPrev {
			prev = true
		}
	}
	if !gap {
		t.Error("no gap between the first pages and the last")
	}
	if !prev {
		t.Error("the previous arrow is not disabled on the first page")
	}
}
