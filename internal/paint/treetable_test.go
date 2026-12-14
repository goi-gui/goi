package paint

import (
	"strings"
	"testing"
)

func TestTreeTablePaint(t *testing.T) {
	l := list(t, `Window {
		TreeTable {
			width:      420
			selectable: single
			selectedRow: 0
			striped:    true
			TableColumn { label: "Name" width: 200 }
			TableColumn { label: "Kind" width: 220 }
			TableRow {
				expanded: true
				TableCell { value: "Root" Text { text: "Root" } }
				TableCell { value: "Folder" Text { text: "Folder" } }
				TableRow {
					TableCell { value: "VisibleChild" Text { text: "VisibleChild" } }
					TableCell { value: "File" Text { text: "File" } }
				}
			}
			TableRow {
				expanded: false
				TableCell { value: "Other" Text { text: "Other" } }
				TableCell { value: "Folder" Text { text: "Folder" } }
				TableRow {
					TableCell { value: "HiddenLeaf" Text { text: "HiddenLeaf" } }
					TableCell { value: "File" Text { text: "File" } }
				}
			}
		}
	}`, 500, 400)
	var texts, icons []string
	for _, op := range l.Ops {
		if op.Kind != Text {
			continue
		}
		if op.Icon {
			icons = append(icons, op.Text)
		} else {
			texts = append(texts, op.Text)
		}
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"Name", "Kind", "Root", "VisibleChild", "Other"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("text %q missing from %v", want, texts)
		}
	}
	if strings.Contains(joined, "HiddenLeaf") {
		t.Fatalf("collapsed child painted in %v", texts)
	}
	iconJoined := strings.Join(icons, "|")
	if !strings.Contains(iconJoined, "expand_more") || !strings.Contains(iconJoined, "chevron_right") {
		t.Fatalf("chevron icons = %v, want expand_more and chevron_right", icons)
	}
}
