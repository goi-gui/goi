package ui

import (
	"math"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

const drawerUI = `Window {
	DrawerWrapper {
		id: d
		$leading {
			Column {
				width: 240
				height: 100%
				Button { id: inside label: "Inside" width: 240 height: 60 }
			}
		}
		Column {
			width: 100%
			height: 100%
			Button { id: under label: "Under" width: 100% height: 100% }
		}
	}
}`

func drawerFixture(t *testing.T) (*interactor, *tree.DrawerWrapper, *Button, *Button) {
	t.Helper()
	_, win, in := inputFixture(t, drawerUI, 400, 300)
	return in, MustByID[*DrawerWrapper](win, "d"), MustByID[*Button](win, "inside"), MustByID[*Button](win, "under")
}

func TestDrawerLayoutUsesSlotWidthAndFillsHeight(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	panel := d.Leading.Base().Bounds()
	if panel.W != 240 || panel.H != 300 || panel.X != 0 || panel.Y != 0 {
		t.Fatalf("panel = %+v, want 240x300 at 0,0", panel)
	}
	if d.Progress != 0 || d.IsOpen() {
		t.Fatalf("a closed drawer started progress=%v open=%v", d.Progress, d.IsOpen())
	}
	// The content fills the wrapper like a Stack.
	content := d.Base().Kids()[1].Bounds()
	if content.W != 400 || content.H != 300 {
		t.Fatalf("content = %+v, want 400x300", content)
	}
	_ = in
}

func TestDrawerSwipeFollowsFingerAndOpens(t *testing.T) {
	in, d, _, under := drawerFixture(t)
	clicks := 0
	under.OnClick(func(ClickEvent) { clicks++ })
	var toggles []bool
	d.OnToggle(func(on bool) { toggles = append(toggles, on) })
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(104, 150)
	in.MouseMove(220, 150)
	if math.Abs(d.Progress-0.5) > 0.01 {
		t.Fatalf("progress while dragging = %v, want 0.5", d.Progress)
	}
	in.MouseUp(220, 150, 0)
	if !d.IsOpen() {
		t.Fatal("release past half did not open the drawer")
	}
	if len(toggles) != 1 || toggles[0] != true {
		t.Fatalf("toggles = %v, want [true]", toggles)
	}
	if clicks != 0 {
		t.Fatalf("the swipe clicked the content %d times", clicks)
	}
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 1 {
		t.Fatalf("after slide progress = %v, want 1", d.Progress)
	}
}

func TestDrawerShortSwipeSnapsClosed(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	var toggles int
	d.OnToggle(func(bool) { toggles++ })
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(180, 150)
	if d.Progress <= 0 || d.Progress >= 0.5 {
		t.Fatalf("progress = %v, want between 0 and 0.5", d.Progress)
	}
	in.MouseUp(180, 150, 0)
	if d.IsOpen() {
		t.Fatal("a short swipe opened the drawer")
	}
	if toggles != 0 {
		t.Fatalf("a cancelled swipe fired onToggle %d times", toggles)
	}
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 0 {
		t.Fatalf("after snap back progress = %v, want 0", d.Progress)
	}
}

func TestDrawerScrimClosesAndBlocksContent(t *testing.T) {
	in, d, _, under := drawerFixture(t)
	clicks := 0
	under.OnClick(func(ClickEvent) { clicks++ })
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 1 {
		t.Fatalf("open progress = %v", d.Progress)
	}
	var toggles []bool
	d.OnToggle(func(on bool) { toggles = append(toggles, on) })
	// A press outside the drawer lands on the scrim, not the content beneath it.
	in.MouseDown(350, 150, 0, false)
	in.MouseUp(350, 150, 0)
	if clicks != 0 {
		t.Fatalf("the scrim tap reached the content %d times", clicks)
	}
	if d.IsOpen() {
		t.Fatal("the scrim tap did not close the drawer")
	}
	if len(toggles) != 1 || toggles[0] != false {
		t.Fatalf("toggles = %v, want [false]", toggles)
	}
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 0 {
		t.Fatalf("after closing progress = %v", d.Progress)
	}
}

func TestDrawerPanelButtonClicksAndDragCloses(t *testing.T) {
	in, d, inside, _ := drawerFixture(t)
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	clicks := 0
	inside.OnClick(func(ClickEvent) { clicks++ })
	r := absoluteRect(inside)
	in.MouseDown(r.X+20, r.Y+20, 0, false)
	in.MouseUp(r.X+20, r.Y+20, 0)
	if clicks != 1 {
		t.Fatalf("inside click = %d, want 1", clicks)
	}
	var toggles []bool
	d.OnToggle(func(on bool) { toggles = append(toggles, on) })
	// Drag left on the drawer closes it; release below half keeps it closed.
	in.MouseDown(220, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(40, 150)
	if math.Abs(d.Progress-0.25) > 0.01 {
		t.Fatalf("closing drag progress = %v, want 0.25", d.Progress)
	}
	in.MouseUp(40, 150, 0)
	if d.IsOpen() {
		t.Fatal("dragging left past half did not close the drawer")
	}
	if len(toggles) != 1 || toggles[0] != false {
		t.Fatalf("toggles = %v, want [false]", toggles)
	}
}

func TestDrawerEscapeAndReducedMotion(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	in.tree.SetReducedMotion(true)
	d.Open()
	in.tree.AdvanceDrawers(0.016)
	if d.Progress != 1 {
		t.Fatalf("reduced motion progress = %v, want 1", d.Progress)
	}
	in.key(tree.KeyEscape, tree.Mods{})
	if d.IsOpen() || d.Progress != 0 {
		t.Fatalf("escape left open=%v progress=%v", d.IsOpen(), d.Progress)
	}
}

func TestDrawerSwipeDoesNotStealHorizontalScroll(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	DrawerWrapper {
		id: d
		$leading { Column { width: 200 height: 100% } }
		Row {
			width: 100%
			height: 100%
			scroll: true
			Rectangle { width: 700 height: 100 }
		}
	}
}`, 400, 300)
	d := MustByID[*DrawerWrapper](win, "d")
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(220, 150)
	if d.Progress != 0 {
		t.Fatalf("a horizontal scroll drag moved the drawer to %v", d.Progress)
	}
	in.MouseUp(220, 150, 0)
}

func TestDrawerPushTranslatesContentWithoutBlocking(t *testing.T) {
	in, d, _, under := drawerFixture(t)
	d.Mode.Set("push")
	d.Scrim.Set(false)
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 1 {
		t.Fatalf("open progress = %v", d.Progress)
	}
	// The content is translated by the drawer's width, not resized.
	r := absoluteRect(under)
	if r.X != 240 || r.W != 400 {
		t.Fatalf("pushed content = %+v, want x=240 w=400", r)
	}
	d.DragTo(0.5)
	if got := absoluteRect(under).X; got != 120 {
		t.Fatalf("half-pushed content x = %v, want 120", got)
	}
	d.DragTo(1)
	clicks := 0
	under.OnClick(func(ClickEvent) { clicks++ })
	// The content stays interactive in push mode; its click still lands on the
	// translated box.
	in.MouseDown(300, 150, 0, false)
	in.MouseUp(300, 150, 0)
	if clicks != 1 {
		t.Fatalf("click on pushed content = %d, want 1", clicks)
	}
}

func TestDrawerResizeNarrowsContent(t *testing.T) {
	in, d, _, under := drawerFixture(t)
	d.Mode.Set("resize")
	d.Scrim.Set(false)
	relayout := func() {
		layout.New(textMeasurer{}).Layout(in.tree.Root, 400, 300)
	}
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	relayout()
	r := absoluteRect(under)
	if r.X != 240 || r.W != 160 {
		t.Fatalf("resized content = %+v, want x=240 w=160", r)
	}
	d.DragTo(0.5)
	relayout()
	r = absoluteRect(under)
	if r.X != 120 || r.W != 280 {
		t.Fatalf("half-resized content = %+v, want x=120 w=280", r)
	}
}

func TestDrawerScrimOffKeepsContentInteractive(t *testing.T) {
	in, d, _, under := drawerFixture(t)
	d.Scrim.Set(false)
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	clicks := 0
	under.OnClick(func(ClickEvent) { clicks++ })
	// The content under the open drawer's scrim-less overlay still answers.
	in.MouseDown(350, 150, 0, false)
	in.MouseUp(350, 150, 0)
	if clicks != 1 {
		t.Fatalf("content click with scrim off = %d, want 1", clicks)
	}
	if !d.IsOpen() {
		t.Fatal("a content click with scrim off closed the drawer")
	}
}

func TestDrawerSwipeDisabledBlocksSwipe(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	d.SwipeDisabled.Set(true)
	// A swipe from the content cannot open while swipes are disabled.
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(320, 150)
	if d.Progress != 0 || d.IsOpen() {
		t.Fatalf("swipe-disabled drawer opened by swipe: progress=%v open=%v", d.Progress, d.IsOpen())
	}
	in.MouseUp(320, 150, 0)
	// Programmatic opening still works, and a swipe on the panel cannot close it.
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	in.MouseDown(220, 150, 0, false)
	in.MouseMove(160, 150)
	in.MouseMove(20, 150)
	if d.Progress != 1 || !d.IsOpen() {
		t.Fatalf("swipe-disabled drawer closed by swipe: progress=%v open=%v", d.Progress, d.IsOpen())
	}
	in.MouseUp(20, 150, 0)
	// The scrim tap is not a swipe, so it still closes the drawer.
	in.MouseDown(350, 150, 0, false)
	in.MouseUp(350, 150, 0)
	if d.IsOpen() {
		t.Fatal("the scrim tap did not close a swipe-disabled drawer")
	}
}

const drawerBothUI = `Window {
	DrawerWrapper {
		id: d
		$leading {
			Column {
				width: 200
				height: 100%
				Button { id: leftBtn label: "Left" width: 200 height: 60 }
			}
		}
		$trailing {
			Column {
				width: 160
				height: 100%
				Button { id: rightBtn label: "Right" width: 160 height: 60 }
			}
		}
		Column {
			width: 100%
			height: 100%
			Button { id: under label: "Under" width: 100% height: 100% }
		}
	}
}`

func drawerBothFixture(t *testing.T) (*interactor, *tree.DrawerWrapper, *Button) {
	t.Helper()
	_, win, in := inputFixture(t, drawerBothUI, 400, 300)
	return in, MustByID[*DrawerWrapper](win, "d"), MustByID[*Button](win, "under")
}

func TestDrawerTrailingOpensFromRightAndCloses(t *testing.T) {
	in, d, _ := drawerBothFixture(t)
	left := d.Leading.Base().Bounds()
	right := d.Trailing.Base().Bounds()
	if left.W != 200 || left.X != 0 || right.W != 160 || right.X != 240 {
		t.Fatalf("panels leading=%+v trailing=%+v", left, right)
	}
	// Swipe left from the content opens the trailing panel.
	in.MouseDown(300, 150, 0, false)
	in.MouseMove(290, 150)
	in.MouseMove(200, 150)
	if d.ActiveSide() != tree.DrawerSideTrailing {
		t.Fatalf("active side = %q, want trailing", d.ActiveSide())
	}
	if d.Progress <= 0 || d.Progress >= 1 {
		t.Fatalf("trailing drag progress = %v, want between 0 and 1", d.Progress)
	}
	in.MouseUp(200, 150, 0)
	if !d.IsOpen() {
		t.Fatal("trailing swipe left did not open")
	}
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 1 {
		t.Fatalf("trailing open progress = %v, want 1", d.Progress)
	}
	// Drag right on the open trailing panel closes it.
	in.MouseDown(300, 150, 0, false)
	in.MouseMove(320, 150)
	in.MouseMove(390, 150)
	if d.Progress >= 0.5 {
		t.Fatalf("closing drag left progress = %v, want below 0.5", d.Progress)
	}
	in.MouseUp(390, 150, 0)
	if d.IsOpen() {
		t.Fatal("trailing drag right did not close")
	}
}

func TestDrawerReverseSwapsSides(t *testing.T) {
	in, d, _ := drawerBothFixture(t)
	d.Reverse.Set(true)
	layout.New(textMeasurer{}).Layout(in.tree.Root, 400, 300)
	left := d.Leading.Base().Bounds()
	right := d.Trailing.Base().Bounds()
	// Reversed: leading sits on the right and trailing on the left.
	if left.X != 200 || right.X != 0 {
		t.Fatalf("reversed panels leading=%+v trailing=%+v, want leading at 200 and trailing at 0", left, right)
	}
	// Swiping right now opens the slot on the left, which is trailing.
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(300, 150)
	if d.ActiveSide() != tree.DrawerSideTrailing {
		t.Fatalf("reversed swipe right opened %q, want trailing", d.ActiveSide())
	}
	in.MouseUp(300, 150, 0)
	in.tree.AdvanceDrawers(0.3)
	if !d.IsOpen() || d.ActiveSide() != tree.DrawerSideTrailing {
		t.Fatal("reversed trailing drawer did not stay open")
	}
	if !d.ToggleLeading() {
		t.Fatal("ToggleLeading did not start switching the open drawer")
	}
	in.tree.AdvanceDrawers(0.3)
	in.tree.AdvanceDrawers(0.3)
	if d.ActiveSide() != tree.DrawerSideLeading {
		t.Fatalf("ActiveSide = %q, want leading", d.ActiveSide())
	}
	if d.Progress != 1 {
		t.Fatalf("switched drawer progress = %v, want 1", d.Progress)
	}
}

func TestDrawerTrailingPushAndResize(t *testing.T) {
	in, d, under := drawerBothFixture(t)
	d.Scrim.Set(false)
	d.Mode.Set("push")
	d.OpenTrailing()
	in.tree.AdvanceDrawers(0.3)
	r := absoluteRect(under)
	if r.X != -160 || r.W != 400 {
		t.Fatalf("trailing push content = %+v, want x=-160 w=400", r)
	}
	in.tree.AdvanceDrawers(0.3)
	d.Close()
	in.tree.AdvanceDrawers(0.3)
	d.Mode.Set("resize")
	d.OpenTrailing()
	in.tree.AdvanceDrawers(0.3)
	layout.New(textMeasurer{}).Layout(in.tree.Root, 400, 300)
	r = absoluteRect(under)
	// Resizing from the right keeps the content's left edge and narrows it.
	if r.X != 0 || r.W != 240 {
		t.Fatalf("trailing resize content = %+v, want x=0 w=240", r)
	}
}

func TestDrawerOpenTrailingAndActiveSide(t *testing.T) {
	in, d, _ := drawerBothFixture(t)
	d.OpenTrailing()
	if d.ActiveSide() != tree.DrawerSideTrailing {
		t.Fatalf("OpenTrailing failed: active=%q", d.ActiveSide())
	}
	in.tree.AdvanceDrawers(0.3)
	if !d.IsOpen() || d.Progress != 1 {
		t.Fatalf("trailing open state open=%v progress=%v", d.IsOpen(), d.Progress)
	}
	// A wrapper with only a leading slot ignores OpenTrailing.
	in2, only, _, _ := drawerFixture(t)
	only.OpenTrailing()
	in2.tree.AdvanceDrawers(0.3)
	if only.IsOpen() || only.ActiveSide() != "" {
		t.Fatalf("missing trailing slot opened: open=%v active=%q", only.IsOpen(), only.ActiveSide())
	}
}

func TestDrawerRTLMirrorsSlots(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	direction: rtl
	DrawerWrapper {
		id: d
		$leading { Column { width: 200 height: 100% } }
		$trailing { Column { width: 160 height: 100% } }
		Column { width: 100% height: 100% }
	}
}`, 400, 300)
	d := MustByID[*DrawerWrapper](win, "d")
	leading := d.Leading.Base().Bounds()
	trailing := d.Trailing.Base().Bounds()
	if leading.X != 200 || trailing.X != 0 {
		t.Fatalf("RTL panels leading=%+v trailing=%+v, want leading at 200 and trailing at 0", leading, trailing)
	}
	// In RTL leading is on the right, so a left swipe opens it.
	in.MouseDown(200, 150, 0, false)
	in.MouseMove(190, 150)
	in.MouseMove(100, 150)
	if d.ActiveSide() != tree.DrawerSideLeading {
		t.Fatalf("RTL swipe left active side = %q, want leading", d.ActiveSide())
	}
	in.MouseUp(100, 150, 0)
	if !d.IsOpen() {
		t.Fatal("RTL leading swipe did not open")
	}
}

