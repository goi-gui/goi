package tree

import (
	"math"
	"testing"
)

func buildModifier(t *testing.T, src string) *Tree {
	t.Helper()
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	return tr
}

// TestConditionalPicksFirstTrueArm pins the whole point of the modifier: the
// first matching arm wins, later ones are never consulted, and a pass with no
// match puts the property back to the value it had before the modifier.
func TestConditionalPicksFirstTrueArm(t *testing.T) {
	tr := buildModifier(t, `Window {
		Column {
			Text {
				id:   label
				text: conditional { window.width > 500: "wide" window.width > 300: "narrow" }
			}
		}
	}`)
	n, ok := tr.ByID("label")
	if !ok {
		t.Fatal("no label")
	}
	label := n.(*Text)

	read := func(w float64) string {
		tr.SetViewport(w, 600)
		tr.ApplyExpressions()
		return label.Text.Get()
	}
	if got := read(800); got != "wide" {
		t.Fatalf("at 800 text = %q, want the first arm", got)
	}
	if got := read(400); got != "narrow" {
		t.Fatalf("at 400 text = %q, want the second arm", got)
	}
	// Neither arm matches, so the property returns to its own default.
	if got := read(200); got != "" {
		t.Fatalf("at 200 text = %q, want the empty default", got)
	}
}

// TestResponsiveModifierMatchesMap checks that the keyword form is the same
// registration as the old brace map.
func TestResponsiveModifierMatchesMap(t *testing.T) {
	tr := buildModifier(t, `Window {
		Column {
			id:      box
			padding: responsive { base: 8 md: 16 }
		}
	}`)
	box, _ := tr.ByID("box")
	tr.ApplyBreakpoints(1000)
	if got := box.Base().Padding(); got != 16 {
		t.Fatalf("padding = %v, want 16", got)
	}
	tr.ApplyBreakpoints(300)
	if got := box.Base().Padding(); got != 8 {
		t.Fatalf("padding = %v, want the base 8", got)
	}
}

// TestPaddingAxisShorthands covers paddingX/paddingY in a real build: an axis
// sets both of its edges and a single edge still wins, so a design can set a
// vertical rhythm once and override one side.
func TestPaddingAxisShorthands(t *testing.T) {
	tr := buildResponsive(t, `Window {
		Column {
			id: box
			padding: 4
			paddingX: 16
			paddingY: 2
			paddingLeft: 30
		}
	}`)
	box, _ := tr.ByID("box")
	want := Edges{Top: 2, Right: 16, Bottom: 2, Left: 30}
	if got := box.Base().PaddingEdges(); got != want {
		t.Fatalf("padding edges = %+v, want %+v", got, want)
	}
	// An axis left out follows padding, which is what a design that only wrote
	// paddingX expects on the vertical sides.
	tr = buildResponsive(t, `Window {
		Column {
			id: box
			padding: 6
			paddingX: 20
		}
	}`)
	box, _ = tr.ByID("box")
	if got := box.Base().PaddingEdges(); got != (Edges{Top: 6, Right: 20, Bottom: 6, Left: 20}) {
		t.Fatalf("paddingX alone = %+v", got)
	}
}

// TestConditionalColorsRevert is the shopping case: one selected chip and one
// favourite button take a colour while their condition holds, and return to
// their variant colours when it stops holding.
func TestConditionalColorsRevert(t *testing.T) {
	tr := buildModifier(t, `store Test { on bool }
Window {
	Column {
		Chip {
			id:         chip
			background: conditional { store.Test.on: theme.primaryContainer }
		}
		IconButton {
			id:        star
			icon:      favorite
			iconColor: conditional { store.Test.on: red }
		}
	}
}`)
	chip := tr.ids["chip"].Base()
	star := tr.ids["star"].(*IconButton)
	resolve := func(string) (uint32, bool) { return 0x224466FF, true }
	tr.SetStoreData("Test", "on", true)
	tr.ApplyExpressions()
	tr.ResolveColors(resolve)
	if got := chip.colorRoleFor("background"); got != "theme:primaryContainer" {
		t.Fatalf("selected chip role = %q", got)
	}
	if got := star.IconColor.Get(); got != 0xFF0000FF {
		t.Fatalf("favourite icon colour = %08x", got)
	}

	tr.SetStoreData("Test", "on", false)
	tr.ApplyExpressions()
	tr.ResolveColors(resolve)
	if got := chip.colorRoleFor("background"); got != "" {
		t.Fatalf("unselected chip kept role %q", got)
	}
	if got := chip.Background(); got != 0 {
		t.Fatalf("unselected chip background = %08x, want the variant default", got)
	}
	if got := star.IconColor.Get(); got != 0 {
		t.Fatalf("unfavourite icon colour = %08x, want the variant default", got)
	}
}

