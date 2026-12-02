package tree

import "testing"

// keyRow is the row the test loop walks; the goi tags are the field names the
// design reads.
type keyRow struct {
	ID    string "goi:\"id\""
	Title string "goi:\"title\""
}

// keyedRows builds a keyed list and returns the parent the rows live in.
func keyedRows(t *testing.T, key, effect bool) (*Tree, *Column) {
	t.Helper()
	keyLine := ""
	if key {
		keyLine = "key: r.id"
	}
	effectLine := ""
	if effect {
		effectLine = "in: fade { duration: 100ms } out: fade { duration: 100ms }"
	}
	src := "store App { rows []row }\n" +
		"type row struct { id string title string }\n" +
		"Window {\n\tColumn {\n\t\tid: box\n\n" +
		"\t\tfor _, r := range store.App.rows {\n" +
		"\t\t\tText {\n\t\t\t\t" + keyLine + "\n\t\t\t\t" + effectLine + "\n\t\t\t\ttext: r.title\n\t\t\t}\n" +
		"\t\t}\n\t}\n}\n"
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	return tr, n.(*Column)
}

func rowsOf(b *Column) []*NodeBase {
	return append([]*NodeBase(nil), b.Kids()...)
}

func rowData(ids ...string) []keyRow {
	out := make([]keyRow, len(ids))
	for i, id := range ids {
		out[i] = keyRow{ID: id, Title: "title-" + id}
	}
	return out
}

// TestKeyedEachKeepsNodes checks the point of a key: the same item keeps the
// same nodes across inserts, removes and reorders.
func TestKeyedEachKeepsNodes(t *testing.T) {
	tr, box := keyedRows(t, true, false)
	tr.SetStoreData("App", "rows", rowData("a", "b", "c"))
	before := rowsOf(box)
	if len(before) != 3 {
		t.Fatalf("rows = %d", len(before))
	}

	tr.SetStoreData("App", "rows", rowData("x", "a", "b", "c"))
	after := rowsOf(box)
	if len(after) != 4 {
		t.Fatalf("rows after insert = %d", len(after))
	}
	if after[0] == before[0] {
		t.Fatal("the inserted row reused an old node")
	}
	if after[1] != before[0] || after[2] != before[1] || after[3] != before[2] {
		t.Fatal("an existing row lost its node on insert")
	}

	tr.SetStoreData("App", "rows", rowData("x", "a", "c"))
	after = rowsOf(box)
	if len(after) != 3 {
		t.Fatalf("remove left %d rows", len(after))
	}
	if after[1] != before[0] || after[2] != before[2] {
		t.Fatal("a surviving row was rebuilt on remove")
	}

	tr.SetStoreData("App", "rows", rowData("c", "x", "a"))
	after = rowsOf(box)
	if after[0] != before[2] || after[2] != before[0] {
		t.Fatal("reorder rebuilt the rows")
	}
}

// TestKeyedEachUpdatesDataInPlace checks that a reused row reads the new item
// without a rebuild.
func TestKeyedEachUpdatesDataInPlace(t *testing.T) {
	tr, box := keyedRows(t, true, false)
	tr.SetStoreData("App", "rows", rowData("a", "b"))
	rows := rowsOf(box)
	row := rows[0]
	tr.ApplyExpressions()
	if got, _ := row.PropValue("text"); got != "title-a" {
		t.Fatalf("text = %v", got)
	}
	tr.SetStoreData("App", "rows", []keyRow{
		{ID: "a", Title: "changed"},
		{ID: "b", Title: "title-b"},
	})
	if rowsOf(box)[0] != row {
		t.Fatal("the row was rebuilt")
	}
	tr.ApplyExpressions()
	if got, _ := row.PropValue("text"); got != "changed" {
		t.Fatalf("text after update = %v", got)
	}
}

// TestUnkeyedEachRebuilds is the fallback: no key means the old index path and
// new nodes.
func TestUnkeyedEachRebuilds(t *testing.T) {
	tr, box := keyedRows(t, false, false)
	tr.SetStoreData("App", "rows", rowData("a", "b"))
	before := rowsOf(box)
	tr.SetStoreData("App", "rows", rowData("a", "b"))
	after := rowsOf(box)
	if after[0] == before[0] {
		t.Fatal("an unkeyed fill reused a node")
	}
}

// TestKeyedEachDuplicateKeyWarns keeps the first row and builds the duplicate.
func TestKeyedEachDuplicateKeyWarns(t *testing.T) {
	tr, box := keyedRows(t, true, false)
	var seen string
	tr.report = func(err error) { seen = err.Error() }
	tr.SetStoreData("App", "rows", rowData("a", "b"))
	tr.SetStoreData("App", "rows", rowData("a", "a"))
	if got := len(rowsOf(box)); got != 2 {
		t.Fatalf("duplicate fill left %d rows", got)
	}
	if seen == "" {
		t.Fatal("a duplicate key was not reported")
	}
}

