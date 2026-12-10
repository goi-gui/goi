package ui

import "testing"

const dragUI = `Window {
	Row {
		gap: 20
		padding: 10

		Flex {
			id:        left
			direction: column
			gap:       10

			Draggable {
				id:       a
				data:     "a"
				width:    180
				height:   40

				Row {
					GestureDetector {
						id:         ha
						dragHandle: true
						width:      24
						height:     24
					}
					Text { text: "A" }
				}
			}

			Draggable {
				id:       b
				data:     "b"
				width:    180
				height:   40

				Row {
					GestureDetector {
						id:         hb
						dragHandle: true
						width:      24
						height:     24
					}
					Text { text: "B" }
				}
			}
		}

		Flex {
			id:        right
			direction: column
			width:     180
			height:    200

			Draggable {
				id:       c
				data:     "c"
				width:    180
				height:   40

				Row {
					GestureDetector {
						id:         hc
						dragHandle: true
						width:      24
						height:     24
					}
					Text { text: "C" }
				}
			}
		}
	}
}`

func TestDragReorderSameList(t *testing.T) {
	_, win, in := inputFixture(t, dragUI, 500, 320)

	left := MustByID[*Flex](win, "left")
	var moves []ReorderEvent
	left.OnMove(func(e ReorderEvent) { moves = append(moves, e) })

	a := MustByID[*Draggable](win, "a")
	b := MustByID[*Draggable](win, "b")
	ha := MustByID[*GestureDetector](win, "ha")
	h := absoluteRect(ha)

	in.MouseDown(h.X+5, h.Y+5, 0, false)
	// The reference row is B; dragging A past its midpoint asks for the
	// second slot, which is 0 -> 1 in the direct Draggable children.
	br := absoluteRect(b)
	in.MouseMove(br.X+10, br.Y+br.H/2+2)
	in.MouseUp(br.X+10, br.Y+br.H/2+2, 0)

	if len(moves) == 0 || moves[len(moves)-1].From != 0 || moves[len(moves)-1].To != 1 {
		t.Fatalf("moves = %+v, want 0 -> 1", moves)
	}
	_ = a
}

func TestDragCrossListDropsWithIndex(t *testing.T) {
	_, win, in := inputFixture(t, dragUI, 500, 320)

	right := MustByID[*Flex](win, "right")
	var drops []DragEvent
	right.OnDrop(func(e DragEvent) { drops = append(drops, e) })

	ha := MustByID[*GestureDetector](win, "ha")
	c := MustByID[*Draggable](win, "c")
	h := absoluteRect(ha)
	cr := absoluteRect(c)

	in.MouseDown(h.X+5, h.Y+5, 0, false)
	in.MouseMove(cr.X+10, cr.Y+cr.H/2+2)
	in.MouseUp(cr.X+10, cr.Y+cr.H/2+2, 0)

	if len(drops) != 1 {
		t.Fatalf("drops = %d, want 1", len(drops))
	}
	if drops[0].Data != "a" || drops[0].Index != 1 {
		t.Fatalf("drop = %+v, want data a at index 1", drops[0])
	}
}

func TestDragDoesNotAlsoClick(t *testing.T) {
	_, win, in := inputFixture(t, dragUI, 500, 320)

	a := MustByID[*Draggable](win, "a")
	clicks := 0
	a.OnClick(func(ClickEvent) { clicks++ })

	ha := MustByID[*GestureDetector](win, "ha")
	h := absoluteRect(ha)
	in.MouseDown(h.X+5, h.Y+5, 0, false)
	in.MouseMove(h.X+60, h.Y+60)
	in.MouseUp(h.X+60, h.Y+60, 0)

	if clicks != 0 {
		t.Fatalf("a drag became a click")
	}
}

func TestDragHandleOnlyStartsInsideHandle(t *testing.T) {
	_, win, in := inputFixture(t, dragUI, 500, 320)

	left := MustByID[*Flex](win, "left")
	moves := 0
	left.OnMove(func(ReorderEvent) { moves++ })

	// A press on the card body, outside the marked detector, must not start a
	// drag even though a marked handle exists elsewhere in the Draggable.
	a := MustByID[*Draggable](win, "a")
	b := MustByID[*Draggable](win, "b")
	ar := absoluteRect(a)
	br := absoluteRect(b)
	in.MouseDown(ar.X+ar.W-10, ar.Y+ar.H/2, 0, false)
	in.MouseMove(br.X+10, br.Y+br.H/2+2)
	in.MouseUp(br.X+10, br.Y+br.H/2+2, 0)
	if moves != 0 {
		t.Fatalf("a press outside the handle started a drag")
	}
}
