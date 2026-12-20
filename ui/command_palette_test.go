package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/tree"
)

// TestParseShortcut: specs parse modifiers and keys, reject plain keys and
// unknown names, and match the platform's primary modifier through Mod.
func TestParseShortcut(t *testing.T) {
	b, err := parseShortcut("Mod+Shift+K")
	if err != nil {
		t.Fatal(err)
	}
	if !b.matches(tree.KeyK, Mods{Ctrl: true, Shift: true}) {
		t.Fatal("Mod+Shift+K did not match Ctrl+Shift+K")
	}
	if b.matches(tree.KeyK, Mods{Ctrl: true}) {
		t.Fatal("Mod+Shift+K matched without Shift")
	}
	if !b.matches(tree.KeyK, Mods{Super: true, Shift: true}) {
		t.Fatal("Mod did not accept Super as the primary modifier")
	}
	c, err := parseShortcut("Ctrl+Alt+Left")
	if err != nil {
		t.Fatal(err)
	}
	if !c.matches(tree.KeyLeft, Mods{Ctrl: true, Alt: true}) {
		t.Fatal("Ctrl+Alt+Left did not match")
	}
	if c.matches(tree.KeyLeft, Mods{Super: true, Alt: true}) {
		t.Fatal("Ctrl+Alt+Left matched Super")
	}
	for _, bad := range []string{"", "K", "Shift+K", "Mod+Nope", "Mod+K+J", "Mod+"} {
		if _, err := parseShortcut(bad); err == nil {
			t.Errorf("parseShortcut(%q) succeeded", bad)
		}
	}
}

// TestBindShortcutConsumesAndReplaces: a registered shortcut fires before a
// focused field sees the key, replacing it changes the handler, and Bind
// drops the old table.
func TestBindShortcutConsumesAndReplaces(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Column {
		padding: 10
		TextField { id: field width: 240 height: 40 }
	}
}`, 400, 300)
	field := MustByID[*TextField](win, "field")
	fr := absoluteRect(field)
	clickAt(in, fr.X+fr.W/2, fr.Y+fr.H/2)

	var first, second int
	if err := win.BindShortcut("Mod+K", func() { first++ }); err != nil {
		t.Fatal(err)
	}
	in.key(tree.KeyK, Mods{Ctrl: true})
	if first != 1 {
		t.Fatalf("first = %d, want 1", first)
	}
	if field.Text.Get() != "" {
		t.Fatalf("the field took the consumed shortcut: %q", field.Text.Get())
	}
	if err := win.BindShortcut("Mod+K", func() { second++ }); err != nil {
		t.Fatal(err)
	}
	in.key(tree.KeyK, Mods{Ctrl: true})
	if first != 1 || second != 1 {
		t.Fatalf("replacement: first=%d second=%d", first, second)
	}
	if err := win.BindShortcut("Mod+K", nil); err != nil {
		t.Fatal(err)
	}
	in.key(tree.KeyK, Mods{Ctrl: true})
	if second != 1 {
		t.Fatalf("removed shortcut still fired: second=%d", second)
	}
	if err := win.BindShortcut("Mod+K", func() { first++ }); err != nil {
		t.Fatal(err)
	}
	if err := win.Bind(nil); err != nil {
		t.Fatal(err)
	}
	in.key(tree.KeyK, Mods{Ctrl: true})
	if first != 1 {
		t.Fatalf("Bind kept an old shortcut: first=%d", first)
	}
}

// paletteFixture builds a window with a palette and three commands.
func paletteFixture(t *testing.T) (*interactor, *Window, *CommandPalette, *int) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Column {
		padding: 10
		TextField { id: field width: 240 height: 40 }
	}
	CommandPalette { id: palette placeholder: "Search commands…" }
}`, 600, 480)
	p := MustByID[*CommandPalette](win, "palette")
	ran := 0
	p.SetCommands(
		Command{ID: "settings", Label: "Open settings", Detail: "Change preferences", Icon: "settings", Shortcut: "Ctrl+,", Keywords: "prefs", Run: func() { ran = 1 }},
		Command{ID: "theme", Label: "Toggle theme", Icon: "contrast", Run: func() { ran = 2 }},
		Command{ID: "home", Label: "Go home", Detail: "Start screen", Run: func() { ran = 3 }},
	)
	return in, win, p, &ran
}