// TestKeyedEachAnimatesInsertAndRemove covers the two effects a keyed list
// needs: a new row plays its in, and a dropped row plays its out before the
// node leaves.
func TestKeyedEachAnimatesInsertAndRemove(t *testing.T) {
	tr, box := keyedRows(t, true, true)
	tr.SetStoreData("App", "rows", rowData("a", "b"))
	tr.SyncEnterExit()
	old := rowsOf(box)

	// Insert x at the front: the node is new and starts at the far state.
	tr.SetStoreData("App", "rows", rowData("x", "a", "b"))
	rows := rowsOf(box)
	if len(rows) != 3 || rows[0] == old[0] {
		t.Fatalf("insert rows = %d", len(rows))
	}
	added := rows[0]
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	if op := added.EffectOpacity(); op != 0 {
		t.Fatalf("insert opacity = %v, want the in start", op)
	}
	tr.AdvanceEnterExit(0.2)
	if op := added.EffectOpacity(); op != 1 {
		t.Fatalf("insert opacity after in = %v", op)
	}

	// Remove b: its node stays and fades before it is taken away.
	tr.SetStoreData("App", "rows", rowData("x", "a"))
	rows = rowsOf(box)
	if len(rows) != 3 {
		t.Fatalf("rows while leaving = %d, want the removed row kept", len(rows))
	}
	dropped := rows[2]
	if dropped != old[1] {
		t.Fatalf("the wrong row was dropped")
	}
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	if !dropped.TakesSpace() {
		t.Fatal("the dropped row lost its space before the out")
	}
	tr.AdvanceEnterExit(0.05)
	tr.AdvanceEnterExit(0.06)
	for i := 0; i < 4; i++ {
		tr.AdvanceSpace(0.05)
	}
	tr.SyncEnterExit()
	if got := len(rowsOf(box)); got != 2 {
		t.Fatalf("rows after out = %d, want 2", got)
	}
}

// TestKeyedEachWithContinueReuses keeps identity when a row is skipped by a
// continue: the skipped row has no nodes, but the others keep theirs.
func TestKeyedEachWithContinueReuses(t *testing.T) {
	src := "store App { rows []row }\n" +
		"type row struct { id string skip bool }\n" +
		"Window {\n\tColumn {\n\t\tid: box\n\n" +
		"\t\tfor _, r := range store.App.rows {\n" +
		"\t\t\tif r.skip {\n\t\t\t\tcontinue\n\t\t\t}\n" +
		"\t\t\tText { key: r.id text: r.id }\n" +
		"\t\t}\n\t}\n}\n"
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	type row struct {
		ID   string "goi:\"id\""
		Skip bool   "goi:\"skip\""
	}
	tr.SetStoreData("App", "rows", []row{{ID: "a"}, {ID: "skip", Skip: true}, {ID: "b"}})
	if got := len(box.Kids()); got != 2 {
		t.Fatalf("rows = %d, want 2", got)
	}
	first := box.Kids()[0]
	tr.SetStoreData("App", "rows", []row{{ID: "a"}, {ID: "skip", Skip: true}, {ID: "b"}})
	if box.Kids()[0] != first {
		t.Fatal("a loop with continue lost its row identity")
	}
	// The skipped row becomes visible: it has no nodes to reuse, so only it
	// builds.
	tr.SetStoreData("App", "rows", []row{{ID: "a"}, {ID: "skip"}, {ID: "b"}})
	if got := len(box.Kids()); got != 3 {
		t.Fatalf("rows after unskip = %d, want 3", got)
	}
	if box.Kids()[0] != first {
		t.Fatal("unskipping rebuilt the other rows")
	}
}

// TestKeyedEachWithBreakReuses keeps the row before a break and builds the
// rows a moved break lets through.
func TestKeyedEachWithBreakReuses(t *testing.T) {
	src := "store App { rows []row }\n" +
		"type row struct { id string stop bool }\n" +
		"Window {\n\tColumn {\n\t\tid: box\n\n" +
		"\t\tfor _, r := range store.App.rows {\n" +
		"\t\t\tText { key: r.id text: r.id }\n" +
		"\t\t\tif r.stop {\n\t\t\t\tbreak\n\t\t\t}\n" +
		"\t\t}\n\t}\n}\n"
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	type row struct {
		ID   string "goi:\"id\""
		Stop bool   "goi:\"stop\""
	}
	tr.SetStoreData("App", "rows", []row{{ID: "a", Stop: true}, {ID: "b"}})
	if got := len(box.Kids()); got != 1 {
		t.Fatalf("rows before break = %d, want 1", got)
	}
	first := box.Kids()[0]
	tr.SetStoreData("App", "rows", []row{{ID: "a"}, {ID: "b"}})
	if got := len(box.Kids()); got != 2 {
		t.Fatalf("rows after moving the break = %d, want 2", got)
	}
	if box.Kids()[0] != first {
		t.Fatal("moving the break rebuilt the row before it")
	}
}

