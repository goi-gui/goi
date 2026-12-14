package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/paint"
)

// rangeCell returns the window point at the centre of a day in the shown month.
func rangeCell(t *testing.T, dr *DateRangePicker, day int) (float64, float64) {
	t.Helper()
	d := paint.DateLayoutOf(absoluteRect(dr.Node()), dr.Start.Get(), dr.PickerMonth)
	col := (day - 1 + d.First) % 7
	row := (day - 1 + d.First) / 7
	return d.Grid.X + float64(col)*d.Cell + d.Cell/2,
		d.Grid.Y + float64(row)*d.CellH + d.CellH/2
}

// TestDateRangeClicks: a day click closes the range, an earlier day swaps the
// two, the arrows move the month and leave the values alone.
func TestDateRangeClicks(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		DateRangePicker {
			id:    range
			label: "Trip dates"
			start: "2026-11-10"
			width: 328
			height: 480
		}
	}
}`, 400, 600)
	dr := MustByID[*DateRangePicker](win, "range")
	x, y := rangeCell(t, dr, 5)
	clickAt(in, x, y)
	if dr.Start.Get() != "2026-11-05" || dr.End.Get() != "2026-11-10" {
		t.Fatalf("range = %q %q", dr.Start.Get(), dr.End.Get())
	}

	d := paint.DateLayoutOf(absoluteRect(dr.Node()), dr.Start.Get(), dr.PickerMonth)
	clickAt(in, d.Prev.X+d.Prev.W/2, d.Prev.Y+d.Prev.H/2)
	if dr.PickerMonth != d.Month-1 {
		t.Fatalf("picker month = %d, want %d", dr.PickerMonth, d.Month-1)
	}
	if dr.Start.Get() != "2026-11-05" || dr.End.Get() != "2026-11-10" {
		t.Fatalf("month arrow changed the range: %q %q", dr.Start.Get(), dr.End.Get())
	}
}
