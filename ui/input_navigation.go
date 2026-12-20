package ui

import (
	"github.com/goi-gui/goi/internal/tree"
)

// activateDestination selects a navigation destination. Navigation is a radio
// group: picking one clears the others in the contiguous run, and the container
// reports the index so an app can swap pages. Clicking the active destination
// does nothing, which keeps a page from reloading itself.
func (i *interactor) activateDestination(n tree.Node, c *tree.Component) {
	if c.Selected.Get() {
		return
	}
	run := segmentRun(n, "NavigationItem")
	var from tree.Node
	for _, sib := range run {
		if oc := comp(sib); oc != nil && oc != c && oc.Selected.Get() {
			from = sib
			oc.Selected.Set(false)
			oc.Base().MarkDirty(tree.DirtyPaint)
			oc.Toggle.Emit(false)
		}
	}
	c.Selected.Set(true)
	c.Toggle.Emit(true)
	i.startNavAnimation(n, from)

	p := n.Base().Parent()
	if p == nil || comp(p) == nil {
		return
	}
	// The index counts destinations only: a rail may hold a header, a spacer or
	// an action of its own, and an app maps Select straight onto its page list.
	idx := 0
	for _, kid := range p.Base().Kids() {
		if kid.Node().Kind() != "NavigationItem" {
			continue
		}
		if kid.Base() == n.Base() {
			break
		}
		idx++
	}
	pc := comp(p)
	if pc.SelectedIndex != idx {
		pc.SelectedIndex = idx
		pc.Base().MarkDirty(tree.DirtyPaint)
	}
	pc.Select.Emit(idx)
}

// startNavAnimation records the indicator transition on the nearest navigation
// container. Paint reads it; a container with animation: none changes at once.
func (i *interactor) startNavAnimation(n, from tree.Node) {
	if from == nil {
		return
	}
	var nav *tree.Component
	for p := n.Base().Parent(); p != nil; p = p.Base().Parent() {
		switch p.Kind() {
		case "NavigationBar", "NavigationRail", "NavigationDrawer":
			nav = comp(p)
		}
		if nav != nil {
			break
		}
	}
	if nav == nil {
		return
	}
	mode := nav.Animation.Get()
	if mode == "" {
		mode = "slide"
	}
	if mode == "none" {
		nav.NavActive = false
		return
	}
	nav.NavFrom, nav.NavTo = from, n
	nav.NavActive = true
	nav.NavPosed = false
	if i.app != nil {
		nav.NavStart = i.app.clock
	} else {
		nav.NavStart = 0
	}
	nav.Base().MarkDirty(tree.DirtyPaint)
}

// activateSegment applies the group's mode to the contiguous run of segments
// around n. Multi (the default) toggles each segment independently; single
// (`variant: single`) keeps exactly one selected, like a radio group.
func (i *interactor) activateSegment(n tree.Node, c *tree.Component) {
	single := c.Variant.Get() == "single"
	if c.Selected.Get() {
		if single {
			return
		}
		c.Selected.Set(false)
		c.Toggle.Emit(false)
	} else {
		if single {
			for _, sib := range segmentRun(n, "SegmentedButton") {
				if oc := comp(sib); oc != nil && oc != c && oc.Selected.Get() {
					oc.Selected.Set(false)
					oc.Toggle.Emit(false)
				}
			}
		}
		c.Selected.Set(true)
		c.Toggle.Emit(true)
	}
	if p := n.Base().Parent(); p != nil {
		if pc := comp(p); pc != nil {
			for idx, kid := range p.Base().Kids() {
				if kid.Base() == n.Base() {
					pc.SelectedIndex = idx
					pc.Select.Emit(idx)
				}
			}
		}
	}
}
