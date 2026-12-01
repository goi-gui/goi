package tree

import (
	"strings"
	"testing"
)

const bridgeUI = `store Test {
	rows []row
	onOpen func(id string)
	onToggle func(on bool)
	onVolume func(v float64)
	onNote func(text string)
	onIndex func(index float64)
}
type row struct { id string, title string }
Window {
	Column {
		for _, row := range store.Test.rows {
			Text { id: card text: row.title onClick: func() { store.Test.onOpen(row.id) } }
		}
		Checkbox { id: check label: "on" onToggle: store.Test.onToggle }
		Slider { id: volume onChange: store.Test.onVolume }
		TextField { id: field onEdit: store.Test.onNote onSubmit: store.Test.onNote }
		Tabs {
			id: tabs
			onSelect: store.Test.onIndex
			Tab { label: "One" selected: true }
			Tab { label: "Two" }
		}
	}
}`

// TestBridgeClickUsesTheRowAtFireTime covers the reason arguments stay syntax:
// `store.Test.onOpen(row.id)` must read the row that exists when the click happens,

// TestBridgeEventPayload passes the event's own value through `event`, and a
// missing handler is reported instead of panicking.
func TestBridgeEventPayload(t *testing.T) {
	var errs []error
	tr, diag := BuildSource([]byte(bridgeUI), &Hooks{Error: func(err error) { errs = append(errs, err) }})
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	var toggled bool
	var volume float64
	var note string
	var index int
	if err := tr.SetStoreHandler("Test.onToggle", func(on bool) { toggled = on }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.onVolume", func(v float64) { volume = v }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.onNote", func(text string) { note = text }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.onIndex", func(i int) { index = i }); err != nil {
		t.Fatal(err)
	}
	tr.ids["check"].(*Checkbox).Toggle.Emit(true)
	tr.ids["volume"].(*Slider).Change.Emit(0.75)
	tr.ids["field"].(*TextField).Edit.Emit("hi")
	tr.ids["field"].(*TextField).Submit.Emit("done")
	tr.ids["tabs"].(*Tabs).Select.Emit(1)
	if !toggled || volume != 0.75 || note != "done" || index != 1 {
		t.Fatalf("toggled = %v, volume = %v, note = %q, index = %v", toggled, volume, note, index)
	}

	tr2, diag := BuildSource([]byte(bridgeUI), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr2.ids["check"].(*Checkbox).Toggle.Emit(true)
	if err := tr2.Err(); err == nil || !strings.Contains(err.Error(), "no handler registered") {
		t.Fatalf("err = %v", err)
	}
}

// TestSetObscureTextDrivesTheField: a reveal button a design can wire on its

// TestClearEmptiesTextInputs covers both paths to the same method: Go calls
// Clear, and a design calls `id.clear()`. The caret, selection and IME
// composition return to the start with the value.
func TestClearEmptiesTextInputs(t *testing.T) {
	var errs []error
	tr, diag := BuildSource([]byte(`Window { Column {
		TextField { id: field text: "name" }
		TextArea { id: area text: "notes" }
		SearchBar { id: search text: "query" }
		Button { id: clearField label: "x" onClick: field.clear }
		Button { id: clearArea label: "x" onClick: area.clear }
		Button { id: clearSearch label: "x" onClick: search.clear }
	} }`), &Hooks{Error: func(err error) { errs = append(errs, err) }})
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	field := tr.ids["field"].(*TextField)
	field.Caret = 2
	field.SelAnchor = 0
	field.SetPreedit("na", 1)
	field.Clear()
	if field.Text.Get() != "" || field.Caret != 0 || field.SelAnchor != -1 || field.Preedit != "" {
		t.Fatalf("field after Clear = %q caret %d anchor %d preedit %q",
			field.Text.Get(), field.Caret, field.SelAnchor, field.Preedit)
	}

	for _, id := range []string{"clearArea", "clearSearch"} {
		tr.ids[id].(*Button).Base().Click.Emit(ClickEvent{})
	}
	if area := tr.ids["area"].(*TextArea); area.Text.Get() != "" || area.Caret != 0 {
		t.Fatalf("area after clear() = %q caret %d", area.Text.Get(), area.Caret)
	}
	if search := tr.ids["search"].(*SearchBar); search.Text.Get() != "" || search.Caret != 0 {
		t.Fatalf("search after clear() = %q caret %d", search.Text.Get(), search.Caret)
	}
	if len(errs) != 0 {
		t.Fatalf("%v", errs)
	}
}

// TestExpandDrivesTheExpandedProp: `id.expand()` flips the state and
// `id.expand(true)` sets it, which is the value a design reads back as

// TestLoopIndexIsAValue: `for i, row := range store.Test.rows` gives i Go's index,

// TestColorPickerBridgeOK: a design's onOK/onCancel reach the picker's own
// events, which is how a dialog applies the picked colour.
func TestColorPickerBridgeOK(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test {
		onColor func(value string)
		onCancel func(value string)
	}
	Window {
		ColorPicker {
			id:       picker
			onOK:     store.Test.onColor
			onCancel: store.Test.onCancel
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	var ok, cancel string
	if err := tr.SetStoreHandler("Test.onColor", func(v string) { ok = v }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("Test.onCancel", func(v string) { cancel = v }); err != nil {
		t.Fatal(err)
	}
	cp := tr.ids["picker"].(*ColorPicker)
	cp.OK.Emit("#123456")
	cp.Cancel.Emit("#654321")
	if ok != "#123456" || cancel != "#654321" {
		t.Fatalf("ok=%q cancel=%q", ok, cancel)
	}
}

// TestWindowControlsFromDesign checks that an event can call the window