// TestButtonStateUsesVariantColour is the hover case: a state block without a
// default starts from the Button's variant colour, not from transparent.
func TestButtonStateUsesVariantColour(t *testing.T) {
	tr := buildModifier(t, `Window {
		Button {
			id:          b
			label:       "x"
			background:  state { hover: #FF0000 }
			transition:  background 100ms
		}
	}`)
	btn := tr.ids["b"].(*Button)
	b := btn.Base()
	resolve := func(role string) (uint32, bool) {
		if role == "theme:primary" {
			return 0x112233FF, true
		}
		return 0, false
	}
	tr.ApplyExpressions()
	tr.ResolveColors(resolve)
	if got := b.colorRoleFor("background"); got != "theme:primary" {
		t.Fatalf("resting background role = %q, want theme:primary", got)
	}
	if got := b.Background(); got != 0x112233FF {
		t.Fatalf("resting background = %08x, want the variant colour", got)
	}

	btn.Hover = true
	tr.ApplyExpressions()
	tr.ResolveColors(resolve)
	tr.AdvanceTransitions(0.2)
	if got := b.Background(); got != 0xFF0000FF {
		t.Fatalf("hover background = %08x, want red", got)
	}

	btn.Hover = false
	tr.ApplyExpressions()
	tr.ResolveColors(resolve)
	tr.AdvanceTransitions(0.2)
	if got := b.colorRoleFor("background"); got != "theme:primary" {
		t.Fatalf("restored background role = %q, want theme:primary", got)
	}
	if got := b.Background(); got != 0x112233FF {
		t.Fatalf("restored background = %08x, want the variant colour", got)
	}
}

// TestStateCoversRotateScaleAndShadow pins the properties whose values are not
// plain literals: a state arm parses and restores them like the property itself.
func TestStateCoversRotateScaleAndShadow(t *testing.T) {
	tr := buildModifier(t, `Window {
		Rectangle {
			id:     box
			width:  20
			height: 20
			rotate: state { hover: 45deg }
			scale:  state { hover: 2 }
			shadow: state { hover: 2 3 5 #112233 }
		}
	}`)
	box := tr.ids["box"].Base()
	tr.ApplyExpressions()
	if !box.Rotation().IsZero() || !box.Scaling().IsIdentity() || len(box.Shadow()) != 0 {
		t.Fatalf("rest = %+v %+v %+v", box.Rotation(), box.Scaling(), box.Shadow())
	}

	box.SetStateHover(true)
	tr.ApplyExpressions()
	if got := box.Rotation(); got.Angle != 45*math.Pi/180 {
		t.Fatalf("hover rotation = %+v", got)
	}
	if got := box.Scaling(); got.X != 2 || got.Y != 2 {
		t.Fatalf("hover scale = %+v", got)
	}
	if got := box.Shadow(); len(got) != 1 || got[0].X != 2 || got[0].Y != 3 ||
		got[0].Blur != 5 || got[0].Color != 0x112233FF {
		t.Fatalf("hover shadow = %+v", got)
	}

	box.SetStateHover(false)
	tr.ApplyExpressions()
	if !box.Rotation().IsZero() || !box.Scaling().IsIdentity() || len(box.Shadow()) != 0 {
		t.Fatalf("restored = %+v %+v %+v", box.Rotation(), box.Scaling(), box.Shadow())
	}
}

