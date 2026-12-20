package tree

import "testing"

type paletteRow struct {
	title string
}

// TestPaletteDesignCommandsBecomeCommands: Command children turn into palette
// items, their ids leave the tree and missing ids work, and their cells resolve
// as expressions even after a list rebuild prunes detached nodes.
func TestPaletteDesignCommandsBecomeCommands(t *testing.T) {
	src := `store App {
	title  string
	rows   []paletteRow
	onPick func()
}
type paletteRow struct { title string }
Window {
	Column {
		for _, r := range store.App.rows {
			Text { text: r.title }
		}
	}
	CommandPalette {
		id: palette
		Command {
			id:       settings
			label:    store.App.title
			detail:   "Change preferences"
			icon:     settings
			shortcut: "Ctrl+,"
			keywords: "prefs"
			run:      store.App.onPick
		}
		Command {
			label: "Home"
			run:   func() {}
		}
	}
}`
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, ok := tr.ByID("palette")
	if !ok {
		t.Fatal("no palette")
	}
	p := n.(*CommandPalette)
	if p.CommandCount() != 2 {
		t.Fatalf("commands = %d, want 2", p.CommandCount())
	}
	if got := p.Kids(); len(got) != 0 {
		t.Fatalf("palette kept %d child node(s)", len(got))
	}
	if _, ok := tr.ByID("settings"); ok {
		t.Fatal("a Command id is still registered after it became data")
	}
	second, _ := p.CommandAt(1)
	if second.ID != "" || second.Label != "Home" || second.Run == nil {
		t.Fatalf("second command = %+v", second)
	}

	// A store list rebuild prunes detached nodes, but the retained Command
	// cells still resolve and reach the palette's copy.
	tr.SetStoreData("App", "rows", []paletteRow{{title: "one"}})
	tr.SetStoreData("App", "title", "Open settings")
	tr.ApplyExpressions()
	first, _ := p.CommandAt(0)
	if first.Label != "Open settings" || first.Detail != "Change preferences" ||
		first.Icon != "settings" || first.Shortcut != "Ctrl+," || first.Keywords != "prefs" {
		t.Fatalf("first command = %+v", first)
	}
	if first.ID != "settings" {
		t.Fatalf("first command id = %q", first.ID)
	}

	tr.SetStoreData("App", "rows", []paletteRow{{title: "two"}})
	tr.SetStoreData("App", "title", "Settings updated")
	tr.ApplyExpressions()
	first, _ = p.CommandAt(0)
	if first.Label != "Settings updated" {
		t.Fatalf("label after prune = %q", first.Label)
	}

	p.Text.Set("prefs")
	if got := p.Filtered(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("filtered by keywords = %v, want [0]", got)
	}

	picked := 0
	if err := tr.SetStoreHandler("App.onPick", func() { picked++ }); err != nil {
		t.Fatal(err)
	}
	first.Run()
	if picked != 1 {
		t.Fatalf("picked = %d, want 1", picked)
	}
}

// TestPaletteFuzzyFilter: words match as ordered subsequences across all
// fields, ranking compact and word-start matches ahead while ties keep
// registration order.
func TestPaletteFuzzyFilter(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	CommandPalette { id: palette }
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("palette")
	p := n.(*CommandPalette)
	p.SetCommands(
		Command{ID: "home", Label: "Go home"},
		Command{ID: "theme", Label: "Toggle theme"},
		Command{ID: "open", Label: "Open settings", Detail: "Change preferences", Keywords: "prefs"},
	)

	p.Text.Set("opst")
	if got := p.Filtered(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("opst = %v, want [2]", got)
	}
	p.Text.Set("gh")
	if got := p.Filtered(); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("gh = %v, want [0 1]", got)
	}
	p.Text.Set("go hm")
	if got := p.Filtered(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("go hm = %v, want [0]", got)
	}
	p.Text.Set("prefs")
	if got := p.Filtered(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("prefs = %v, want [2]", got)
	}
	p.Text.Set("zzz")
	if got := p.Filtered(); len(got) != 0 {
		t.Fatalf("zzz = %v, want none", got)
	}
}

// TestPaletteDesignCommandsAndGoCommands: AddCommands appends after the design
// commands, and SetCommands replaces the whole list, design commands included.
func TestPaletteDesignCommandsAndGoCommands(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	CommandPalette {
		id: palette
		Command { id: design label: "Design" }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("palette")
	p := n.(*CommandPalette)
	picked := ""
	p.AddCommands(Command{ID: "go", Label: "From Go", Run: func() { picked = "go" }})
	if p.CommandCount() != 2 {
		t.Fatalf("commands after AddCommands = %d, want 2", p.CommandCount())
	}
	first, _ := p.CommandAt(0)
	second, _ := p.CommandAt(1)
	if first.ID != "design" || second.ID != "go" {
		t.Fatalf("order = %q, %q", first.ID, second.ID)
	}
	second.Run()
	if picked != "go" {
		t.Fatalf("picked = %q, want go", picked)
	}

	p.SetCommands(Command{ID: "only", Label: "Replacement"})
	tr.ApplyExpressions()
	if p.CommandCount() != 1 {
		t.Fatalf("commands after SetCommands = %d, want 1", p.CommandCount())
	}
	only, _ := p.CommandAt(0)
	if only.ID != "only" || only.Label != "Replacement" {
		t.Fatalf("replacement = %+v", only)
	}
}
