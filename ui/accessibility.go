package ui

import (
	"encoding/json"
	"sync"

	"github.com/goi-gui/goi/internal/tree"
)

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

	// node is the tree node this entry came from, for a platform action. It is
	// unexported and not serialized.
	node tree.Node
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
					node:      n,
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

// a11yWindow is the window the generated Android entry exposes to its
// AccessibilityNodeProvider. A process has one window on a phone.
var (
	a11yWindow *Window
	a11yMu     sync.Mutex
	a11yJSON   string
	a11yByID   map[int]tree.Node
	// a11yDirty is set by every tree change; the next poll rebuilds the
	// snapshot, so an idle app does not wake for the poll.
	a11yDirty = true
)

// a11yWire is the JSON shape Java parses. Flat bounds keep the Java side small.
type a11yWire struct {
	ID        int     `json:"id"`
	Parent    int     `json:"parent"`
	Role      string  `json:"role"`
	Label     string  `json:"label"`
	Hint      string  `json:"hint"`
	Value     string  `json:"value"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	W         float64 `json:"w"`
	H         float64 `json:"h"`
	Disabled  bool    `json:"disabled"`
	ReadOnly  bool    `json:"readOnly"`
	Checked   bool    `json:"checked"`
	Selected  bool    `json:"selected"`
	Expanded  bool    `json:"expanded"`
	Focused   bool    `json:"focused"`
	Editable  bool    `json:"editable"`
	Clickable bool    `json:"clickable"`
}

// refreshA11y builds the snapshot on the UI goroutine and keeps the id map the
// action path needs.
func refreshA11y(w *Window) {
	nodes := AccessibilityTree(w)
	byID := make(map[int]tree.Node, len(nodes))
	wire := make([]a11yWire, len(nodes))
	for i, n := range nodes {
		byID[n.ID] = n.node
		wire[i] = a11yWire{
			ID: n.ID, Parent: n.Parent, Role: n.Role, Label: n.Label,
			Hint: n.Hint, Value: n.Value,
			X: n.Bounds.X, Y: n.Bounds.Y, W: n.Bounds.W, H: n.Bounds.H,
			Disabled: n.Disabled, ReadOnly: n.ReadOnly, Checked: n.Checked,
			Selected: n.Selected, Expanded: n.Expanded, Focused: n.Focused,
			Editable: n.Editable, Clickable: n.Clickable,
		}
	}
	data, _ := json.Marshal(wire)
	a11yMu.Lock()
	a11yJSON = string(data)
	a11yByID = byID
	a11yMu.Unlock()
}

// AccessibilitySnapshot is the JSON the generated Android entry hands to the
// activity. The first poll asks the UI goroutine to build it and returns the
// previous one, so the Java thread never reads the tree. An app has no reason to
// call it.
func AccessibilitySnapshot() string {
	w := a11yWindow
	a11yMu.Lock()
	dirty := a11yDirty
	a11yDirty = false
	a11yMu.Unlock()
	if w != nil && dirty {
		if w.app != nil {
			w.app.Post(func() { refreshA11y(w) })
		} else {
			refreshA11y(w)
		}
	}
	a11yMu.Lock()
	defer a11yMu.Unlock()
	return a11yJSON
}

// PerformAccessibilityAction applies a screen-reader action to the node a
// snapshot exposed: "click", "focus" or "setText". It returns at once; the work
// runs on the UI goroutine. The generated Android entry calls it; an app has no
// reason to.
func PerformAccessibilityAction(id int, action, text string) bool {
	w := a11yWindow
	if w == nil {
		return false
	}
	run := func() {
		a11yMu.Lock()
		n := a11yByID[id]
		a11yMu.Unlock()
		if n == nil {
			return
		}
		if d, ok := w.app.driver.(*gpuDriver); ok && d != nil {
			d.input.accessibilityAction(n, action, text)
		}
	}
	if w.app != nil {
		w.app.Post(run)
	} else {
		run()
	}
	return true
}