// TestKeyedEachKeepsOutAcrossFills checks that a second data write does not cut
// a row's out: it is still leaving until the effect ends.
func TestKeyedEachKeepsOutAcrossFills(t *testing.T) {
	tr, box := keyedRows(t, true, true)
	tr.SetStoreData("App", "rows", rowData("a", "b", "c"))
	tr.SyncEnterExit()
	old := rowsOf(box)
	tr.SetStoreData("App", "rows", rowData("a", "c"))
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.05)
	if len(rowsOf(box)) != 3 {
		t.Fatalf("rows before the second fill = %d", len(rowsOf(box)))
	}
	// An unrelated write while the out runs must keep the leaving nodes.
	tr.SetStoreData("App", "rows", rowData("a", "c"))
	rows := rowsOf(box)
	if len(rows) != 3 {
		t.Fatalf("rows after the second fill = %d, want the leaving row kept", len(rows))
	}
	if rows[1] != old[1] {
		t.Fatalf("the leaving row was replaced")
	}
	if rows[1].Visible() || !rows[1].TakesSpace() {
		t.Fatalf("leaving row visible=%v space=%v", rows[1].Visible(), rows[1].TakesSpace())
	}
	tr.AdvanceEnterExit(0.06)
	for i := 0; i < 4; i++ {
		tr.AdvanceSpace(0.05)
	}
	tr.SyncEnterExit()
	if got := len(rowsOf(box)); got != 2 {
		t.Fatalf("rows after out = %d, want 2", got)
	}
}

// TestKeyedEachRevivesLeavingRow checks delete-then-undo: the same key comes
// back while its out runs, and the row reverses in place instead of building a
// second copy.
func TestKeyedEachRevivesLeavingRow(t *testing.T) {
	tr, box := keyedRows(t, true, true)
	tr.SetStoreData("App", "rows", rowData("a", "b"))
	tr.SyncEnterExit()
	old := rowsOf(box)
	tr.SetStoreData("App", "rows", rowData("a"))
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.05)
	tr.SetStoreData("App", "rows", rowData("a", "b"))
	rows := rowsOf(box)
	if len(rows) != 2 {
		t.Fatalf("rows after undo = %d, want 2", len(rows))
	}
	if rows[1] != old[1] {
		t.Fatal("the undone row was rebuilt instead of revived")
	}
	if !rows[1].Visible() {
		t.Fatal("the revived row stayed hidden")
	}
	tr.SyncEnterExit()
	tr.AdvanceEnterExit(0)
	tr.AdvanceEnterExit(0.2)
	if op := rows[1].EffectOpacity(); op != 1 {
		t.Fatalf("revived opacity = %v, want 1", op)
	}
}

// TestKeyedNeverShownRowLeavesWithoutOut: a row dropped while its delayed in
// is still waiting never showed a picture, so it goes without an out.
func TestKeyedNeverShownRowLeavesWithoutOut(t *testing.T) {
	src := "store App { rows []row }\n" +
		"type row struct { id string title string }\n" +
		"Window {\n\tColumn {\n\t\tid: box\n\n" +
		"\t\tfor _, r := range store.App.rows {\n" +
		"\t\t\tText {\n\t\t\t\tkey: r.id\n" +
		"\t\t\t\tin: fade { duration: 100ms delay: 300ms }\n" +
		"\t\t\t\tout: fade { duration: 100ms }\n" +
		"\t\t\t\ttext: r.title\n\t\t\t}\n" +
		"\t\t}\n\t}\n}\n"
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	box := n.(*Column)
	tr.SetStoreData("App", "rows", rowData("a"))
	tr.SyncEnterExit()

	tr.SetStoreData("App", "rows", rowData("a", "b"))
	if got := len(rowsOf(box)); got != 2 {
		t.Fatalf("rows after insert = %d", got)
	}
	tr.SetStoreData("App", "rows", rowData("a"))
	tr.SyncEnterExit()
	tr.SyncEnterExit()
	if got := len(rowsOf(box)); got != 1 {
		t.Fatalf("the never shown row stayed: %d rows", got)
	}
}
