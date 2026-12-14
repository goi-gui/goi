package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

func cellEditFixture(t *testing.T) (*interactor, *tree.Table, *tree.TableCell) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Table {
		id:    t
		width: 420
		TableColumn { columnKey: "name" label: "Name" width: 200 }
		TableColumn { columnKey: "role" label: "Role" width: 200 }
		TableRow {
			TableCell { id: name value: "Ada" editable: true Text { text: "Ada" } }
			TableCell { value: "Math" Text { text: "Math" } }
		}
	}
}`, 420, 300)
	return in, MustByID[*Table](win, "t"), MustByID[*TableCell](win, "name")
}

// TestTableCellEditing: clicking an editable cell opens the inline editor,
// typing changes the buffer, Enter commits Value, visible text and CellEdit.
func TestTableCellEditing(t *testing.T) {
	in, table, cell := cellEditFixture(t)
	var edits []tree.CellEditEvent
	table.OnCellEdit(func(e tree.CellEditEvent) { edits = append(edits, e) })
	if !cell.Editable.Get() {
		t.Fatal("editable prop was not set")
	}
	r := absoluteRect(cell)
	clickAt(in, r.X+40, r.Y+r.H/2)
	if !cell.Editing || in.editingCell != cell {
		t.Fatalf("cell did not start editing: editing=%v marker=%v", cell.Editing, in.editingCell)
	}
	if in.focus != cell.M3() || in.kbd != cell.Base().Node() {
		t.Fatalf("focus=%v kbd=%v, want the editing cell", in.focus, in.kbd)
	}
	in.Char('!')
	if cell.Text.Get() != "Ada!" {
		t.Fatalf("buffer = %q", cell.Text.Get())
	}
	in.key(tree.KeyEnter, Mods{})
	if cell.Editing || in.editingCell != nil {
		t.Fatal("Enter left the cell editing")
	}
	if cell.Value.Get() != "Ada!" {
		t.Fatalf("value = %q", cell.Value.Get())
	}
	if txt, ok := cell.Kids()[0].Node().(*tree.Text); !ok || txt.Text.Get() != "Ada!" {
		t.Fatalf("visible text was not updated: %v", cell.Kids()[0].Node())
	}
	if len(edits) != 1 || edits[0] != (tree.CellEditEvent{Row: 0, Column: 0, Value: "Ada!"}) {
		t.Fatalf("edits = %+v", edits)
	}
}

// TestTableCellEditCancel: Escape discards the buffer and leaves the cell alone.
func TestTableCellEditCancel(t *testing.T) {
	in, _, cell := cellEditFixture(t)
	r := absoluteRect(cell)
	clickAt(in, r.X+40, r.Y+r.H/2)
	in.Char('x')
	in.key(tree.KeyEscape, Mods{})
	if cell.Editing || cell.Value.Get() != "Ada" || cell.Text.Get() != "Ada" {
		t.Fatalf("cancel: editing=%v value=%q buffer=%q", cell.Editing, cell.Value.Get(), cell.Text.Get())
	}
}
