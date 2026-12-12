package ui

import (
	"strings"
	"testing"
)

const watchUI = `store Board {
	count float64
	label string
}
Window {
	Column {
		Text { id: count text: formatf("%v", store.Board.count) }
	}
}`

// TestStoreWatchFiresOnChange: the goi-level handle reaches the tree watcher,
// and the write itself does not call it (a frame drains).
func TestStoreWatchFiresOnChange(t *testing.T) {
	a, win := reloadApp(t, watchUI)
	board := win.Store("Board")
	calls := 0
	unwatch := board.Watch("count", func() { calls++ })
	defer unwatch()

	board.SetData("count", 1.0)
	if calls != 0 {
		t.Fatalf("a watcher ran inside SetData: %d", calls)
	}
	if err := win.tree.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	board.SetData("count", 1.0)
	if err := win.tree.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("the same value fired the watcher: %d", calls)
	}
	_ = a
}

// TestStoreWatchOnMissingFieldReports: a typo in a field name is a diagnostic,
// not a silent no-op, and the returned unwatch is still usable.
func TestStoreWatchOnMissingFieldReports(t *testing.T) {
	a, win := reloadApp(t, watchUI)
	var reported []error
	a.OnError = func(err error) { reported = append(reported, err) }
	unwatch := win.Store("Board").Watch("nope", func() {})
	unwatch()
	if len(reported) == 0 || !strings.Contains(reported[0].Error(), "no field") {
		t.Fatalf("reported = %v, want a missing field error", reported)
	}
}

// TestStoreWatchDroppedByReload: a reload replaces the tree, so the old watcher
// is gone and the new Bind registers its own.
func TestStoreWatchDroppedByReload(t *testing.T) {
	a, win := reloadApp(t, watchUI)
	calls := 0
	win.Store("Board").Watch("count", func() { calls++ })
	if err := applyReloadSource(t, a, strings.Replace(watchUI, "count float64", "count float64\n\tother bool", 1)); err != nil {
		t.Fatal(err)
	}
	if err := a.win.tree.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("a watcher from the old tree ran: %d", calls)
	}
	if n := a.win.tree.WatchCount("Board.count"); n != 0 {
		t.Fatalf("the new tree kept %d watchers", n)
	}
}
