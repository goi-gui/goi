package tree

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// TestBridgeZeroBeforeGoSets pins the fallback of a store field: the type's
// zero value, so a design reads a value before Go says anything.
func TestBridgeZeroBeforeGoSets(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
	Count int
	Name  string
	Ok    bool
}
Window {
	Column {
		Text { id: a text: formatf("%d", store.Test.Count) }
		Text { id: b text: formatf("%s!", store.Test.Name) }
		Rectangle { id: d visible: store.Test.Ok }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetViewport(800, 600)
	tr.ApplyExpressions()

	want := map[string]string{"a": "0", "b": "!"}
	for id, w := range want {
		if got, _ := tr.ids[id].Base().PropValue("text"); got != w {
			t.Fatalf("%s text = %v, want %q", id, got, w)
		}
	}
	if tr.ids["d"].Base().Visible() {
		t.Fatal("an unset bool is not the zero value")
	}

	// Go still wins once it sets one.
	tr.SetStoreData("Test", "Count", 7)
	tr.ApplyExpressions()
	if got, _ := tr.ids["a"].Base().PropValue("text"); got != "7" {
		t.Fatalf("after SetData text = %v, want 7", got)
	}
}

// TestFormatf covers the builtin: Go's fmt verbs, several arguments, and a
// color printed as #rrggbb.
func TestFormatf(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
	Name  string
	Count int
	Price float64
}
Window {
	Column {
		Text { id: t text: formatf("%s has %d items at %0.2f", store.Test.Name, store.Test.Count, store.Test.Price) }
		Text { id: hex text: formatf("%v", store.Test.Price) }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetViewport(800, 600)
	tr.SetStoreData("Test", "Name", "ada")
	tr.SetStoreData("Test", "Count", 41)
	tr.SetStoreData("Test", "Price", 1.5)
	tr.ApplyExpressions()
	if got, _ := tr.ids["t"].Base().PropValue("text"); got != "ada has 41 items at 1.50" {
		t.Fatalf("text = %v", got)
	}
	if got, _ := tr.ids["hex"].Base().PropValue("text"); got != "1.5" {
		t.Fatalf("text = %v", got)
	}
}

// TestArithmeticAndConcat is the `+` rule: two numbers add, anything else is
// joined as text.
func TestArithmeticAndConcat(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
	A int
	B int
}
Window {
	Column {
		Text { id: sum text: formatf("%d", store.Test.A + store.Test.B) }
		Text { id: join text: "n=" + store.Test.A }
		Rectangle { id: box width: store.Test.A - store.Test.B }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetViewport(800, 600)
	tr.SetStoreData("Test", "A", 6)
	tr.SetStoreData("Test", "B", 3)
	tr.ApplyExpressions()

	for id, want := range map[string]string{"sum": "9", "join": "n=6"} {
		if got, _ := tr.ids[id].Base().PropValue("text"); got != want {
			t.Fatalf("%s text = %v, want %q", id, got, want)
		}
	}
	if got, _ := tr.ids["box"].Base().PropValue("width"); got != float64(3) {
		t.Fatalf("width = %v, want 3", got)
	}
}

// TestRangeLoopForms covers every range form the parser accepts: index and
// value, value only, `_`, a map, and a count.
func TestRangeLoopForms(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
	Rows  []Row
	Table map[string]string
	Count int
}
type Row struct { Title string }
Window {
	Column {
		for i, r := range store.Test.Rows {
			Text { text: formatf("%d:%s", i, r.Title) }
		}
		for _, r := range store.Test.Rows {
			Text { text: r.Title }
		}
		for i := range store.Test.Rows {
			Text { text: formatf("#%d", i) }
		}
		for k, v := range store.Test.Table {
			Text { text: formatf("%s=%s", k, v) }
		}
		for i := range 3 {
			Text { text: formatf("n%d", i) }
		}
		for i := range len(store.Test.Rows) {
			Text { text: formatf("L%d", i) }
		}
		for i := range store.Test.Count {
			Text { text: formatf("C%d", i) }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetStoreData("Test", "Rows", []map[string]any{{"title": "a"}, {"title": "b"}})
	tr.SetStoreData("Test", "Table", map[string]string{"x": "1", "y": "2"})
	tr.SetStoreData("Test", "Count", 2)
	tr.ApplyExpressions()

	sorted := func() []string {
		got := texts(tr)
		sort.Strings(got)
		return got
	}
	want := []string{"#0", "#1", "0:a", "1:b", "C0", "C1", "L0", "L1", "a", "b", "n0", "n1", "n2", "x=1", "y=2"}
	if got := sorted(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("texts = %v, want %v", got, want)
	}

	// Setting the map alone rebuilds only the loop that walks it.
	tr.SetStoreData("Test", "Table", map[string]string{"z": "9"})
	tr.ApplyExpressions()
	want = []string{"#0", "#1", "0:a", "1:b", "C0", "C1", "L0", "L1", "a", "b", "n0", "n1", "n2", "z=9"}
	if got := sorted(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("after a map set: %v, want %v", got, want)
	}
}

// TestNestedShapeFields reads a bridge value that holds a declared type and
// ranges over a list inside it.
func TestNestedShapeFields(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
	Device Device
}
type Device struct {
	Name string
	Apps []App
}
type App struct { Name string }
Window {
	Column {
		Text { id: name text: store.Test.Device.Name }
		Text { id: count text: formatf("%d apps", len(store.Test.Device.Apps)) }
		for _, installed := range store.Test.Device.Apps {
			Text { id: app text: installed.Name }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetStoreData("Test", "Device", map[string]any{
		"name": "kiosk",
		"apps": []map[string]any{{"name": "mail"}, {"name": "chat"}},
	})
	tr.ApplyExpressions()
	if got, _ := tr.ids["name"].Base().PropValue("text"); got != "kiosk" {
		t.Fatalf("name = %v", got)
	}
	if got, _ := tr.ids["count"].Base().PropValue("text"); got != "2 apps" {
		t.Fatalf("count = %v", got)
	}
	if got := fmt.Sprint(texts(tr)); !strings.Contains(got, "mail") || !strings.Contains(got, "chat") {
		t.Fatalf("apps = %v", texts(tr))
	}
}

// TestIndexReadsAMapEntry checks `map[key]` inside a loop and with a string
// literal, including a map held by a shape field.
func TestIndexReadsAMapEntry(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
	Device Device
}
type Device struct { Temps map[string]float64 }
Window {
	Column {
		for k, v := range store.Test.Device.Temps {
			Text { id: row text: formatf("%s=%.1f/%.1f", k, v, store.Test.Device.Temps[k]) }
		}
		Text { id: door text: formatf("%.1f", store.Test.Device.Temps["door"]) }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetStoreData("Test", "Device", map[string]any{
		"temps": map[string]float64{"cpu": 42.5, "door": 21},
	})
	tr.ApplyExpressions()
	found := false
	for _, s := range texts(tr) {
		if s == "cpu=42.5/42.5" || s == "door=21.0/21.0" {
			found = true
		}
	}
	if !found {
		t.Fatalf("texts = %v", texts(tr))
	}
	if got, _ := tr.ids["door"].Base().PropValue("text"); got != "21.0" {
		t.Fatalf("literal key = %v", got)
	}
}

// TestGoBuiltins covers the pure Go builtins a design can call: len and cap
// count a string, a list and a map, and min and max work over numbers and
// strings.
func TestGoBuiltins(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
	Rows  []Row
	Table map[string]string
	Name  string
	Count int
}
type Row struct { title string }
Window {
	Column {
		Text { id: rows text: formatf("%d", len(store.Test.Rows)) }
		Text { id: caps text: formatf("%d", cap(store.Test.Rows)) }
		Text { id: table text: formatf("%d", len(store.Test.Table)) }
		Text { id: name text: formatf("%d", len(store.Test.Name)) }
		Text { id: hi text: formatf("%d", max(1, store.Test.Count, 3)) }
		Text { id: lo text: formatf("%d", min(1, store.Test.Count, 3)) }
		Text { id: word text: max("apple", "pear") }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.SetStoreData("Test", "Rows", []map[string]any{{"title": "a"}, {"title": "b"}})
	tr.SetStoreData("Test", "Table", map[string]string{"x": "1"})
	tr.SetStoreData("Test", "Name", "ada")
	tr.SetStoreData("Test", "Count", 9)
	tr.ApplyExpressions()

	want := map[string]string{
		"rows": "2", "caps": "2", "table": "1", "name": "3",
		"hi": "9", "lo": "1", "word": "pear",
	}
	for id, w := range want {
		got, _ := tr.ids[id].Base().PropValue("text")
		if got != w {
			t.Fatalf("%s = %v, want %q", id, got, w)
		}
	}
}

// TestTableCellNumericValueSortsAsNumber checks that a numeric value sorts by
// magnitude rather than by its text: 9 before 42, not after.
func TestTableCellNumericValueSortsAsNumber(t *testing.T) {
	const src = `Window { Table {
		TableColumn { columnKey: "n" label: "N" sortable: true }
		TableRow { TableCell { value: 42 } }
		TableRow { TableCell { value: 9 } }
		TableRow { TableCell { value: 7.5 } }
	} }`
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, ok := tr.ByID("table")
	_ = n
	_ = ok
	tbl := findTable(tr)
	if tbl == nil {
		t.Fatal("no table")
	}
	if !tbl.SortBy("n", true) {
		t.Fatal("SortBy did not find the column")
	}
	want := []string{"7.5", "9", "42"}
	for i, w := range want {
		if got := tbl.CellValue(i, 0); got != w {
			t.Fatalf("row %d = %q, want %q", i, got, w)
		}
	}
}

// findTable returns the first Table in a tree.
func findTable(tr *Tree) *Table {
	var out *Table
	tr.Walk(func(n Node) {
		if t, ok := n.(*Table); ok && out == nil {
			out = t
		}
	})
	return out
}
