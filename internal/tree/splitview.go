package tree

// SplitView divides its box between two panes with a draggable divider. The
// first child fills the start pane, the second the end pane; the ratio is the
// start pane's share of the space the divider leaves.
//
//	SplitView {
//		ratio:   0.35
//		divider: 8
//		height:  320
//		Column { ... }
//		Column { ... }
//	}
type SplitView struct {
	Container
	// rtl mirrors the panes: the first one sits on the right.
	rtl bool
	// Orientation is "horizontal" (the default) or "vertical".
	Orientation Prop[string]
	// Ratio is the start pane's share of the space, 0..1.
	Ratio Prop[float64]
	// Divider is the divider's thickness; 0 follows the default.
	Divider Prop[float64]
	// Min is the smallest size either pane may take.
	Min Prop[float64]
}

// SplitView geometry defaults.
const (
	SplitDividerDefault = 8.0
	SplitDividerMin     = 4.0
	SplitDividerMax     = 24.0
)

// Kind implements Node.
func (*SplitView) Kind() string { return "SplitView" }

func (s *SplitView) namedProps() []NamedProp {
	return append(s.Container.namedProps(),
		EnumProp(&s.NodeBase, "orientation", DirtyLayout, &s.Orientation,
			[]string{"horizontal", "vertical"}),
		NumberProp(&s.NodeBase, "ratio", DirtyLayout, &s.Ratio),
		NumberProp(&s.NodeBase, "divider", DirtyLayout, &s.Divider),
		NumberProp(&s.NodeBase, "min", DirtyLayout, &s.Min),
	)
}

// DividerThickness is the divider's size after clamping.
func (s *SplitView) DividerThickness() float64 {
	v := s.Divider.Get()
	if v <= 0 {
		v = SplitDividerDefault
	}
	return clampFloat(v, SplitDividerMin, SplitDividerMax)
}

// RatioValue is the start pane's share, clamped so neither pane vanishes.
func (s *SplitView) RatioValue() float64 {
	return clampFloat(s.Ratio.Get(), 0.0, 1.0)
}

// SetRatio writes the share and marks the tree dirty; a divider drag calls it
// on every move. Panes applies the pane minimums, since the share alone does not
// know the box it will be drawn in.
func (s *SplitView) SetRatio(v float64) {
	s.Ratio.Set(clampFloat(v, 0.0, 1.0))
	s.Base().MarkDirty(DirtyLayout)
}

// Panes splits r into the start pane, the divider and the end pane. It is the
// one geometry both paint and input use.
// SetRTL records the window direction, so the first pane sits on the right.
func (s *SplitView) SetRTL(rtl bool) { s.rtl = rtl }

// RTL reports whether the split view lays its first pane on the right.
func (s *SplitView) RTL() bool { return s.rtl }

func (s *SplitView) Panes(r Rect) (start, divider, end Rect) {
	vertical := s.Orientation.Get() == "vertical"
	thick := s.DividerThickness()
	main := r.W
	if vertical {
		main = r.H
	}
	avail := maxf(main-thick, 0)
	first := avail * s.RatioValue()
	if min := s.Min.Get(); min > 0 && avail > 2*min {
		first = clampFloat(first, min, avail-min)
	}
	if vertical {
		start = Rect{X: r.X, Y: r.Y, W: r.W, H: first}
		divider = Rect{X: r.X, Y: r.Y + first, W: r.W, H: thick}
		end = Rect{X: r.X, Y: divider.Bottom(), W: r.W, H: maxf(avail-first, 0)}
		return
	}
	start = Rect{X: r.X, Y: r.Y, W: first, H: r.H}
	divider = Rect{X: r.X + first, Y: r.Y, W: thick, H: r.H}
	end = Rect{X: divider.Right(), Y: r.Y, W: maxf(avail-first, 0), H: r.H}
	if s.rtl {
		start, end = end, start
	}
	return
}

// clampFloat keeps v inside [lo, hi].
func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