func TestDrawerNoOrEmptyPanelDoesNotBlock(t *testing.T) {
	// No drawer slots at all, with open: true in the design.
	_, win, in := inputFixture(t, `Window {
	DrawerWrapper {
		id: d
		open: true
		Column {
			width: 100%
			height: 100%
			Button { id: under label: "Under" width: 100% height: 100% }
		}
	}
}`, 400, 300)
	d := MustByID[*DrawerWrapper](win, "d")
	under := MustByID[*Button](win, "under")
	if d.Progress != 0 || d.IsOpen() || d.BlocksContent() {
		t.Fatalf("no-slot drawer blocked: progress=%v open=%v blocking=%v", d.Progress, d.IsOpen(), d.BlocksContent())
	}
	clicks := 0
	under.OnClick(func(ClickEvent) { clicks++ })
	in.MouseDown(200, 150, 0, false)
	in.MouseUp(200, 150, 0)
	if clicks != 1 {
		t.Fatalf("content click with no drawer = %d, want 1", clicks)
	}

	// Empty leading panel (zero width) with open: true.
	_, win2, _ := inputFixture(t, `Window {
	DrawerWrapper {
		id: d
		open: true
		$leading { }
		Column { width: 100% height: 100% }
	}
}`, 400, 300)
	d2 := MustByID[*DrawerWrapper](win2, "d")
	if d2.Progress != 0 || d2.IsOpen() || d2.BlocksContent() {
		t.Fatalf("empty panel blocked: progress=%v open=%v blocking=%v", d2.Progress, d2.IsOpen(), d2.BlocksContent())
	}
}

