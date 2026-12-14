package ui

import "github.com/goi-gui/goi/internal/tree"

// AccessibilityNode is one entry of the semantic tree a platform screen reader
// reads. Bounds are in window coordinates, in logical pixels. ID is stable for
// the lifetime of the node; Parent is the nearest semantic ancestor, or 0.
type AccessibilityNode struct {
	ID     int
	Parent int
	Role   string
	Label  string
	Hint   string
	Value  string
	Bounds tree.Rect

	Disabled  bool
	ReadOnly  bool
	Checked   bool
	Selected  bool
	Expanded  bool
	Focused   bool
	Editable  bool
	Clickable bool
}

// AccessibilityTree returns the visible semantic tree of a window, parents
// before children. A platform bridge serializes this for its accessibility API;
// tests use it to check that a control reads the way it looks.
func AccessibilityTree(w *Window) []AccessibilityNode {
	if w == nil || w.tree == nil || w.tree.Root == nil {
		return nil
	}
	out := make([]AccessibilityNode, 0, 32)
	var walk func(n tree.Node, parent int)
	walk = func(n tree.Node, parent int) {
		if n == nil || !n.Base().Visible() {
			return
		}
		if n.Base().SemanticHidden() {
			return
		}
		next := parent
		if s, ok := n.Base().Semantic(); ok {
			b := n.Base()
			if r := absoluteRect(n); r.W > 0 && r.H > 0 {
				id := w.tree.SemanticID(b)
				c := comp(n)
				clickable := interactive(n) || b.Click.Len() > 0
				focused := s.Focused
				if c != nil && c.Focused {
					focused = true
				}
				out = append(out, AccessibilityNode{
					ID:        id,
					Parent:    parent,
					Role:      s.Role,
					Label:     s.Label,
					Hint:      s.Hint,
					Value:     s.Value,
					Bounds:    r,
					Disabled:  s.Disabled,
					ReadOnly:  s.ReadOnly,
					Checked:   s.Checked,
					Selected:  s.Selected,
					Expanded:  s.Expanded,
					Focused:   focused,
					Editable:  s.Editable,
					Clickable: clickable,
				})
				next = id
			}
		}
		for _, k := range n.Base().Kids() {
			walk(k.Node(), next)
		}
	}
	walk(w.tree.Root, 0)
	return out
}