// TestLoopVariableColor is the shopping swatch: a colour column from the bridge
// is a value, not an enum word, so `background: c` has to become an expression.
func TestLoopVariableColor(t *testing.T) {
	tr := buildModifier(t, `store Test { colors []color }
Window {
	Column {
		for _, c := range store.Test.colors {
			Rectangle { background: c width: 10 height: 10 }
		}
	}
}`)
	tr.SetStoreData("Test", "colors", []uint32{0x112233FF})
	tr.ApplyExpressions()
	for _, n := range tr.All() {
		if r, ok := n.(*Rectangle); ok {
			if got := r.Base().Background(); got != 0x112233FF {
				t.Fatalf("swatch = %08x, want 112233ff", got)
			}
			return
		}
	}
	t.Fatal("the swatch did not build")
}

// TestLoopContinueBreak checks that continue drops the rest of its iteration
// and break stops later iterations before they build nodes.
func TestLoopContinueBreak(t *testing.T) {
	tr := buildModifier(t, `Window {
	Column {
		for i := range 5 {
			if i == 1 { continue }
			if i == 3 { break }
			Text { text: formatf("%d", i) }
		}
	}
}`)
	tr.ApplyExpressions()
	var texts []string
	for _, n := range tr.All() {
		if tx, ok := n.(*Text); ok {
			texts = append(texts, tx.Text.Get())
		}
	}
	if len(texts) != 2 || texts[0] != "0" || texts[1] != "2" {
		t.Fatalf("texts = %v, want [0 2]", texts)
	}
}

// TestNestedListLoop is the shopping gallery: an outer loop over a list of
// lists, skipped by index with continue. Changing the selected index rebuilds
// the outer loop because its body reads the variable.
func TestNestedListLoop(t *testing.T) {
	tr := buildModifier(t, `store Test { images [][]string selected int }
Window {
	Column {
		for i, list := range store.Test.images {
			if i != store.Test.selected { continue }
			for _, path := range list {
				Text { text: path }
			}
		}
	}
}`)
	images := [][]string{{"a", "b"}, {"c", "d"}}
	tr.SetStoreData("Test", "images", images)
	tr.SetStoreData("Test", "selected", 1)
	tr.ApplyExpressions()
	if got := texts(tr); len(got) != 2 || got[0] != "c" || got[1] != "d" {
		t.Fatalf("selected 1 = %v, want [c d]", got)
	}
	tr.SetStoreData("Test", "selected", 0)
	tr.ApplyExpressions()
	if got := texts(tr); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("selected 0 = %v, want [a b]", got)
	}
}

// TestNestedLoopDoesNotDuplicate is the shopping gallery case: an inner loop
// reads the selected index, so it joins the rebuild. Rebuilding the outer loop
// removes the row that owned the old inner loop; the old registration must not
// refill it and append a second set of images.
func TestNestedLoopDoesNotDuplicate(t *testing.T) {
	tr := buildModifier(t, `store Test { images [][]string selected int }
Window {
	Column {
		for i, list := range store.Test.images {
			if i != store.Test.selected { continue }
			for j, path := range list {
				Text { text: path height: store.Test.selected == j ? 500 : 200 }
			}
		}
	}
}`)
	tr.SetStoreData("Test", "images", [][]string{{"a", "b", "c"}, {"d", "e", "f"}})
	tr.SetStoreData("Test", "selected", 0)
	tr.ApplyExpressions()
	if got := len(texts(tr)); got != 3 {
		t.Fatalf("selected 0 has %d texts, want 3", got)
	}
	tr.SetStoreData("Test", "selected", 1)
	tr.ApplyExpressions()
	got := texts(tr)
	if len(got) != 3 || got[0] != "d" || got[1] != "e" || got[2] != "f" {
		t.Fatalf("selected 1 = %v, want [d e f]", got)
	}
}