func TestDrawerHiddenActivePanelClosesSafely(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	if !d.IsOpen() || d.Progress != 1 {
		t.Fatalf("drawer not open before hide: open=%v progress=%v", d.IsOpen(), d.Progress)
	}
	// Hide the content inside the leading slot; layout re-measures it to zero.
	slot := d.Leading.Base()
	if len(slot.Kids()) == 0 {
		t.Fatal("leading slot built no wrapper child")
	}
	slot.Kids()[0].Node().Base().SetVisible(false)
	layout.New(textMeasurer{}).Layout(in.tree.Root, 400, 300)
	if d.Progress != 0 || d.IsOpen() || d.BlocksContent() {
		t.Fatalf("hidden panel stayed open: progress=%v open=%v blocking=%v", d.Progress, d.IsOpen(), d.BlocksContent())
	}
}

func TestDrawerSwipeDisabledMidDragStops(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(180, 150) // progress 0.4
	if d.Progress >= 0.5 {
		t.Fatalf("setup progress = %v, want below 0.5", d.Progress)
	}
	d.SwipeDisabled.Set(true)
	in.MouseMove(260, 150)
	if d.IsOpen() {
		t.Fatal("disabling mid-drag still opened the drawer")
	}
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 0 {
		t.Fatalf("disabled mid-drag progress = %v, want 0", d.Progress)
	}
	in.MouseUp(260, 150, 0)
}

