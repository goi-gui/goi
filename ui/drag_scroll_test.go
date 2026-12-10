package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

const dragScrollUI = `Window {
	Flex {
		id:        list
		direction: column
		width:     180
		height:    100
		scroll:    true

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

		Draggable { data: "b" width: 180 height: 40 }
		Draggable { data: "c" width: 180 height: 40 }
		Draggable { data: "d" width: 180 height: 40 }
		Draggable { data: "e" width: 180 height: 40 }
	}
}`

func TestDragAutoScrollsNearTheEdge(t *testing.T) {
	_, win, in := inputFixture(t, dragScrollUI, 300, 300)
	list := MustByID[*Flex](win, "list")
	h := MustByID[*GestureDetector](win, "h")
	hr := absoluteRect(h)
	lr := absoluteRect(list)
	in.MouseDown(hr.X+5, hr.Y+5, 0, false)
	in.MouseMove(lr.X+10, lr.Y+lr.H-5)
	if !in.dragActive {
		t.Fatal("drag did not start")
	}
	if !in.dragAutoScroll(0.1) {
		t.Fatal("auto-scroll reported no movement")
	}
	if off := list.Base().ScrollOffsetFor(tree.AxisY); off <= 0 {
		t.Fatalf("scroll offset = %v, want positive", off)
	}
}
