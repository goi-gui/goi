package ui

import "testing"

const dragMoveUI = `store App {
	move func(from int, to int)
}

Window {
	Flex {
		id:        list
		direction: column
		gap:       8
		width:     180
		height:    200
		onMove:    store.App.move

		Draggable {
			id:     a
			data:   "a"
			width:  180
			height: 40

			Row {
				GestureDetector {
					id:         h
					dragHandle: true
					width:      24
					height:     24
				}
			}
		}

		Draggable {
			id:     b
			data:   "b"
			width:  180
			height: 40
		}
	}
}`

func TestMoveEventReceivesIndexes(t *testing.T) {
	_, win, in := inputFixture(t, dragMoveUI, 300, 300)
	store := win.Store("App")
	var got []ReorderEvent
	if err := store.SetHandler("move", func(from, to int) {
		got = append(got, ReorderEvent{From: from, To: to})
	}); err != nil {
		t.Fatal(err)
	}

	h := MustByID[*GestureDetector](win, "h")
	b := MustByID[*Draggable](win, "b")
	hr := absoluteRect(h)
	br := absoluteRect(b)
	in.MouseDown(hr.X+5, hr.Y+5, 0, false)
	in.MouseMove(br.X+10, br.Y+br.H/2+2)
	in.MouseUp(br.X+10, br.Y+br.H/2+2, 0)
	if len(got) == 0 || got[len(got)-1].From != 0 || got[len(got)-1].To != 1 {
		t.Fatalf("moves = %+v, want 0 -> 1", got)
	}
}
