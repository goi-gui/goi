package tree

import (
	"fmt"
	"testing"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/syntax"
)

// TestEveryComponentPropHasItsOwnCell guards the one() fallback: a name that
// componentdef lists but one() does not map would still be accepted by a file
// and would write the Label cell, so setting one property would change another.
// It reads the node's own table, because a component with cells of its own
// (Table) supplies some properties outside the shared Component.
func TestEveryComponentPropHasItsOwnCell(t *testing.T) {
	for _, k := range componentdef.Kinds {
		n := newNode(k.Name)
		if n == nil {
			t.Fatalf("%s has no constructor", k.Name)
		}
		if _, ok := n.(interface{ M3() *Component }); !ok {
			continue // plain nodes have no component cells
		}
		holder, ok := n.(interface{ namedProps() []NamedProp })
		if !ok {
			t.Fatalf("%s has no property table", k.Name)
		}
		props := holder.namedProps()
		byName := make(map[string]NamedProp, len(props))
		for _, p := range props {
			byName[p.Name] = p
		}
		for _, want := range componentdef.Props(k.Name) {
			target, ok := byName[want]
			if !ok {
				t.Errorf("%s: no property %q", k.Name, want)
				continue
			}
			before := snapshot(props)
			if !setAny(target, want, k.Name) {
				t.Errorf("%s: %q rejected every literal", k.Name, want)
				continue
			}
			after := snapshot(props)
			for name, was := range before {
				if name == want || paired(want, name) {
					continue
				}
				if after[name] != was {
					t.Errorf("%s: setting %q also changed %q", k.Name, want, name)
				}
			}
		}
	}
}

// paired reports the one deliberate alias: gap and spacing are the same cell,
// so a file can spell the gap either way.
func paired(a, b string) bool {
	switch a {
	case "gap":
		return b == "spacing"
	case "spacing":
		return b == "gap"
	case "size":
		return b == "width" || b == "height"
	case "weight":
		return b == "fontWeight"
	case "fontWeight":
		return b == "weight"
	}
	return false
}

// setAny writes a distinctive value of whichever type the property takes.
func setAny(p NamedProp, name, kind string) bool {
	values := []syntax.Value{
		&syntax.Number{Val: 3.25},
		&syntax.Bool{Val: true},
		&syntax.String{Val: "zz-" + name},
		&syntax.Color{RGBA: 0x112233FF},
		// A list property takes one of these, depending on what its items are.
		&syntax.List{Items: []syntax.Value{&syntax.String{Val: "zz-" + name}}},
		&syntax.List{Items: []syntax.Value{&syntax.Number{Val: 3.25}}},
		&syntax.List{Items: []syntax.Value{&syntax.Color{RGBA: 0x112233FF}}},
	}
	// The narrowed list first: a progress bar's `variant` is `normal` or `wavy`,
	// neither of which is in the union the other components share.
	for _, v := range componentdef.EnumValuesFor(kind, name) {
		values = append(values, &syntax.Ident{Val: v})
	}
	for _, v := range componentdef.EnumValues(name) {
		values = append(values, &syntax.Ident{Val: v})
	}
	for _, v := range values {
		if p.SetLiteral(v) {
			return true
		}
	}
	return false
}

func snapshot(props []NamedProp) map[string]string {
	out := make(map[string]string, len(props))
	for _, p := range props {
		out[p.Name] = fmt.Sprint(p.Get())
	}
	return out
}

// TestIfBlockTogglesItsArm keeps the block a pure visibility switch: every arm
// is built, exactly one shows, and hiding a branch takes the whole subtree away
// from layout.
func TestIfBlockTogglesItsArm(t *testing.T) {
	src := `Window {
	Column {
		if app.dark {
			Text { id: darkArm text: "dark" }
		} else if window.width > 900 {
			Text { id: wideArm text: "wide" }
		} else {
			Text { id: smallArm text: "small" }
		}
	}
}`
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	dark, _ := tr.ByID("darkArm")
	wide, _ := tr.ByID("wideArm")
	small, _ := tr.ByID("smallArm")
	if dark == nil || wide == nil || small == nil {
		t.Fatal("an arm was not built")
	}

	// Nothing set: light, narrow.
	if dark.Base().Visible() || wide.Base().Visible() || !small.Base().Visible() {
		t.Fatalf("initial arms: dark=%v wide=%v small=%v",
			dark.Base().Visible(), wide.Base().Visible(), small.Base().Visible())
	}
	tr.SetViewport(1000, 800)
	tr.ApplyExpressions()
	if !wide.Base().Visible() || small.Base().Visible() {
		t.Fatal("a wide window did not pick the else-if arm")
	}
	// Only the first matching arm shows, even when both conditions hold.
	tr.SetDark(true)
	tr.ApplyExpressions()
	if !dark.Base().Visible() || wide.Base().Visible() {
		t.Fatal("the first matching arm did not win")
	}
}

