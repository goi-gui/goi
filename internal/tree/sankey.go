package tree

import "fmt"

// SankeyLinkData is one directed flow between two named nodes.
type SankeyLinkData struct {
	From  string
	To    string
	Value float64
}

// SankeyChart draws a flow diagram: SankeyLink children name the flows between
// nodes, nodes are placed in columns from sources to sinks, and link widths
// follow the flow values. Use SetLinks for data that changes from Go.
type SankeyChart struct {
	Component
	// TextColor paints the node labels and tooltips; 0 follows the scheme.
	TextColor Prop[uint32]
	// Values appends each node's flow value to its label when true.
	Values Prop[bool]

	// Data is the authoring children's links (or the links set from Go).
	Data  []SankeyLinkData
	links []*SankeyLink

	// Runtime hover and selection state, in display order.
	HoverNode, HoverLink       int
	SelectedNode, SelectedLink int
	// LinkSelect fires with the link index when a link is clicked.
	LinkSelect Event[int]
}

// Kind implements Node.
func (*SankeyChart) Kind() string { return "SankeyChart" }

// M3 returns the shared component cells.
func (c *SankeyChart) M3() *Component { return &c.Component }

func (c *SankeyChart) namedProps() []NamedProp {
	return append(c.propsExcept("SankeyChart", "textColor", "values"),
		ColorProp(&c.NodeBase, "textColor", DirtyPaint, &c.TextColor),
		BoolProp(&c.NodeBase, "values", DirtyPaint, &c.Values),
	)
}

// SankeyLink is one flow in a SankeyChart, written in the design. Like a
// ChartSeries it is authoring data, detached into the chart's Data on build.
type SankeyLink struct {
	NodeBase
	From  Prop[string]
	To    Prop[string]
	Value Prop[float64]
}

// Kind implements Node.
func (*SankeyLink) Kind() string { return "SankeyLink" }

func (l *SankeyLink) namedProps() []NamedProp {
	return append(commonProps(&l.NodeBase, 3),
		LayoutStringProp(&l.NodeBase, "from", &l.From),
		LayoutStringProp(&l.NodeBase, "to", &l.To),
		NumberProp(&l.NodeBase, "value", DirtyLayout, &l.Value),
	)
}

// adopt detaches SankeyLink children into Data so layout and paint only see
// the chart itself.
func (c *SankeyChart) adopt(t *Tree) error {
	links := make([]SankeyLinkData, 0, len(c.kids))
	for _, k := range c.kids {
		l, ok := k.Node().(*SankeyLink)
		if !ok {
			return fmt.Errorf("SankeyChart children must be SankeyLink, not %s", k.Node().Kind())
		}
		links = append(links, SankeyLinkData{From: l.From.Get(), To: l.To.Get(), Value: l.Value.Get()})
		c.links = append(c.links, l)
	}
	c.Data = links
	for _, k := range append([]*NodeBase(nil), c.kids...) {
		t.Remove(k.node)
	}
	return nil
}

// SetLinks replaces the chart's flows with links and marks the chart for
// layout. It is safe to call from Bind and UI handlers.
func (c *SankeyChart) SetLinks(links []SankeyLinkData) {
	if c == nil {
		return
	}
	c.Data = append([]SankeyLinkData(nil), links...)
	c.HoverNode, c.HoverLink = -1, -1
	c.SelectedNode, c.SelectedLink = -1, -1
	c.Base().MarkDirty(DirtyLayout)
}

// Links returns a copy of the chart's current flows.
func (c *SankeyChart) Links() []SankeyLinkData {
	if c == nil {
		return nil
	}
	return append([]SankeyLinkData(nil), c.Data...)
}

// OnLinkSelect subscribes to link clicks, which emit LinkSelect with the link
// index; node clicks use the ordinary OnSelect with the node index.
func (c *SankeyChart) OnLinkSelect(fn func(int)) (off func()) {
	if c == nil || fn == nil {
		return func() {}
	}
	return c.LinkSelect.On(fn)
}

func newSankeyChart() *SankeyChart {
	return &SankeyChart{
		Component: newComponent(),
		TextColor: newProp(nil, "textColor", DirtyPaint, uint32(0)),
		Values:    newProp(nil, "values", DirtyPaint, false),
		HoverNode: -1, HoverLink: -1,
		SelectedNode: -1, SelectedLink: -1,
	}
}

func newSankeyLink() *SankeyLink {
	return &SankeyLink{
		NodeBase: newNodeBase(),
		From:     newProp(nil, "from", DirtyLayout, ""),
		To:       newProp(nil, "to", DirtyLayout, ""),
		Value:    newProp(nil, "value", DirtyLayout, 0.0),
	}
}