func TestDrawerNestedFallbackToOuterWrapper(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
	DrawerWrapper {
		id: outer
		$leading { Column { width: 100 height: 100% } }
		DrawerWrapper {
			id: inner
			$trailing { Column { width: 100 height: 100% } }
			Column {
				width: 100%
				height: 100%
				Button { id: under label: "Under" width: 100% height: 100% }
			}
		}
	}
}`, 400, 300)
	outer := MustByID[*DrawerWrapper](win, "outer")
	inner := MustByID[*DrawerWrapper](win, "inner")
	// Inner only has a right-edge panel, so swiping right falls through to outer.
	in.MouseDown(150, 150, 0, false)
	in.MouseMove(170, 150)
	in.MouseMove(260, 150)
	if outer.Progress <= 0 {
		t.Fatalf("outer progress = %v, want fallback to open outer", outer.Progress)
	}
	if inner.Progress != 0 {
		t.Fatalf("inner progress = %v, want untouched", inner.Progress)
	}
	in.MouseUp(260, 150, 0)
}

func TestDrawerReverseMidDragKeepsDirection(t *testing.T) {
	in, d, _ := drawerBothFixture(t)
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(180, 150)
	before := d.Progress
	if before <= 0 {
		t.Fatalf("initial drag progress = %v", before)
	}
	d.Reverse.Set(true)
	layout.New(textMeasurer{}).Layout(in.tree.Root, 400, 300)
	in.MouseMove(240, 150)
	if d.Progress <= before {
		t.Fatalf("progress after reverse mid-drag = %v, want greater than %v", d.Progress, before)
	}
	in.MouseUp(240, 150, 0)
}

func TestDrawerSwitchesSidesSequentially(t *testing.T) {
	in, d, _ := drawerBothFixture(t)
	d.OpenLeading()
	in.tree.AdvanceDrawers(0.3)
	if !d.IsOpen() || d.ActiveSide() != tree.DrawerSideLeading || d.Progress != 1 {
		t.Fatalf("leading open state: open=%v active=%q progress=%v", d.IsOpen(), d.ActiveSide(), d.Progress)
	}
	d.OpenTrailing()
	if d.ActiveSide() != tree.DrawerSideLeading || d.Progress != 1 {
		t.Fatalf("switch jumped immediately: active=%q progress=%v", d.ActiveSide(), d.Progress)
	}
	if !d.BlocksContent() {
		t.Fatal("scrim stopped blocking during the side switch")
	}
	in.tree.AdvanceDrawers(0.125)
	if d.Progress >= 1 || d.ActiveSide() != tree.DrawerSideLeading {
		t.Fatalf("first half of switch: active=%q progress=%v", d.ActiveSide(), d.Progress)
	}
	in.tree.AdvanceDrawers(0.3)
	if d.ActiveSide() != tree.DrawerSideTrailing || d.Progress != 0 {
		t.Fatalf("handoff state: active=%q progress=%v", d.ActiveSide(), d.Progress)
	}
	if !d.BlocksContent() {
		t.Fatal("scrim flickered off at the handoff")
	}
	in.tree.AdvanceDrawers(0.3)
	if d.ActiveSide() != tree.DrawerSideTrailing || d.Progress != 1 || !d.IsOpen() {
		t.Fatalf("trailing open after switch: active=%q progress=%v open=%v", d.ActiveSide(), d.Progress, d.IsOpen())
	}
	if !d.BlocksContent() {
		t.Fatal("scrim stopped blocking while the switched drawer is open")
	}
}

func TestDrawerScrimTapClosesOnReleaseOnly(t *testing.T) {
	in, d, _, under := drawerFixture(t)
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	clicks := 0
	under.OnClick(func(ClickEvent) { clicks++ })
	in.MouseDown(350, 150, 0, false)
	if !d.IsOpen() {
		t.Fatal("scrim press closed before release")
	}
	in.MouseUp(350, 150, 0)
	if d.IsOpen() {
		t.Fatal("scrim release did not close")
	}
	if clicks != 0 {
		t.Fatalf("scrim tap clicked content %d times", clicks)
	}
}

func TestDrawerScrimDragClosesFollowingFinger(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	d.Open()
	in.tree.AdvanceDrawers(0.3)
	in.MouseDown(350, 150, 0, false)
	in.MouseMove(320, 150)
	in.MouseMove(200, 150) // dx = -150 on the 240-wide leading panel
	if math.Abs(d.Progress-0.375) > 0.01 {
		t.Fatalf("scrim drag progress = %v, want 0.375", d.Progress)
	}
	in.MouseUp(200, 150, 0)
	if d.IsOpen() {
		t.Fatal("scrim drag below half did not close")
	}
	in.tree.AdvanceDrawers(0.3)
	if d.Progress != 0 {
		t.Fatalf("after scrim drag close progress = %v", d.Progress)
	}
}

func TestDrawerSideToggleEvents(t *testing.T) {
	in, d, _, _ := drawerFixture(t)
	var generic, leading, trailing []bool
	d.OnToggle(func(on bool) { generic = append(generic, on) })
	d.OnToggleLeading(func(on bool) { leading = append(leading, on) })
	d.OnToggleTrailing(func(on bool) { trailing = append(trailing, on) })
	// Swipe leading open.
	in.MouseDown(100, 150, 0, false)
	in.MouseMove(120, 150)
	in.MouseMove(260, 150)
	in.MouseUp(260, 150, 0)
	in.tree.AdvanceDrawers(0.3)
	// Scrim tap closes it.
	in.MouseDown(350, 150, 0, false)
	in.MouseUp(350, 150, 0)
	if len(generic) != 2 || generic[0] != true || generic[1] != false {
		t.Fatalf("generic toggles = %v, want [true false]", generic)
	}
	if len(leading) != 2 || leading[0] != true || leading[1] != false {
		t.Fatalf("leading toggles = %v, want [true false]", leading)
	}
	if len(trailing) != 0 {
		t.Fatalf("trailing toggles = %v, want none", trailing)
	}

	// Trailing swipe emits only trailing + generic.
	in2, d2, _ := drawerBothFixture(t)
	var g2, l2, t2 []bool
	d2.OnToggle(func(on bool) { g2 = append(g2, on) })
	d2.OnToggleLeading(func(on bool) { l2 = append(l2, on) })
	d2.OnToggleTrailing(func(on bool) { t2 = append(t2, on) })
	in2.MouseDown(300, 150, 0, false)
	in2.MouseMove(280, 150)
	in2.MouseMove(180, 150)
	in2.MouseUp(180, 150, 0)
	if len(g2) != 1 || g2[0] != true {
		t.Fatalf("generic trailing toggles = %v, want [true]", g2)
	}
	if len(t2) != 1 || t2[0] != true {
		t.Fatalf("trailing toggles = %v, want [true]", t2)
	}
	if len(l2) != 0 {
		t.Fatalf("leading toggles = %v, want none", l2)
	}
}