// A switch shows the first arm holding a value equal to its subject, and falls
// back to default when none does.
func TestSwitchPicksItsArm(t *testing.T) {
	src := `bridge { job string }
Window {
	Column {
		switch bridge.job {
		case "swe", "eee", "fe":
			Text { id: eng text: "engineer" }
		case "teacher":
			Text { id: teach text: "teacher" }
		default:
			Text { id: other text: "other" }
		}
	}
}`
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	eng, _ := tr.ByID("eng")
	teach, _ := tr.ByID("teach")
	other, _ := tr.ByID("other")
	if eng == nil || teach == nil || other == nil {
		t.Fatal("an arm was not built")
	}
	shown := func() string {
		tr.ApplyExpressions()
		switch {
		case eng.Base().Visible():
			return "eng"
		case teach.Base().Visible():
			return "teach"
		case other.Base().Visible():
			return "other"
		}
		return ""
	}

	if got := shown(); got != "other" {
		t.Fatalf("empty subject showed %q, want the default arm", got)
	}
	for job, want := range map[string]string{
		"eee":     "eng",
		"fe":      "eng",
		"teacher": "teach",
		"doctor":  "other",
	} {
		tr.SetData("job", job)
		if got := shown(); got != want {
			t.Fatalf("%q showed %q, want %q", job, got, want)
		}
	}
}

// TestShadowResolvesItsRole keeps a themed shadow honest: `shadow: 2 2
// theme.primary` follows the scheme, and a Go-set shadow reaches the painter.
func TestShadowResolvesItsRole(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Column {
		Rectangle { id: box width: 10 height: 10 shadow: 2 2 theme.primary }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	box, _ := tr.ByID("box")
	if got := box.Base().Shadow(); len(got) != 1 || got[0].Role != "theme:primary" {
		t.Fatalf("shadow = %+v", got)
	}
	// The role is not a colour yet.
	if box.Base().Shadow()[0].Color != 0 {
		t.Fatal("a role was resolved before the theme ran")
	}
	if !tr.ResolveColors(func(name string) (uint32, bool) {
		if name == "theme:primary" {
			return 0x6750A4FF, true
		}
		return 0, false
	}) {
		t.Fatal("ResolveColors reported no change")
	}
	if got := box.Base().Shadow()[0].Color; got != 0x6750A4FF {
		t.Fatalf("resolved colour = %08x", got)
	}
	if _, dirty := box.Base().Dirty(); !dirty {
		t.Fatal("a resolved shadow did not mark the node")
	}

	box.Base().SetShadow(ShadowLayer{X: 0, Y: 0, Blur: 4, Color: 0xFF0000FF})
	if got := box.Base().Shadow(); len(got) != 1 || got[0].Blur != 4 {
		t.Fatalf("after SetShadow = %+v", got)
	}
	box.Base().ClearShadow()
	if len(box.Base().Shadow()) != 0 {
		t.Fatal("ClearShadow left a layer")
	}
}

// A nested block shows only inside a shown outer arm, and a hidden subtree is
// skipped by layout, so it takes no space.
func TestNestedIfBlockNeedsItsOuterArm(t *testing.T) {
	src := `Window {
	Column {
		if app.dark {
			if window.width > 900 {
				Text { id: inner text: "x" height: 40 }
			}
		}
	}
}`
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	inner, _ := tr.ByID("inner")
	tr.SetViewport(1200, 800)
	tr.ApplyExpressions()
	if inner.Base().Visible() {
		t.Fatal("the inner arm showed while the outer one was hidden")
	}
	tr.SetDark(true)
	tr.ApplyExpressions()
	if !inner.Base().Visible() {
		t.Fatal("the inner arm did not show inside a shown outer arm")
	}
}

// A block leaves the node tree flat: the arms are ordinary children of the
// enclosing element, so a Row still lays them out as row items.
func TestIfBlockAddsNoContainerNode(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
	Row {
		if app.dark {
			Text { text: "a" }
		} else {
			Text { text: "b" }
		}
	}
}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	row := tr.Root.Children()[0]
	if got := len(row.Base().Children()); got != 2 {
		t.Fatalf("%d children, want the two arm elements", got)
	}
	for _, c := range row.Base().Children() {
		if c.Kind() != "Text" {
			t.Fatalf("child is %s, want Text", c.Kind())
		}
	}
}

