package tree

import (
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
)

// TestDateRangePick: the first pick opens the range, the second closes it in
// order, and a pick after a complete range starts a new one.
func TestDateRangePick(t *testing.T) {
	f, diag := syntax.ParseNamed([]byte(`Window {
	Column {
		DateRangePicker { id: range width: 328 height: 480 }
	}
}`), "Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr, err := Build(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("range")
	if !ok {
		t.Fatal("no range picker")
	}
	dr := n.(*DateRangePicker)
	var got [][2]string
	dr.OnRange(func(start, end string) { got = append(got, [2]string{start, end}) })

	dr.Pick("2026-11-10")
	if dr.Start.Get() != "2026-11-10" || dr.End.Get() != "" {
		t.Fatalf("first pick = %q %q", dr.Start.Get(), dr.End.Get())
	}
	dr.Pick("2026-11-05")
	if dr.Start.Get() != "2026-11-05" || dr.End.Get() != "2026-11-10" {
		t.Fatalf("swapped range = %q %q", dr.Start.Get(), dr.End.Get())
	}
	dr.Pick("2026-11-20")
	if dr.Start.Get() != "2026-11-20" || dr.End.Get() != "" {
		t.Fatalf("new range = %q %q", dr.Start.Get(), dr.End.Get())
	}
	dr.Pick("2026-11-20")
	if dr.Start.Get() != "2026-11-20" || dr.End.Get() != "2026-11-20" {
		t.Fatalf("one-day range = %q %q", dr.Start.Get(), dr.End.Get())
	}
	if len(got) != 4 || got[1] != [2]string{"2026-11-05", "2026-11-10"} {
		t.Fatalf("events = %v", got)
	}
}
