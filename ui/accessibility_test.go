package ui

import (
	"encoding/json"
	"testing"
)

// a11yFind returns the node with a label.
func a11yFind(nodes []AccessibilityNode, label string) *AccessibilityNode {
	for i := range nodes {
		if nodes[i].Label == label {
			return &nodes[i]
		}
	}
	return nil
}

// TestAccessibilityTree: the common controls expose a role, name, value and
// state, a name can be overridden, and a hidden node stays out.
func TestAccessibilityTree(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Button { id: b label: "Save" }
		TextField { id: f label: "Name" text: "Ada" }
		Checkbox { id: c label: "Subscribe" checked: true }
		Select {
			id:      s
			label:   "Country"
			options: ["Türkiye", "Almanya"]
			selectedIndex: 0
		}
		Slider { id: sl min: 0 max: 10 value: 4 }
		Card {
			id: card
			semanticsLabel: "Group"
			Text { text: "Inside" }
		}
		Rectangle {
			width: 20 height: 20
			semanticsLabel: "Swatch"
			semanticsRole: "button"
		}
		Text { text: "Hidden" semanticsHidden: true }
		Card {
			semanticsHidden: true
			Text { text: "Hidden child" }
		}
	}
}`, 320, 600)
	nodes := AccessibilityTree(win)
	if len(nodes) == 0 {
		t.Fatal("empty accessibility tree")
	}

	save := a11yFind(nodes, "Save")
	if save == nil || save.Role != "button" || !save.Clickable {
		t.Fatalf("button = %+v", save)
	}
	box := absoluteRect(win.MustByID[*Button]("b"))
	if save.Bounds != box {
		t.Fatalf("button bounds = %+v, want %+v", save.Bounds, box)
	}

	name := a11yFind(nodes, "Name")
	if name == nil || name.Role != "textbox" || name.Value != "Ada" || !name.Editable {
		t.Fatalf("text field = %+v", name)
	}
	sub := a11yFind(nodes, "Subscribe")
	if sub == nil || sub.Role != "checkbox" || !sub.Checked {
		t.Fatalf("checkbox = %+v", sub)
	}
	country := a11yFind(nodes, "Country")
	if country == nil || country.Role != "combobox" || country.Value != "Türkiye" {
		t.Fatalf("select = %+v", country)
	}
	slider := nodes[0]
	for i := range nodes {
		if nodes[i].Role == "slider" {
			slider = nodes[i]
		}
	}
	if slider.Role != "slider" || slider.Value != "4" {
		t.Fatalf("slider = %+v", slider)
	}
	group := a11yFind(nodes, "Group")
	if group == nil || group.Role != "group" {
		t.Fatalf("card = %+v", group)
	}
	inside := a11yFind(nodes, "Inside")
	if inside == nil || inside.Parent != group.ID {
		t.Fatalf("text inside the card = %+v, want parent %d", inside, group.ID)
	}
	if swatch := a11yFind(nodes, "Swatch"); swatch == nil || swatch.Role != "button" {
		t.Fatalf("custom role = %+v", swatch)
	}
	if a11yFind(nodes, "Hidden") != nil || a11yFind(nodes, "Hidden child") != nil {
		t.Fatal("a hidden node reached the accessibility tree")
	}
	// Ids are stable between snapshots.
	again := AccessibilityTree(win)
	if len(again) != len(nodes) || again[0].ID != nodes[0].ID {
		t.Fatalf("the second snapshot differs: %d vs %d nodes", len(again), len(nodes))
	}
}

// TestAccessibilityHeading: a heading role is passed through from the text
// role, and a label override wins.
func TestAccessibilityHeading(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Text { text: "Title" role: headlineSmall }
		Text { text: "Body" }
		Text { text: "Overridden" semanticsLabel: "The overridden text" }
	}
}`, 320, 200)
	title := a11yFind(AccessibilityTree(win), "Title")
	if title == nil || title.Role != "heading" {
		t.Fatalf("heading = %+v", title)
	}
	body := a11yFind(AccessibilityTree(win), "Body")
	if body == nil || body.Role != "text" {
		t.Fatalf("body = %+v", body)
	}
	if a11yFind(AccessibilityTree(win), "The overridden text") == nil {
		t.Fatal("the label override was ignored")
	}
}