// TestSizeSetsBothAxes pins the shorthand: `size` is one number for a square
// box, and a later width only moves the axis it names.
func TestSizeSetsBothAxes(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window { Column {
		Rectangle { id: both size: 32 }
		Rectangle { id: split size: 32 width: 10 }
	} }`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	both, _ := tr.ByID("both")
	if both == nil {
		t.Fatal("no node")
	}
	if w, h := both.Base().Width(), both.Base().Height(); w != 32 || h != 32 {
		t.Fatalf("size: 32 gave %vx%v, want 32x32", w, h)
	}
	split, _ := tr.ByID("split")
	if w, h := split.Base().Width(), split.Base().Height(); w != 10 || h != 32 {
		t.Fatalf("size: 32 width: 10 gave %vx%v, want 10x32", w, h)
	}
}

// TestGradientStopsResolveTheirRoles is the gradient half of the colour story:
// a stop written as `theme.primary` follows the scheme, one written as
// `customColor.brand` follows the app, and a literal beside them stays put.
func TestGradientStopsResolveTheirRoles(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window { Column {
		Rectangle { id: box width: 10 height: 10
			background: "linear-gradient(90deg, theme.primary, customColor.brand 60%, #ffffff)"
		}
	} }`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	box, _ := tr.ByID("box")
	g := box.Base().Gradient("background")
	if g == nil || len(g.Stops) != 3 {
		t.Fatalf("gradient = %+v", g)
	}
	if g.Stops[0].Color != 0 {
		t.Fatalf("a role resolved before the theme ran: %08x", g.Stops[0].Color)
	}
	lookup := func(name string) (uint32, bool) {
		switch name {
		case "theme:primary":
			return 0x6750A4FF, true
		case "custom:brand":
			return 0x112233FF, true
		}
		return 0, false
	}
	if !tr.ResolveColors(lookup) {
		t.Fatal("ResolveColors reported no change")
	}
	if g.Stops[0].Color != 0x6750A4FF || g.Stops[1].Color != 0x112233FF {
		t.Fatalf("resolved stops = %08x %08x", g.Stops[0].Color, g.Stops[1].Color)
	}
	if g.Stops[2].Color != 0xFFFFFFFF {
		t.Fatalf("the literal stop changed: %08x", g.Stops[2].Color)
	}
	if _, dirty := box.Base().Dirty(); !dirty {
		t.Fatal("a resolved gradient did not mark the node")
	}
}

// TestCommonPropCount keeps the fixed capacity honest: commonProps sizes the
// per-node table from it, so a property added to the table without updating the
// count would grow the slice again.
func TestCommonPropCount(t *testing.T) {
	props := commonProps(&NodeBase{}, 0)
	if got := len(props); got != commonPropCount {
		t.Fatalf("commonProps has %d entries, commonPropCount says %d", got, commonPropCount)
	}
	// A duplicated name binds twice and the second cell wins, so the property a
	// design writes and the one the tree reads can differ.
	seen := make(map[string]bool, len(props))
	for _, p := range props {
		if seen[p.Name] {
			t.Errorf("commonProps lists %q twice", p.Name)
		}
		seen[p.Name] = true
	}
}

