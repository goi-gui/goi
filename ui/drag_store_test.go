package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
)

type dragRow struct {
	ID   int    `goi:"id"`
	Name string `goi:"name"`
}

const dragStoreUI = `store App {
	rows []dragrow
}

type dragrow struct {
	id   int
	name string
}

Window {
	Flex {
		id:        list
		direction: column
		gap:       8
		padding:   10

		for _, r := range store.App.rows {
			Draggable {
				key:    r.id
				data:   formatf("%d", r.id)
				flip:   80ms
				width:  200
				height: 40

				Row {
					GestureDetector {
						id:         h
						dragHandle: true
						width:      24
						height:     24
					}
					Text { text: r.name }
				}
			}
		}
	}
}`

func TestDragReorderUpdatesStore(t *testing.T) {
	_, win, in := inputFixture(t, dragStoreUI, 400, 300)
	store := win.Store("App")
	rows := []dragRow{{1, "a"}, {2, "b"}, {3, "c"}}
	store.SetData("rows", rows)
	layout.New(textMeasurer{}).Layout(win.tree.Root, 400, 300)

	list := MustByID[*Flex](win, "list")
	var nodes []*Draggable
	OnEachStore[*Draggable](store, "rows", func(d *Draggable, r dragRow) {
		nodes = append(nodes, d)
	})
	if len(nodes) != 3 {
		t.Fatalf("rows = %d, want 3", len(nodes))
	}

	list.OnMove(func(e ReorderEvent) {
		rows = moveDragRows(rows, e.From, e.To)
		store.SetData("rows", rows)
	})

	handle, err := Descendant[*GestureDetector](nodes[0], "h")
	if err != nil {
		t.Fatal(err)
	}
	h := absoluteRect(handle)
	br := absoluteRect(nodes[1])
	in.MouseDown(h.X+5, h.Y+5, 0, false)
	in.MouseMove(br.X+10, br.Y+br.H/2+2)
	in.MouseUp(br.X+10, br.Y+br.H/2+2, 0)

	if len(rows) != 3 || rows[0].ID != 2 || rows[1].ID != 1 || rows[2].ID != 3 {
		t.Fatalf("rows = %+v, want b,a,c", rows)
	}
}

func moveDragRows(rows []dragRow, from, to int) []dragRow {
	if from == to || from < 0 || from >= len(rows) {
		return rows
	}
	if to < 0 {
		to = 0
	}
	if to > len(rows)-1 {
		to = len(rows) - 1
	}
	p := rows[from]
	rows = append(rows[:from], rows[from+1:]...)
	rows = append(rows[:to], append([]dragRow{p}, rows[to:]...)...)
	return rows
}
