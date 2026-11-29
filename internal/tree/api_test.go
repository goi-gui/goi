package tree

import "testing"

// nums is the pointer form the inherited setters take: a value writes it, nil
// clears the override.
func nums(v float64) *float64 { return &v }

// TestCommonBoxSetters checks that the declarations a design writes are also
// reachable from Go, which is what an app needs when a size or a colour is
// decided at run time.
func TestCommonBoxSetters(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			id:         page
			width:      100
			height:     50
			background: theme.primary
			borderColor: theme.outline
		}
	} `), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	node, ok := tr.ByID("page")
	if !ok {
		t.Fatal("no page")
	}
	b := node.Base()

	b.SetWidth(320)
	b.SetHeight(180)
	if b.Width() != 320 || b.Height() != 180 {
		t.Fatalf("size = %v x %v, want 320 x 180", b.Width(), b.Height())
	}
	b.SetSize(240, 120)
	if b.Width() != 240 || b.Height() != 120 {
		t.Fatalf("SetSize left %v x %v", b.Width(), b.Height())
	}

	// A solid colour replaces the role the design wrote, or the resolver would
	// put the role back on the next theme pass.
	if role := b.colorRoleFor("background"); role != "theme:primary" {
		t.Fatalf("background role = %q, want primary", role)
	}
	b.SetBackground(0x112233FF)
	if got := b.Background(); got != 0x112233FF {
		t.Fatalf("background = %08x", got)
	}
	if role := b.colorRoleFor("background"); role != "" {
		t.Fatalf("background kept the role %q after a Go colour", role)
	}
	b.SetBorderColor(0x445566FF)
	if got := b.BorderColor(); got != 0x445566FF || b.colorRoleFor("borderColor") != "" {
		t.Fatalf("border colour = %08x role %q", got, b.colorRoleFor("borderColor"))
	}

	b.SetPadding(12)
	b.SetMargin(8)
	if b.Padding() != 12 || b.Margin() != 8 {
		t.Fatalf("padding/margin = %v/%v", b.Padding(), b.Margin())
	}
	b.SetRadius(9)
	if b.Radius() != 9 {
		t.Fatalf("radius = %v", b.Radius())
	}
	b.SetScroll(true)
	if b.ScrollAxis() != AxisY {
		t.Fatalf("a scrolling Column reports axis %v, want Y", b.ScrollAxis())
	}
	b.SetScroll(false)
	if b.ScrollAxis() != AxisNone {
		t.Fatal("scroll did not turn off")
	}
}

// TestScrollSnapSetters checks the snap properties an app may change at run
// time, including the bool spelling of the stop rule.
func TestScrollSnapSetters(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window { Column { id: page scroll: true } }`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("page")
	b := n.Base()
	b.SetSnapType("mandatory")
	b.SetSnapStop(true)
	b.SetSnapPadding(16)
	b.SetSnapAlign("center")
	if b.SnapType() != "mandatory" || !b.SnapStop() || b.SnapPadding() != 16 || b.SnapAlign() != "center" {
		t.Fatalf("snap = %q stopp=%v pad=%v align=%q", b.SnapType(), b.SnapStop(), b.SnapPadding(), b.SnapAlign())
	}
	b.SetSnapStop(false)
	if b.SnapStop() {
		t.Fatal("SetSnapStop(false) kept the stop")
	}
}

