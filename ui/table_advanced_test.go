package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func advancedTableFixture(t *testing.T) (*interactor, *tree.Table, []*tree.TableRow) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Table {
		id:      t
		width:   220
		TableColumn { columnKey: "name" label: "Name" width: 100 }
		TableColumn { columnKey: "role" label: "Role" width: 200 }
		TableRow {
			TableCell { id: c00 value: "Ada"   Text { text: "Ada" } }
			TableCell { id: c01 value: "Math"  Text { text: "Math" } }
		}
		TableRow {
			TableCell { value: "Kaan"  Text { text: "Kaan" } }
			TableCell { value: "Engineer" Text { text: "Engineer" } }
		}
		TableRow {
			TableCell { value: "Grace" Text { text: "Grace" } }
			TableCell { value: "Engineer" Text { text: "Engineer" } }
		}
	}
}`, 500, 400)
	tb := MustByID[*Table](win, "t")
	return in, tb, tb.TableRows()
}

// TestTableFrozenColumnHit: after horizontal scrolling, point hits in the
// leading strip land on the frozen first column, not the cell scrolled under it.
func TestTableFrozenColumnHit(t *testing.T) {
	in, tb, _ := advancedTableFixture(t)
	tb.FrozenColumns.Set(1)
	tb.Base().SetScrollOffsetForBy(tree.AxisX, 80, false)
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	tr := absoluteRect(tb)
	hit := in.hit(tr.X+50, tr.Y+tb.HeaderBand()+30)
	if hit == nil || hit.Kind() != "TableCell" || hit.Base().ID() != "c00" {
		t.Fatalf("frozen hit = %v, want the first frozen cell c00", hit)
	}
	// The header strip maps to the frozen column too.
	hit = in.hit(tr.X+50, tr.Y+tb.HeaderBand()/2)
	if hit == nil || hit.Kind() != "TableColumn" {
		t.Fatalf("frozen header hit = %v, want a TableColumn", hit)
	}
	if cols := tb.TableColumns(); hit != cols[0] {
		t.Fatalf("frozen header hit = %v, want the first column", hit)
	}
}

// TestTableGroupHeaderLayout: a new group opens a reserved band above its first
// row, while rows in the same group stay adjacent.
func TestTableGroupHeaderLayout(t *testing.T) {
	in, tb, _ := advancedTableFixture(t)
	tb.GroupBy("role")
	layout.New(nil).Layout(in.tree.Root, 500, 400)
	rows := tb.TableRows()
	r0 := rows[0].Base().Bounds()
	r1 := rows[1].Base().Bounds()
	r2 := rows[2].Base().Bounds()
	if r1.Y-r0.Y != r0.H {
		t.Fatalf("same-group gap = %v, want row height %v", r1.Y-r0.Y, r0.H)
	}
	if r2.Y-r1.Y != r1.H+tree.TableGroupHeaderHeight {
		t.Fatalf("group gap = %v, want row height + %v", r2.Y-r1.Y, tree.TableGroupHeaderHeight)
	}
}
