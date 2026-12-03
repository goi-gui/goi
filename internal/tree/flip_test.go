package tree

import "testing"

// flipRows builds a keyed list whose rows slide with flip, so a fill that
// reorders them can be watched.
func flipRows(t *testing.T, flip string) (*Tree, *Column) {
	t.Helper()
	flipLine := ""
	if flip != "" {
		flipLine = "flip: " + flip
	}
	src := "store App { rows []row }\n" +
		"type row struct { id string title string }\n" +
		"Window {\n\tColumn {\n\t\tid: box\n\n" +
		"\t\tfor _, r := range store.App.rows {\n" +
		"\t\t\tText {\n\t\t\t\tkey: r.id\n\t\t\t\t" + flipLine + "\n\t\t\t\ttext: r.title\n\t\t\t}\n" +
		"\t\t}\n\t}\n}\n"
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("box")
	return tr, n.(*Column)
}

// placeRowsAt gives each row the slot a layout would have given it, in the
// order the fill left them.
func placeRowsAt(rows []*NodeBase) {
	for i, n := range rows {
		n.SetBounds(Rect{Y: float64(i) * 20, W: 100, H: 20})
	}
}

// TestFlipSlidesRowsToTheirNewSlot: a fill that reorders keyed rows starts each
// moved row at its old slot and slides it home over the flip time.
func TestFlipSlidesRowsToTheirNewSlot(t *testing.T) {
	tr, box := flipRows(t, "200ms")
	tr.SetStoreData("App", "rows", rowData("a", "b", "c"))
	rows := rowsOf(box)
	placeRowsAt(rows)

	tr.SetStoreData("App", "rows", rowData("c", "a", "b"))
	next := rowsOf(box)
	placeRowsAt(next)
	if !tr.StartFlip() {
		t.Fatal("the moved rows did not start a slide")
	}
	// c went from 40 to 0, a from 0 to 20, b from 20 to 40.
	if dx, dy := next[0].FlipOffset(); dx != 0 || dy != 40 {
		t.Fatalf("c offset = %v,%v, want 0,40", dx, dy)
	}
	if _, dy := next[1].FlipOffset(); dy != -20 {
		t.Fatalf("a offset = %v, want -20", dy)
	}
	if _, dy := next[2].FlipOffset(); dy != -20 {
		t.Fatalf("b offset = %v, want -20", dy)
	}

	tr.AdvanceFlip(0)
	tr.AdvanceFlip(0.1)
	if _, dy := next[0].FlipOffset(); dy <= 0 || dy >= 40 {
		t.Fatalf("c halfway offset = %v, want it partway home", dy)
	}
	tr.AdvanceFlip(0.1)
	if tr.AdvanceFlip(0.01) {
		t.Fatal("the slide is still running after its duration")
	}
	for _, n := range next {
		if dx, dy := n.FlipOffset(); dx != 0 || dy != 0 {
			t.Fatalf("offset after the slide = %v,%v, want 0,0", dx, dy)
		}
	}
}

// TestFlipZeroDoesNotSlide: without a flip duration a reorder is as instant as
// it was before the property existed.
func TestFlipZeroDoesNotSlide(t *testing.T) {
	tr, box := flipRows(t, "")
	tr.SetStoreData("App", "rows", rowData("a", "b", "c"))
	placeRowsAt(rowsOf(box))

	tr.SetStoreData("App", "rows", rowData("c", "a", "b"))
	next := rowsOf(box)
	placeRowsAt(next)
	if tr.StartFlip() {
		t.Fatal("a row slid without a flip duration")
	}
	for _, n := range next {
		if _, dy := n.FlipOffset(); dy != 0 {
			t.Fatalf("offset without a flip = %v, want 0", dy)
		}
	}
}
