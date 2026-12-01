package ui

import (
	"strings"
	"testing"
)

type bridgeRow struct {
	ID string `goi:"id"`
}

const bridgeUI = `store Test {
	rows []row
	onOpen func(id string)
}
type row struct { id string }
Window {
	Column {
		for _, row := range store.Test.rows {
			Button { id: open label: "open" onClick: func() { store.Test.onOpen(row.id) } }
		}
	}
}`

// TestSetHandlerRunsOnClick is the whole bridge round trip: the design declares
// the handler and the call, Go supplies the body.
func TestSetHandlerRunsOnClick(t *testing.T) {
	_, w := reloadApp(t, bridgeUI)
	var btn *Button
	OnEachStore(w.Store("Test"), "rows", func(b *Button, _ bridgeRow) { btn = b })
	w.Store("Test").SetData("rows", []bridgeRow{{ID: "42"}})
	var got string
	if err := w.Store("Test").SetHandler("onOpen", func(id string) { got = id }); err != nil {
		t.Fatal(err)
	}
	btn.Click.Emit(ClickEvent{})
	if got != "42" {
		t.Fatalf("handler got %q, want 42", got)
	}
}

func TestSetHandlerMissingIsReported(t *testing.T) {
	_, w := reloadApp(t, bridgeUI)
	var btn *Button
	OnEachStore(w.Store("Test"), "rows", func(b *Button, _ bridgeRow) { btn = b })
	w.Store("Test").SetData("rows", []bridgeRow{{ID: "42"}})
	btn.Click.Emit(ClickEvent{})
	if err := w.tree.Err(); err == nil || !strings.Contains(err.Error(), "no handler registered") {
		t.Fatalf("err = %v", err)
	}
}