// TestBreadcrumbKeepsItsGapDefault guards the flow alias: `gap` shares the
// spacing cell, so its own default must not overwrite the wider gap a
// breadcrumb gives its separators.
func TestBreadcrumbKeepsItsGapDefault(t *testing.T) {
	src := `Window { Breadcrumb { Text { text: "a" } Text { text: "b" } } }`
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	bc, ok := tr.Root.Children()[0].(*Breadcrumb)
	if !ok {
		t.Fatal("no breadcrumb")
	}
	if got := bc.Spacing.Get(); got != 32 {
		t.Fatalf("default spacing = %v, want 32", got)
	}
	if got := bc.Separator.Get(); got != "chevron_right" || bc.SeparatorSize.Get() != 20 {
		t.Fatalf("separator defaults = %q %v", got, bc.SeparatorSize.Get())
	}

	// A design still has the last word, under either name.
	tr, diag = BuildSource([]byte(`Window { Breadcrumb { gap: 8 Text { text: "a" } } }`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	if got := tr.Root.Children()[0].(*Breadcrumb).Spacing.Get(); got != 8 {
		t.Fatalf("gap: 8 gave %v", got)
	}
}

// TestScrollDefaultsByKind: a page column, a row, a flex container, a carousel
// and a navigation rail scroll as soon as their content overflows. The property
// is still writable, so `scroll: false` restores plain overflow.
func TestScrollDefaultsByKind(t *testing.T) {
	axes := map[string]Axis{
		"Column":         AxisY,
		"Row":            AxisX,
		"Flex":           AxisX,
		"Carousel":       AxisX,
		"NavigationRail": AxisY,
	}
	for kind, want := range axes {
		// The default scrolling needs a size on the axis, from the design or
		// from a flex share; a container that hugs its content is no viewport.
		src := `Window { ` + kind + ` { Rectangle { width: 10 height: 10 } } }`
		tr, diag := BuildSource([]byte(src), nil)
		if !diag.Empty() {
			t.Fatalf("%s: %v", kind, diag)
		}
		n := tr.Root.Children()[0].Base()
		if got := n.ScrollAxis(); got != AxisNone {
			t.Errorf("%s auto-size axis = %v, want none", kind, got)
		}

		sized := `Window { ` + kind + ` { flex: 1 Rectangle { width: 10 height: 10 } } }`
		tr, diag = BuildSource([]byte(sized), nil)
		if !diag.Empty() {
			t.Fatalf("%s: %v", kind, diag)
		}
		if got := tr.Root.Children()[0].Base().ScrollAxis(); got != want {
			t.Errorf("%s flex axis = %v, want %v", kind, got, want)
		}

		withHeight := `Window { ` + kind + ` { height: 100 width: 100 Rectangle { width: 10 height: 10 } } }`
		tr, diag = BuildSource([]byte(withHeight), nil)
		if !diag.Empty() {
			t.Fatalf("%s: %v", kind, diag)
		}
		if got := tr.Root.Children()[0].Base().ScrollAxis(); got != want {
			t.Errorf("%s sized axis = %v, want %v", kind, got, want)
		}

		off := `Window { ` + kind + ` { scroll: false Rectangle { width: 10 height: 10 } } }`
		tr, diag = BuildSource([]byte(off), nil)
		if !diag.Empty() {
			t.Fatalf("%s: %v", kind, diag)
		}
		if got := tr.Root.Children()[0].Base().ScrollAxis(); got != AxisNone {
			t.Errorf("%s scroll: false = %v, want none", kind, got)
		}
	}

	// An element outside the set keeps its own default.
	tr, diag := BuildSource([]byte(`Window { Stack { Rectangle { width: 10 height: 10 } } }`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	if got := tr.Root.Children()[0].Base().ScrollAxis(); got != AxisNone {
		t.Errorf("Stack default axis = %v, want none", got)
	}
}

// TestColorOpacity covers the `/ 0-100` suffix on a literal, a CSS name, a
// quoted function and both colour namespaces.
func TestColorOpacity(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Text { id: named text: "x" color: red / 25 }
			Text { id: hex text: "x" color: #411f89 / 80 }
			Text { id: quoted text: "x" color: "rgb(0 0 0)" / 40 }
			Text { id: themed text: "x" color: theme.primary / 50 }
			Text { id: custom text: "x" color: customColor.brand / 0 }
			Rectangle { id: box width: 10 height: 10 shadow: 0 0 5 #000 / 50 }
			Rectangle { id: roleBox width: 10 height: 10 shadow: 0 0 5 theme.primary / 50 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	text := func(id string) *Text {
		n, _ := tr.ByID(id)
		return n.(*Text)
	}
	for id, want := range map[string]uint32{
		"named":  0xFF000040,
		"hex":    0x411F89CC,
		"quoted": 0x00000066,
	} {
		if got := text(id).Color.Get(); got != want {
			t.Errorf("%s = %08x, want %08x", id, got, want)
		}
	}
	if got := text("themed").Color.Get(); got != 0 {
		t.Fatalf("a role resolved before the theme: %08x", got)
	}
	tr.ResolveColors(func(name string) (uint32, bool) {
		switch name {
		case "theme:primary":
			return 0x6750A4FF, true
		case "custom:brand":
			return 0x112233FF, true
		}
		return 0, false
	})
	if got := text("themed").Color.Get(); got != 0x6750A480 {
		t.Errorf("themed = %08x", got)
	}
	if got := text("custom").Color.Get(); got != 0x11223300 {
		t.Errorf("custom = %08x", got)
	}
	box, _ := tr.ByID("box")
	if got := box.(*Rectangle).Base().Shadow()[0].Color; got != 0x00000080 {
		t.Errorf("shadow = %08x", got)
	}
	roleBox, _ := tr.ByID("roleBox")
	if got := roleBox.(*Rectangle).Base().Shadow()[0].Color; got != 0x6750A480 {
		t.Errorf("role shadow = %08x", got)
	}
}

// TestComponentCommonWidthMarksLayout guards the common NodeBase on component
// kinds: a Go SetWidth must lay out, not only repaint, or a table column drag
// looks frozen until another change relayouts.
func TestComponentCommonWidthMarksLayout(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Button { id: button label: "x" }
			Table {
				TableColumn { id: column label: "Name" width: 100 }
				TableRow { TableCell { value: "a" } }
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	for _, id := range []string{"button", "column"} {
		n, _ := tr.ByID(id)
		for _, node := range tr.All() {
			node.Base().ClearDirty()
		}
		n.Base().SetWidth(160)
		kind, dirty := tr.Root.Base().Dirty()
		if !dirty || kind != DirtyLayout {
			t.Fatalf("%s SetWidth marked %v/%v, want layout", id, kind, dirty)
		}
	}
}
