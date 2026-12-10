package ui

import "testing"

const dragEventsUI = `store App {
	starts   int
	ends     int
	file     string
	start    func()
	end      func()
	dropFile func(path string, index int)
}

Window {
	Column {
		Flex {
			id:        list
			direction: column
			gap:       8
			width:     180
			height:    200

			Draggable {
				id:          a
				data:        "a"
				width:       180
				height:      40
				onDragStart: store.App.start
				onDragEnd:   store.App.end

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
				id:   b
				data: "b"
				width:  180
				height: 40
			}
		}

		DropTarget {
			id:         drop
			accepts:    files
			width:      180
			height:     80
			onDropFile: store.App.dropFile

			Row {
				Text { text: "drop" }
			}
		}
	}
}`

func TestDragStartEndAndFileDropEvents(t *testing.T) {
	_, win, in := inputFixture(t, dragEventsUI, 300, 400)
	store := win.Store("App")
	starts, ends := 0, 0
	var files []string
	if err := store.SetHandler("start", func() { starts++ }); err != nil {
		t.Fatal(err)
	}
	if err := store.SetHandler("end", func() { ends++ }); err != nil {
		t.Fatal(err)
	}
	if err := store.SetHandler("dropFile", func(path string, index int) { files = append(files, path) }); err != nil {
		t.Fatal(err)
	}

	b := MustByID[*Draggable](win, "b")
	h := MustByID[*GestureDetector](win, "h")
	hr := absoluteRect(h)
	br := absoluteRect(b)
	in.MouseDown(hr.X+5, hr.Y+5, 0, false)
	in.MouseMove(br.X+10, br.Y+br.H/2+2)
	in.MouseUp(br.X+10, br.Y+br.H/2+2, 0)
	if starts != 1 || ends != 1 {
		t.Fatalf("starts=%d ends=%d, want 1 each", starts, ends)
	}

	drop := MustByID[*DropTarget](win, "drop")
	dr := absoluteRect(drop)
	in.DropBegin()
	in.DropPosition(dr.X+10, dr.Y+10)
	in.DropFile("/tmp/a.txt")
	in.DropComplete()
	if len(files) != 1 || files[0] != "/tmp/a.txt" {
		t.Fatalf("files = %v", files)
	}
}

func TestDropFileFallsBackToWindow(t *testing.T) {
	_, win, in := inputFixture(t, `Window { Column { id: body width: 200 height: 200 } }`, 300, 300)
	var got []string
	win.OnDropFile(func(e DropFileEvent) { got = append(got, e.Path) })
	in.DropBegin()
	in.DropPosition(20, 20)
	in.DropFile("/tmp/b.txt")
	in.DropComplete()
	if len(got) != 1 || got[0] != "/tmp/b.txt" {
		t.Fatalf("global drops = %v", got)
	}
}