// TestPaletteShortcutFilterAndRun: Mod+K opens the palette, typing narrows
// the list, arrows move the highlight and Enter runs the active command.
func TestPaletteShortcutFilterAndRun(t *testing.T) {
	in, win, p, ran := paletteFixture(t)
	if err := win.BindShortcut("Mod+K", p.Toggle); err != nil {
		t.Fatal(err)
	}
	in.key(tree.KeyK, Mods{Ctrl: true})
	if !p.IsOpen() {
		t.Fatal("the shortcut did not open the palette")
	}
	if in.kbd == nil || in.kbd.Kind() != "CommandPalette" {
		t.Fatalf("keyboard focus = %v, want the palette", in.kbd)
	}
	if got := len(p.Filtered()); got != 3 {
		t.Fatalf("unfiltered = %d, want 3", got)
	}
	for _, r := range "the" {
		in.Char(r)
	}
	if got := len(p.Filtered()); got != 1 {
		t.Fatalf("filter the = %d, want 1", got)
	}
	in.key(KeyEnter, Mods{})
	if *ran != 2 {
		t.Fatalf("ran = %d, want 2 (Toggle theme)", *ran)
	}
	if p.IsOpen() {
		t.Fatal("Enter left the palette open")
	}
	if in.kbd != nil || in.focus != nil {
		t.Fatalf("closing left focus behind: kbd=%v focus=%v", in.kbd, in.focus)
	}
	in.key(tree.KeyK, Mods{Ctrl: true})
	if !p.IsOpen() || p.Text.Get() != "" || p.Active != 0 {
		t.Fatalf("reopen: open=%v query=%q active=%d", p.IsOpen(), p.Text.Get(), p.Active)
	}
}

// TestPaletteClickAndScrim: clicking a row runs it and closes the palette;
// clicking the scrim closes it without running anything; Escape closes it.
func TestPaletteClickAndScrim(t *testing.T) {
	in, _, p, ran := paletteFixture(t)
	p.Open()
	lay := paint.CommandLayoutOf(600, 480, 3)
	row := lay.Row(1)
	clickAt(in, row.X+row.W/2, row.Y+row.H/2)
	if *ran != 2 {
		t.Fatalf("row click ran = %d, want 2", *ran)
	}
	if p.IsOpen() {
		t.Fatal("row click left the palette open")
	}

	p.Open()
	clickAt(in, 4, 4)
	if p.IsOpen() {
		t.Fatal("a scrim click did not close the palette")
	}
	if *ran != 2 {
		t.Fatalf("scrim click ran a command: %d", *ran)
	}

	p.Open()
	in.key(KeyEscape, Mods{})
	if p.IsOpen() {
		t.Fatal("Escape did not close the palette")
	}
}

// TestPaletteQueryResetsHighlight: typing after moving the highlight returns
// it to the first match, and an empty filter shows the empty state without
// running anything on Enter.
func TestPaletteQueryResetsHighlight(t *testing.T) {
	in, _, p, ran := paletteFixture(t)
	p.Open()
	in.key(KeyDown, Mods{})
	if p.Active != 1 {
		t.Fatalf("active = %d, want 1", p.Active)
	}
	for _, r := range "hom" {
		in.Char(r)
	}
	matches := p.Filtered()
	if p.Active != 0 || len(matches) != 1 {
		t.Fatalf("after narrowing: active=%d matches=%d", p.Active, len(matches))
	}
	in.key(KeyEnter, Mods{})
	if *ran != 3 {
		t.Fatalf("ran = %d, want 3 (Go home)", *ran)
	}
	p.Open()
	p.Text.Set("zzz")
	in.key(KeyEnter, Mods{})
	if *ran != 3 {
		t.Fatalf("empty filter ran a command: %d", *ran)
	}
	if p.IsOpen() {
		t.Fatal("Enter on an empty filter left the palette open")
	}
}