// TestPerSideSetters checks the one-side overrides: each writes its own cell,
// a negative value removes it so the aggregate shows through, and a per-side
// border colour replaces the role the design wrote on that side.
func TestPerSideSetters(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			id:            page
			margin:        4
			padding:       8
			radius:        5
			borderThickness:   1
			borderTopColor: theme.primary
		}
	} `), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("page")
	b := n.Base()

	b.SetMarginTop(nums(12))
	b.SetMarginRight(nums(14))
	b.SetMarginBottom(nums(16))
	b.SetMarginLeft(nums(18))
	if got := b.MarginEdges(); got != (Edges{Top: 12, Right: 14, Bottom: 16, Left: 18}) {
		t.Fatalf("margin edges = %+v", got)
	}

	b.SetPaddingX(nums(20))
	b.SetPaddingY(nums(22))
	b.SetPaddingLeft(nums(24))
	b.SetPaddingTop(nums(26))
	if got := b.PaddingEdges(); got != (Edges{Top: 26, Right: 20, Bottom: 22, Left: 24}) {
		t.Fatalf("padding edges = %+v", got)
	}

	// Removing an override falls back to the axis and then the aggregate.
	b.SetPaddingLeft(nil)
	b.SetPaddingY(nil)
	b.SetPaddingX(nil)
	if got := b.PaddingEdges(); got != (Edges{Top: 26, Right: 8, Bottom: 8, Left: 8}) {
		t.Fatalf("cleared padding edges = %+v", got)
	}

	b.SetRadiusTopLeft(nums(3))
	b.SetRadiusBottomRight(nums(7))
	if got := b.Radii(); got != [4]float64{3, 5, 7, 5} {
		t.Fatalf("radii = %v", got)
	}

	b.SetBorderLeftThickness(nums(3))
	if got := b.BorderEdges(); got != (Edges{Top: 1, Right: 1, Bottom: 1, Left: 3}) {
		t.Fatalf("border edges = %+v", got)
	}

	b.SetBorderTopColor(0xAABBCCFF)
	if got := b.BorderColors()[0]; got != 0xAABBCCFF || b.colorRoleFor("borderTopColor") != "" {
		t.Fatalf("top border colour = %08x role %q", got, b.colorRoleFor("borderTopColor"))
	}
	b.SetBorderBottomColor(0x112233FF)
	if got := b.BorderColors()[2]; got != 0x112233FF {
		t.Fatalf("bottom border colour = %08x", got)
	}
}

// TestMarginAndBorderAxes: the axis shorthands sit between the aggregate and
// one side, for margins and for the two border dimensions.
func TestMarginAndBorderAxes(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			id:     page
			margin: 4 marginX: 6 marginY: 8 marginTop: 10

			borderThickness:    1
			borderXThickness:   2
			borderYThickness:   3
			borderTopThickness: 4
			borderColor:        #111111
			borderXColor:       #222222
			borderLeftColor:    #333333
		}
	} `), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("page")
	b := n.Base()

	if got := b.MarginEdges(); got != (Edges{Top: 10, Right: 6, Bottom: 8, Left: 6}) {
		t.Fatalf("margin edges = %+v", got)
	}
	if got := b.BorderEdges(); got != (Edges{Top: 4, Right: 2, Bottom: 3, Left: 2}) {
		t.Fatalf("border edges = %+v", got)
	}
	if got := b.BorderColors(); got != [4]uint32{0x111111FF, 0x222222FF, 0x111111FF, 0x333333FF} {
		t.Fatalf("border colours = %08x", got)
	}

	// Go setters, and the fallback when an override is cleared.
	b.SetMarginX(nums(12))
	b.SetMarginY(nums(14))
	if got := b.MarginEdges(); got != (Edges{Top: 10, Right: 12, Bottom: 14, Left: 12}) {
		t.Fatalf("after SetMarginX/Y = %+v", got)
	}
	b.SetMarginTop(nil)
	b.SetMarginX(nil)
	if got := b.MarginEdges(); got != (Edges{Top: 14, Right: 4, Bottom: 14, Left: 4}) {
		t.Fatalf("cleared margins = %+v", got)
	}

	b.SetBorderYColor(0x444444FF)
	if got := b.BorderColors(); got[0] != 0x444444FF || got[2] != 0x444444FF {
		t.Fatalf("SetBorderYColor = %08x", got)
	}
	b.SetBorderXThickness(nums(0))
	b.SetBorderYThickness(nil)
	if got := b.BorderEdges(); got != (Edges{Top: 4, Right: 0, Bottom: 1, Left: 0}) {
		t.Fatalf("after axis thickness setters = %+v", got)
	}

	// An explicit zero on an axis removes those two sides, and still counts as
	// a declared border, so a component's own outline is replaced.
	tr, diag = BuildSource([]byte(`Window { Column {
		id: page borderThickness: 1 borderYThickness: 0
	} }`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ = tr.ByID("page")
	if got := n.Base().BorderEdges(); got != (Edges{Top: 0, Right: 1, Bottom: 0, Left: 1}) {
		t.Fatalf("zero axis = %+v", got)
	}
	if !n.Base().BorderSet() {
		t.Fatal("an explicit zero axis does not count as a border declaration")
	}
}

// TestNullableSides: a negative margin is a real margin, `nil` is what clears
// the override, and Go's pointer setters follow the same rule.
func TestNullableSides(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window { Column {
		id: page margin: 4
		marginTop: -10
		marginLeft: nil
	} }`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	n, _ := tr.ByID("page")
	b := n.Base()
	tr.ApplyExpressions()
	if got := b.MarginEdges(); got.Top != -10 || got.Left != 4 {
		t.Fatalf("design margins = %+v, want top -10 left 4", got)
	}

	b.SetMarginTop(nums(-3))
	b.SetMarginLeft(nil)
	if got := b.MarginEdges(); got.Top != -3 || got.Left != 4 {
		t.Fatalf("Go margins = %+v, want top -3 left 4", got)
	}
	if b.PropWritten("marginLeft") {
		t.Fatal("nil left the override written")
	}
}

// TestParentInheritedSide: reading an unset inherited property yields nil, so
// a child can follow its parent instead of copying a sentinel.
func TestParentInheritedSide(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			id: page margin: 4
			marginRight: -6
			Rectangle { id: a marginRight: parent.marginRight }
			Rectangle { id: b marginRight: parent.marginLeft }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.ApplyExpressions()
	if got := tr.ids["a"].Base().MarginEdges().Right; got != -6 {
		t.Fatalf("a right = %v, want -6", got)
	}
	// marginLeft was never written, so the parent reads nil and the child
	// follows its own margin.
	if got := tr.ids["b"].Base().MarginEdges().Right; got != 0 {
		t.Fatalf("b right = %v, want the child's own margin", got)
	}
}

// TestNilSizes: `nil` returns a size to auto or a limit to none, while -1 keeps
// meaning the same thing, so existing designs do not change.
func TestNilSizes(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Rectangle {
			id: auto
			width: nil
			height: nil
			size: nil
			minWidth: nil
			minHeight: nil
			maxWidth: nil
			maxHeight: nil
		}
		Rectangle {
			id: sized
			width: 100
			height: 50
			minWidth: 10
			minHeight: 5
			maxWidth: 300
			maxHeight: 200
		}
		Rectangle { id: sentinel width: -1 height: -1 maxWidth: -1 }
		Rectangle { id: cleared width: 120 height: 80 size: nil }
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.ApplyExpressions()
	auto := tr.ids["auto"].Base()
	if auto.Width() != -1 || auto.Height() != -1 || auto.MinWidth() != 0 ||
		auto.MinHeight() != 0 || auto.MaxWidth() != -1 || auto.MaxHeight() != -1 {
		t.Fatalf("nil sizes = %v %v min %v %v max %v %v",
			auto.Width(), auto.Height(), auto.MinWidth(), auto.MinHeight(), auto.MaxWidth(), auto.MaxHeight())
	}
	sized := tr.ids["sized"].Base()
	if sized.Width() != 100 || sized.Height() != 50 || sized.MinWidth() != 10 ||
		sized.MinHeight() != 5 || sized.MaxWidth() != 300 || sized.MaxHeight() != 200 {
		t.Fatalf("sized = %v %v min %v %v max %v %v",
			sized.Width(), sized.Height(), sized.MinWidth(), sized.MinHeight(), sized.MaxWidth(), sized.MaxHeight())
	}
	if tr.ids["sentinel"].Base().Width() != -1 {
		t.Fatal("-1 stopped meaning auto")
	}
	// `size: nil` clears both axes, even a width written earlier.
	if cleared := tr.ids["cleared"].Base(); cleared.Width() != -1 || cleared.Height() != -1 {
		t.Fatalf("size nil left %v x %v", cleared.Width(), cleared.Height())
	}
}
