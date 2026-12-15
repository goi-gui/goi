package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/tree"
)

func findA11y(nodes []AccessibilityNode, pred func(AccessibilityNode) bool) *AccessibilityNode {
	for i := range nodes {
		if pred(nodes[i]) {
			return &nodes[i]
		}
	}
	return nil
}

func TestAccessibilityNewP2Components(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		padding: 10
		gap: 8
		Stepper {
			id: steps
			semanticsLabel: "Checkout"
			active: 1
			Step { label: "Cart" }
			Step { label: "Pay" }
		}
		Timeline {
			TimelineItem { time: "10:00" label: "Created" supporting: "By Ada" }
		}
		TransferList {
			id: t
			semanticsLabel: "Permissions"
			options: ["Read", "Write"]
			selectedIndices: [1]
		}
		TreeTable {
			id: tt
			selectable: single
			TableColumn { label: "Name" width: 180 }
			TableRow {
				id: row
				expanded: true
				TableCell { value: "Root" Text { text: "Root" } }
			}
		}
		LineChart { id: chart width: 240 height: 120 semanticsLabel: "Revenue" }
		Shader { id: sh width: 120 height: 80 semanticsLabel: "Glow" }
		CameraView { id: cam width: 120 height: 80 active: false }
		Button { label: "Print report" width: 140 height: 40 }
	}
}`, 420, 760)
	chart := MustByID[*LineChart](win, "chart").ChartCore()
	chart.SetData(tree.ChartData{
		Categories: []string{"Jan", "Feb", "Mar"},
		Series:     []tree.Series{{Label: "2026", Values: []float64{1, 2, 3}}},
	})
	sh := MustByID[*Shader](win, "sh")
	sh.SetError("compile failed")
	cam := MustByID[*CameraView](win, "cam")
	cam.State = "streaming"
	nodes := AccessibilityTree(win)

	stepper := a11yFind(nodes, "Checkout")
	if stepper == nil || stepper.Role != "list" {
		t.Errorf("stepper = %+v", stepper)
	}
	step := a11yFind(nodes, "Pay")
	if step == nil || step.Role != "listitem" || !step.Selected || step.Value != "2 of 2" {
		t.Errorf("step Pay = %+v", step)
	}
	created := a11yFind(nodes, "Created")
	if created == nil || created.Role != "listitem" || created.Value != "10:00" {
		t.Errorf("timeline item = %+v", created)
	}
	transfer := a11yFind(nodes, "Permissions")
	if transfer == nil || transfer.Role != "listbox" || transfer.Value == "" {
		t.Errorf("transfer list = %+v", transfer)
	}
	cell := findA11y(nodes, func(n AccessibilityNode) bool { return n.Role == "cell" && n.Value == "Root" })
	if cell == nil {
		var cells []AccessibilityNode
		for _, n := range nodes {
			if n.Role == "cell" || n.Role == "row" {
				cells = append(cells, n)
			}
		}
		t.Errorf("tree table root cell missing; found %+v", cells)
	}
	chartNode := a11yFind(nodes, "Revenue")
	if chartNode == nil || chartNode.Role != "image" || chartNode.Value != "3 categories, 1 series" {
		t.Errorf("chart = %+v", chartNode)
	}
	shader := a11yFind(nodes, "Glow")
	if shader == nil || shader.Role != "image" || shader.Hint == "" {
		t.Errorf("shader = %+v", shader)
	}
	camera := a11yFind(nodes, "Camera preview")
	if camera == nil || camera.Role != "image" || camera.Value != "streaming" {
		t.Errorf("camera = %+v", camera)
	}
	btn := a11yFind(nodes, "Print report")
	if btn == nil || btn.Role != "button" {
		t.Errorf("print button = %+v", btn)
	}
	// Keyboard path for the transfer list stays accessible: focus it and move a
	// row to the target with Enter, then role/value update.
	box := absoluteRect(MustByID[*TransferList](win, "t"))
	clickAt(in, box.X+30, box.Y+50)
	in.key(tree.KeyDown, tree.Mods{})
	in.key(tree.KeyEnter, tree.Mods{})
	nodes = AccessibilityTree(win)
	transfer = a11yFind(nodes, "Permissions")
	if transfer == nil || transfer.Value == "" {
		t.Errorf("transfer list after keyboard = %+v", transfer)
	}
}
