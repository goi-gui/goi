package tree

// Timeline is a vertical feed of TimelineItem children: each row gets a marker
// on a rail, a time, a title and optional supporting text.
type Timeline struct {
	Component
	LineColor Prop[uint32]
}

// Kind implements Node.
func (*Timeline) Kind() string { return "Timeline" }

func (t *Timeline) namedProps() []NamedProp {
	return append(t.propsExcept("Timeline", "lineColor"),
		ColorProp(&t.NodeBase, "lineColor", DirtyPaint, &t.LineColor),
	)
}

// TimelineItem is one event in a Timeline. Time is the small line above the
// title; Icon replaces the plain dot with a glyph in a tinted circle; Color
// overrides the primary marker tint; Error uses the error role.
type TimelineItem struct {
	Component
	Time  Prop[string]
	Color Prop[uint32]
}

// Kind implements Node.
func (*TimelineItem) Kind() string { return "TimelineItem" }

func (t *TimelineItem) namedProps() []NamedProp {
	return append(t.propsExcept("TimelineItem", "time", "color"),
		LayoutStringProp(&t.NodeBase, "time", &t.Time),
		ColorProp(&t.NodeBase, "color", DirtyPaint, &t.Color),
	)
}

// Timeline layout constants, shared by layout and paint.
const (
	TimelineRailX       = 20.0
	TimelineTextX       = 44.0
	TimelineTimeLine    = 16.0
	TimelineLabelLine   = 20.0
	TimelineSupportLine = 16.0
	TimelinePad         = 8.0
)

// BoxHeight is the height an item reserves for its time, label and supporting
// lines plus vertical padding.
func (t *TimelineItem) BoxHeight() float64 {
	h := 2 * TimelinePad
	if t == nil {
		return h + TimelineLabelLine
	}
	if t.Time.Get() != "" {
		h += TimelineTimeLine
	}
	if t.Label.Get() != "" {
		h += TimelineLabelLine
	}
	if t.Supporting.Get() != "" {
		h += TimelineSupportLine
	}
	if h <= 2*TimelinePad {
		h += TimelineLabelLine
	}
	return h
}

func newTimeline() *Timeline {
	return &Timeline{
		Component: newComponent(),
		LineColor: newProp(nil, "lineColor", DirtyPaint, uint32(0)),
	}
}

func newTimelineItem() *TimelineItem {
	return &TimelineItem{
		Component: newComponent(),
		Time:      newProp(nil, "time", DirtyLayout, ""),
		Color:     newProp(nil, "color", DirtyPaint, uint32(0)),
	}
}
