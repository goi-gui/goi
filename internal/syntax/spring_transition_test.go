package syntax

import "testing"

func TestParseSpringTiming(t *testing.T) {
	f, diag := Parse([]byte(`Window {
	Rectangle { width: 10 transition: width 400ms spring }
}`))
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr, ok := f.Root.Children()[0].Prop("transition").Value.(*Transition)
	if !ok || len(tr.Entries) != 1 || tr.Entries[0].Timing != "spring" {
		t.Fatalf("transition = %#v", f.Root.Children()[0].Prop("transition").Value)
	}
}