// TestMenuPaletteCommandProps: the placeholder and open property are readable
// from the design and Go, and a closed palette is not a semantic node.
func TestCommandPalettePropsAndSemantics(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	CommandPalette { id: palette placeholder: "Find" }
}`, 400, 300)
	p := MustByID[*CommandPalette](win, "palette")
	if p.Placeholder.Get() != "Find" {
		t.Fatal("placeholder not read")
	}
	if _, ok := p.Base().Semantic(); ok {
		t.Fatal("a closed palette is a semantic node")
	}
	p.Open()
	s, ok := p.Base().Semantic()
	if !ok || s.Role != "dialog" || !s.Editable || !s.Expanded {
		t.Fatalf("open palette semantic = %+v, ok=%v", s, ok)
	}
	_ = in
}

// TestPaletteDesignCommandsRun: Command children written in the design become
// the palette's rows, an id is optional, and Enter runs the inline handler or
// the store handler the row names.
func TestPaletteDesignCommandsRun(t *testing.T) {
	_, win, in := inputFixture(t, `store S {
	onHome func()
	onPick func(id string)
}
Window {
	CommandPalette {
		id: palette
		Command {
			id:    home
			label: "Home"
			run:   store.S.onHome
		}
		Command {
			label:    "Open settings"
			detail:   "Change preferences"
			keywords: "prefs"
			run:      func() { store.S.onPick("settings") }
		}
	}
}`, 600, 480)
	p := MustByID[*CommandPalette](win, "palette")
	if p.CommandCount() != 2 {
		t.Fatalf("commands = %d, want 2", p.CommandCount())
	}
	home := 0
	var picked []string
	if err := win.Store("S").SetHandler("onHome", func() { home++ }); err != nil {
		t.Fatal(err)
	}
	if err := win.Store("S").SetHandler("onPick", func(id string) { picked = append(picked, id) }); err != nil {
		t.Fatal(err)
	}

	p.Open()
	for _, r := range "settings" {
		in.Char(r)
	}
	in.key(KeyEnter, Mods{})
	if len(picked) != 1 || picked[0] != "settings" || home != 0 {
		t.Fatalf("settings run: picked=%v home=%d", picked, home)
	}
	if p.IsOpen() {
		t.Fatal("Enter left the palette open")
	}

	p.Open()
	for _, r := range "home" {
		in.Char(r)
	}
	in.key(KeyEnter, Mods{})
	if home != 1 {
		t.Fatalf("home handler ran %d times, want 1", home)
	}
}

// TestClosedPaletteDoesNotTakePointer: a palette placed over the page is
// invisible while closed, so the control underneath keeps its press.
func TestClosedPaletteDoesNotTakePointer(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	Stack {
		width:  100%
		height: 100%
		Button { id: open label: "Open" width: 120 height: 40 }
		CommandPalette { id: palette }
	}
}`, 600, 480)
	btn := MustByID[*Button](win, "open")
	b := absoluteRect(btn)
	if hit := in.hit(b.X+b.W/2, b.Y+b.H/2); hit != btn.Base().Node() {
		t.Fatalf("closed palette hit = %v, want the button", hit)
	}
	MustByID[*CommandPalette](win, "palette").Open()
	if hit := in.hit(b.X+b.W/2, b.Y+b.H/2); hit == nil || hit.Kind() != "CommandPalette" {
		t.Fatalf("open palette hit = %v, want the palette", hit)
	}
}
