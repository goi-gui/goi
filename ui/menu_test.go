package ui

import "testing"

func TestMenuHandlers(t *testing.T) {
	a, w := reloadApp(t, `Window { background: #ffffffff }`)
	if err := w.SetAppMenu([]AppMenu{{Label: "File", Items: []AppMenuItem{{ID: "new", Label: "New"}}}}); err == nil {
		t.Fatal("headless window accepted a native menu")
	}
	calls := 0
	off := w.OnMenu("new", func() { calls++ })
	w.menuSelected("new")
	a.drainPosted()
	if calls != 1 {
		t.Fatalf("menu handler calls = %d, want 1", calls)
	}
	off()
	w.menuSelected("new")
	a.drainPosted()
	if calls != 1 {
		t.Fatalf("unsubscribed handler ran: calls = %d", calls)
	}
	a, w = reloadApp(t, `Window { background: #ffffffff }`)
	w.OnMenu("open", func() { calls++ })
	if err := w.Bind(func(*Window) error { return nil }); err != nil {
		t.Fatal(err)
	}
	w.menuSelected("open")
	a.drainPosted()
	if calls != 1 {
		t.Fatalf("Bind did not clear menu handlers: calls = %d", calls)
	}
}

func TestOpenWindowNeedsPrimaryWindow(t *testing.T) {
	a := newHeadlessApp()
	if _, err := a.OpenWindow("ui/Child.goi"); err == nil {
		t.Fatal("OpenWindow before LoadWindow succeeded")
	}
	_, w := reloadApp(t, `Window { background: #ffffffff }`)
	if _, err := w.OpenWindow("ui/Child.goi"); err == nil {
		t.Fatal("OpenWindow on headless window succeeded")
	}
}