// TestNestedEmptyLoopDoesNotFillLater is the edge the node check cannot see:
// the old inner loop produced no nodes because its condition filtered them all.
// Its row is still gone, so moving to the next outer iteration must not fill
// that old loop alongside the new one.
func TestNestedEmptyLoopDoesNotFillLater(t *testing.T) {
	tr := buildModifier(t, `store Test { groups [][]string items []string selected int }
Window {
	Column {
		for i, group := range store.Test.groups {
			if i != store.Test.selected { continue }
			for _, item := range store.Test.items {
				if store.Test.selected == 0 { continue }
				Text { text: item }
			}
		}
	}
}`)
	tr.SetStoreData("Test", "groups", [][]string{{"x"}, {"y"}})
	tr.SetStoreData("Test", "items", []string{"a", "b"})
	tr.SetStoreData("Test", "selected", 0)
	tr.ApplyExpressions()
	if got := len(texts(tr)); got != 0 {
		t.Fatalf("selected 0 has %d texts, want 0", got)
	}
	tr.SetStoreData("Test", "selected", 1)
	tr.ApplyExpressions()
	if got := texts(tr); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("selected 1 = %v, want [a b]", got)
	}
}

// TestStateModifierPlainElement is the Column example: a plain element follows
// the pointer even though it is not a Material component.
func TestStateModifierPlainElement(t *testing.T) {
	tr := buildModifier(t, `Window {
		Column {
			id:         box
			background: state {
				default: #ff0000ff
				hover:   #00ff00ff
				active:  #0000ffff
			}
		}
	}`)
	box := tr.ids["box"].Base()
	read := func() uint32 {
		tr.ApplyExpressions()
		return box.Background()
	}
	if got := read(); got != 0xFF0000FF {
		t.Fatalf("default = %08x", got)
	}
	box.SetStateHover(true)
	if got := read(); got != 0x00FF00FF {
		t.Fatalf("hover = %08x", got)
	}
	box.SetStatePressed(true)
	if got := read(); got != 0x0000FFFF {
		t.Fatalf("active, which is written last, = %08x", got)
	}
	box.SetStateHover(false)
	box.SetStatePressed(false)
	if got := read(); got != 0xFF0000FF {
		t.Fatalf("back to default = %08x", got)
	}
}

// TestStateModifierControlStates covers checked, disabled and focus on the
// components that own those states.
func TestStateModifierControlStates(t *testing.T) {
	tr := buildModifier(t, `Window {
		Switch {
			id:         sw
			checked:    true
			background: state { default: #ff0000ff checked: #00ff00ff disabled: #0000ffff }
		}
		TextField {
			id:         field
			background: state { default: #ff0000ff focus: #00ff00ff }
		}
	}`)
	sw := tr.ids["sw"].(*Switch)
	field := tr.ids["field"].(*TextField)
	tr.ApplyExpressions()
	if got := sw.Background(); got != 0x00FF00FF {
		t.Fatalf("checked switch = %08x", got)
	}
	sw.Disabled.Set(true)
	tr.ApplyExpressions()
	if got := sw.Background(); got != 0x0000FFFF {
		t.Fatalf("disabled switch = %08x", got)
	}
	sw.Disabled.Set(false)
	sw.Checked.Set(false)
	tr.ApplyExpressions()
	if got := sw.Background(); got != 0xFF0000FF {
		t.Fatalf("unchecked switch = %08x", got)
	}
	field.Base().SetStateFocused(true)
	tr.ApplyExpressions()
	if got := field.Background(); got != 0x00FF00FF {
		t.Fatalf("focused field = %08x", got)
	}
}

// TestNestedModifiers combines responsive, conditional and state in the two
// orders the language allows.
func TestNestedModifiers(t *testing.T) {
	tr := buildModifier(t, `store Test { on bool }
Window {
	Rectangle {
		id:         box
		background: responsive {
			base: #ff0000ff
			sm: state {
				default: #00ff00ff
				hover:   #0000ffff
			}
		}
	}
	Rectangle {
		id:         second
		background: conditional {
			store.Test.on: state { default: #111111ff hover: #222222ff }
			default:   #333333ff
		}
	}
}`)
	box := tr.ids["box"].Base()
	second := tr.ids["second"].Base()
	read := func(width float64) {
		tr.ApplyBreakpoints(width)
		tr.ApplyExpressions()
	}
	read(800)
	if got := box.Background(); got != 0x00FF00FF {
		t.Fatalf("responsive state default = %08x", got)
	}
	box.SetStateHover(true)
	read(800)
	if got := box.Background(); got != 0x0000FFFF {
		t.Fatalf("responsive state hover = %08x", got)
	}
	read(300)
	if got := box.Background(); got != 0xFF0000FF {
		t.Fatalf("below sm = %08x", got)
	}

	read(800)
	if got := second.Background(); got != 0x333333FF {
		t.Fatalf("conditional default = %08x", got)
	}
	tr.SetStoreData("Test", "on", true)
	read(800)
	if got := second.Background(); got != 0x111111FF {
		t.Fatalf("conditional state default = %08x", got)
	}
	second.SetStateHover(true)
	read(800)
	if got := second.Background(); got != 0x222222FF {
		t.Fatalf("conditional state hover = %08x", got)
	}
}

