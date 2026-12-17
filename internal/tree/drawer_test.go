package tree

import "testing"

func TestDrawerSlotBuildsPanelAndPaintsLast(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	DrawerWrapper {
		$leading { Column { Text { text: "Menu" } } }
		Column { Text { text: "Content" } }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	dw := tr.Root.Base().Kids()[0].Node().(*DrawerWrapper)
	if dw.Leading == nil {
		t.Fatal("the drawer slot did not build a panel")
	}
	order := dw.PaintOrder()
	if len(order) != 2 || order[1] != dw.Leading.Base() {
		t.Fatalf("paint order = %v, want the drawer panel last", order)
	}
}

func TestDrawerDuplicateSlotRejected(t *testing.T) {
	src := `Window { DrawerWrapper { $leading { } $leading { } } }`
	if _, diag := BuildSource([]byte(src), nil); diag.Empty() {
		t.Fatal("a second $leading was accepted")
	}
}

func TestDrawerAdvanceAndProgrammaticAPI(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	DrawerWrapper {
		id: d
		$leading { Column { width: 200 height: 100% } }
		Column { }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("d")
	d := n.(*DrawerWrapper)
	d.EffectiveProgress()
	if d.Progress != 0 {
		t.Fatalf("closed progress = %v", d.Progress)
	}
	d.Open()
	if !d.IsOpen() {
		t.Fatal("Open did not set the target")
	}
	if !tr.AdvanceDrawers(0.125) {
		t.Fatal("AdvanceDrawers reported idle during the opening slide")
	}
	if d.Progress <= 0 || d.Progress >= 1 {
		t.Fatalf("mid-slide progress = %v, want between 0 and 1", d.Progress)
	}
	tr.AdvanceDrawers(0.3)
	if d.Progress != 1 {
		t.Fatalf("finished progress = %v, want 1", d.Progress)
	}
	if d.Toggle() || d.IsOpen() {
		t.Fatal("Toggle did not close")
	}
}
