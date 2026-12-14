package tree

import "testing"

const tableAdvancedSource = `Window {
	Table {
		id:      t
		width:   400
		height:  300
		TableColumn { columnKey: "name" label: "Name" width: 140 sortable: true }
		TableColumn { columnKey: "role" label: "Role" width: 140 }
		TableColumn { columnKey: "age" label: "Age" width: 80 numeric: true }
		TableRow {
			TableCell { id: c1 value: "Ada"   Text { text: "Ada" } }
			TableCell { value: "Math"        Text { text: "Math" } }
			TableCell { value: "31"          Text { text: "31" } }
		}
		TableRow {
			TableCell { value: "Kaan" Text { text: "Kaan" } }
			TableCell { value: "Engineer" Text { text: "Engineer" } }
			TableCell { value: "40" Text { text: "40" } }
		}
		TableRow {
			TableCell { value: "Grace" Text { text: "Grace" } }
			TableCell { value: "Engineer" Text { text: "Engineer" } }
			TableCell { value: "28" Text { text: "28" } }
		}
	}
}`

func advancedTable(t *testing.T) *Table {
	t.Helper()
	tr, diag := BuildSource([]byte(tableAdvancedSource), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	return tr.ids["t"].(*Table)
}

func TestTableFilter(t *testing.T) {
	tb := advancedTable(t)
	if got := len(tb.TableRows()); got != 3 {
		t.Fatalf("rows = %d, want 3", got)
	}
	tb.SetFilter("engineer")
	rows := tb.TableRows()
	if len(rows) != 2 || CellValue(rows[0], 0) != "Kaan" || CellValue(rows[1], 0) != "Grace" {
		t.Fatalf("filtered rows = %v", rows)
	}
	tb.SetFilter("ada 31")
	if rows := tb.TableRows(); len(rows) != 1 || CellValue(rows[0], 0) != "Ada" {
		t.Fatalf("multi-word filter = %d rows", len(rows))
	}
	tb.SetFilter("nobody")
	if len(tb.TableRows()) != 0 {
		t.Fatal("a non-matching filter left rows")
	}
	tb.SetFilter("")
	if len(tb.TableRows()) != 3 {
		t.Fatal("clearing the filter did not restore rows")
	}
}

func TestTableGrouping(t *testing.T) {
	tb := advancedTable(t)
	if !tb.GroupBy("role") {
		t.Fatal("GroupBy(role) failed")
	}
	if tb.GroupBy("missing") {
		t.Fatal("GroupBy accepted a missing key")
	}
	rows := tb.TableRows()
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	if tb.GroupLabel(rows[0]) != "Engineer" || tb.GroupLabel(rows[2]) != "Math" {
		t.Fatalf("groups = %q %q", tb.GroupLabel(rows[0]), tb.GroupLabel(rows[2]))
	}
	if !tb.StartsGroup(rows[0], nil) || tb.StartsGroup(rows[1], rows[0]) || !tb.StartsGroup(rows[2], rows[1]) {
		t.Fatal("group boundaries are wrong")
	}
	if !tb.GroupBy("") || tb.GroupIndex() != -1 {
		t.Fatal("clearing grouping failed")
	}
}

func TestTableMoveColumn(t *testing.T) {
	tb := advancedTable(t)
	tb.Sort(0, true)
	if !tb.MoveColumn(0, 2) {
		t.Fatal("MoveColumn failed")
	}
	cols := tb.TableColumns()
	if cols[0].Key.Get() != "role" || cols[1].Key.Get() != "age" || cols[2].Key.Get() != "name" {
		t.Fatalf("columns = %q %q %q", cols[0].Key.Get(), cols[1].Key.Get(), cols[2].Key.Get())
	}
	rows := tb.TableRows()
	if CellValue(rows[0], 0) != "Math" || CellValue(rows[0], 2) != "Ada" {
		t.Fatalf("row cells did not follow: %q %q", CellValue(rows[0], 0), CellValue(rows[0], 2))
	}
	if got := tb.SortIndex(); got != 2 {
		t.Fatalf("sort column = %d, want 2 after the move", got)
	}
	if tb.MoveColumn(9, 0) {
		t.Fatal("out-of-range MoveColumn succeeded")
	}
}