// TestStateRefReadsTheTargetState reads the state a modifier key would match
// from a child, which is what lets a container drive its own hover or focus
// look without a store field.
func TestStateRefReadsTheTargetState(t *testing.T) {
	tr := buildModifier(t, `Window {
		Column {
			id: card
			Column {
				id:      inner
				visible: parent.state.hover
				Text {
					id:   badge
					text: conditional { parent.parent.state.pressed: "pressed" parent.parent.state.focus: "focused" default: "rest" }
				}
			}
		}
	}`)
	card, _ := tr.ByID("card")
	inner, _ := tr.ByID("inner")
	badge, _ := tr.ByID("badge")

	tr.ApplyExpressions()
	if inner.Base().Visible() {
		t.Fatal("a child is visible before its parent is hovered")
	}
	if got := badge.(*Text).Text.Get(); got != "rest" {
		t.Fatalf("badge = %q, want rest", got)
	}

	card.Base().SetStateHover(true)
	tr.ApplyExpressions()
	if !inner.Base().Visible() {
		t.Fatal("parent.state.hover did not reach the child")
	}

	card.Base().SetStatePressed(true)
	tr.ApplyExpressions()
	if got := badge.(*Text).Text.Get(); got != "pressed" {
		t.Fatalf("badge = %q, want pressed", got)
	}

	card.Base().SetStatePressed(false)
	card.Base().SetStateFocused(true)
	tr.ApplyExpressions()
	if got := badge.(*Text).Text.Get(); got != "focused" {
		t.Fatalf("badge = %q, want focused", got)
	}

	// An element id reads the same state as `parent`.
	tr2 := buildModifier(t, `Window {
		Column {
			id: card
			Text { id: label visible: card.state.hover }
		}
	}`)
	c2, _ := tr2.ByID("card")
	l2, _ := tr2.ByID("label")
	tr2.ApplyExpressions()
	if l2.Base().Visible() {
		t.Fatal("card.state.hover is true before the card is hovered")
	}
	c2.Base().SetStateHover(true)
	tr2.ApplyExpressions()
	if !l2.Base().Visible() {
		t.Fatal("card.state.hover did not reach the label")
	}

	// An if block condition reads the same state as a property.
	tr3 := buildModifier(t, `Window {
		Column {
			id: card
			if card.state.hover {
				Text { id: shown text: "yes" }
			}
		}
	}`)
	c3, _ := tr3.ByID("card")
	shown, _ := tr3.ByID("shown")
	tr3.ApplyExpressions()
	if shown.Base().Visible() {
		t.Fatal("the if arm shows before the container is hovered")
	}
	c3.Base().SetStateHover(true)
	tr3.ApplyExpressions()
	if !shown.Base().Visible() {
		t.Fatal("an if condition did not read card.state.hover")
	}
}

// TestListWithLoopVariable: a string in a list may read a loop variable, so the
// list is evaluated per frame instead of written once.
func TestListWithLoopVariable(t *testing.T) {
	tr := buildModifier(t, `store Test { labels []string }
Window {
	Column {
		for _, label := range store.Test.labels {
			BarChart { categories: [label, "rest"] }
		}
	}
}`)
	tr.SetStoreData("Test", "labels", []string{"Jan"})
	tr.ApplyExpressions()
	var got []string
	for _, n := range tr.All() {
		if c, ok := n.(*BarChart); ok {
			got = c.Categories.Get()
		}
	}
	if len(got) != 2 || got[0] != "Jan" || got[1] != "rest" {
		t.Fatalf("categories = %v, want [Jan rest]", got)
	}
}