// TestAccessibilityComponentRoles: an accordion and a menu button expose their
// open state, tabs and table parts expose their roles, and a decorative icon
// stays out unless it is named.
func TestAccessibilityComponentRoles(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Accordion {
			width: 200
			label: "Details"
			expanded: true
			Rectangle { height: 10 }
		}
		MenuButton {
			label: "File"
			open: true
			$menu { Menu { MenuItem { label: "New" } } }
		}
		Tabs {
			width: 200
			Tab { label: "One" selected: true }
			Tab { label: "Two" }
		}
		Table {
			width: 200
			TableColumn { label: "Name" }
			TableRow {
				TableCell { Text { text: "Ada" } }
			}
		}
		Icon { icon: "star" }
		Icon { icon: "star" semanticsLabel: "Favourite" }
	}
}`, 320, 700)
	nodes := AccessibilityTree(win)
	details := a11yFind(nodes, "Details")
	if details == nil || details.Role != "button" || !details.Expanded {
		t.Fatalf("accordion = %+v", details)
	}
	file := a11yFind(nodes, "File")
	if file == nil || file.Role != "button" || !file.Expanded {
		t.Fatalf("menu button = %+v", file)
	}
	one := a11yFind(nodes, "One")
	if one == nil || one.Role != "tab" || !one.Selected {
		t.Fatalf("tab = %+v", one)
	}
	for role, label := range map[string]string{
		"table": "", "columnheader": "Name", "row": "", "cell": "",
	} {
		var found *AccessibilityNode
		for i := range nodes {
			if nodes[i].Role == role && (label == "" || nodes[i].Label == label) {
				found = &nodes[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("no %s node", role)
		}
	}
	if a11yFind(nodes, "star") != nil {
		t.Error("a decorative icon reached the accessibility tree")
	}
	if fav := a11yFind(nodes, "Favourite"); fav == nil || fav.Role != "image" {
		t.Fatalf("named icon = %+v", fav)
	}
}

// TestAnnounce: a line queued by the app is spoken once, through the platform
// queue the Android entry drains.
func TestAnnounce(t *testing.T) {
	Announce("Saved")
	if got := TakeAnnouncement(); got != "Saved" {
		t.Fatalf("announcement = %q", got)
	}
	if got := TakeAnnouncement(); got != "" {
		t.Fatalf("the announcement was read twice: %q", got)
	}
}

// TestAccessibilityPassword: an obscured field never puts its value in the
// semantic tree.
func TestAccessibilityPassword(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		TextField { label: "Password" text: "secret" obscureText: true }
	}
}`, 320, 200)
	nodes := AccessibilityTree(win)
	pw := a11yFind(nodes, "Password")
	if pw == nil || pw.Role != "textbox" {
		t.Fatalf("password field = %+v", pw)
	}
	if pw.Value != "" {
		t.Fatalf("the password value leaked: %q", pw.Value)
	}
}

// TestAccessibilitySnapshotJSON: the wire shape carries flat bounds and state
// for the Android provider.
func TestAccessibilitySnapshotJSON(t *testing.T) {
	_, win, _ := inputFixture(t, `Window {
	Column {
		Button { id: b width: 100 height: 40 label: "Save" }
	}
}`, 320, 200)
	refreshA11y(win)
	raw := AccessibilitySnapshot()
	if raw == "" {
		t.Fatal("empty snapshot")
	}
	var nodes []map[string]any
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0]["role"] != "button" || nodes[0]["label"] != "Save" {
		t.Fatalf("snapshot = %v", nodes)
	}
	if nodes[0]["w"] != float64(100) || nodes[0]["clickable"] != true {
		t.Fatalf("button wire = %v", nodes[0])
	}
}
