package tree

import (
	"strconv"
	"strings"
)

// Semantic is one node's accessible description: the role, name, hint, value
// and state a screen reader reads. It is derived from the node's kind and
// properties; the semantics* common properties override it.
type Semantic struct {
	Role     string
	Label    string
	Hint     string
	Value    string
	Disabled bool
	ReadOnly bool
	Checked  bool
	Selected bool
	Expanded bool
	Focused  bool
	Editable bool
}

// Semantic builds the accessible description of a node. It reports false when
// the node has nothing to expose: a plain container, a decorative icon, or a
// node with no name and no way to act.
func (b *NodeBase) Semantic() (Semantic, bool) {
	if b == nil || b.Node() == nil {
		return Semantic{}, false
	}
	kind := b.Node().Kind()
	if p, ok := b.Node().(*CommandPalette); ok && !p.Shown.Get() {
		return Semantic{}, false
	}
	s := Semantic{
		Role:  b.SemanticRole(),
		Label: b.SemanticLabel(),
		Hint:  b.SemanticHint(),
		Value: b.SemanticValue(),
	}
	if s.Role == "" {
		s.Role = semanticRole(kind, b)
	}
	if s.Role == "" && s.Label == "" {
		return Semantic{}, false
	}
	if s.Role == "" {
		s.Role = "group"
	}

	if m, ok := b.Node().(interface{ M3() *Component }); ok {
		c := m.M3()
		s.Disabled = c.Disabled.Get()
		s.ReadOnly = c.ReadOnly.Get()
		s.Checked = c.Checked.Get()
		s.Selected = c.Selected.Get()
		s.Expanded = c.Expanded.Get()
		s.Focused = c.Focused
		if s.Label == "" {
			s.Label = c.Label.Get()
		}
		if s.Hint == "" {
			s.Hint = c.Placeholder.Get()
			if s.Hint == "" {
				s.Hint = c.Supporting.Get()
			}
		}
		if s.Value == "" {
			s.Value = semanticValue(b)
		}
	}
	switch n := b.Node().(type) {
	case *Text:
		if s.Label == "" {
			s.Label = n.Text.Get()
		}
	case *Kbd:
		if s.Label == "" {
			s.Label = n.Keys.Get()
		}
	case *RichText:
		if s.Label == "" {
			s.Label = n.Text.Text.Get()
		}
	case *MenuButton:
		s.Expanded = n.Open.Get()
	case *MenuItem:
		s.Expanded = n.Open.Get()
	case *CommandPalette:
		s.Expanded = n.Shown.Get()
	case *Select:
		s.Expanded = n.Shown.Get()
		if n.Searchable.Get() {
			s.Editable = true
		}
	case *Step:
		if st, idx := n.ParentStepper(); st != nil {
			s.Selected = idx == st.Current()
			if s.Value == "" {
				s.Value = intPairText(idx+1, " of ", st.StepCount())
			}
		}
	case *TimelineItem:
		if s.Value == "" {
			s.Value = n.Time.Get()
		}
	case *TransferList:
		if s.Value == "" {
			var sb strings.Builder
			first := true
			options := n.Options.Get()
			for i := range options {
				if !n.InTarget(i) {
					continue
				}
				if !first {
					sb.WriteString(", ")
				}
				first = false
				sb.WriteString(options[i])
			}
			s.Value = sb.String()
		}
	case *Shader:
		if s.Label == "" {
			s.Label = "Custom shader"
		}
		if s.Hint == "" && n.Error != "" {
			s.Hint = n.Error
		}
	case *CameraView:
		if s.Label == "" {
			s.Label = "Camera preview"
		}
		if s.Value == "" && n.State != "" {
			s.Value = n.State
		}
		if s.Hint == "" && n.LoadErr != nil {
			s.Hint = n.LoadErr.Error()
		}
	case *Model3D:
		if s.Label == "" {
			s.Label = "3D model"
		}
		if s.Hint == "" && n.LoadErr != "" {
			s.Hint = n.LoadErr
		}
	case *QRCode:
		if s.Label == "" {
			s.Label = n.Data.Get()
		}
	case *Barcode:
		if s.Label == "" {
			s.Label = n.Data.Get()
		}
	}
	if kind == "Markdown" && s.Label == "" {
		if c, ok := b.Node().(interface{ M3() *Component }); ok {
			s.Label = c.M3().Text.Get()
		}
	}

	switch kind {
	case "TextField", "TextArea", "NumberField", "SearchBar", "OTPField", "CommandPalette":
		s.Editable = true
	}
	// A group without a name is just structure; a separator and a progress bar
	// still mean something, so they stay.
	if s.Role == "group" && s.Label == "" {
		return Semantic{}, false
	}
	return s, true
}

// SemanticID returns the stable id of a node in the platform accessibility
// tree, assigning one the first time it is asked for.
func (t *Tree) SemanticID(b *NodeBase) int {
	if t == nil || b == nil {
		return 0
	}
	if b.semanticID == 0 {
		t.semanticSeq++
		b.semanticID = t.semanticSeq
	}
	return b.semanticID
}

// semanticRole is the role a kind has when the design named none.
func semanticRole(kind string, b *NodeBase) string {
	switch kind {
	case "Button", "IconButton", "FAB", "FABMenu", "SplitButton",
		"SegmentedButton", "Chip", "MenuButton", "Accordion":
		return "button"
	case "MenuItem":
		return "menuitem"
	case "ListItem":
		return "listitem"
	case "TreeItem":
		return "treeitem"
	case "Tab":
		return "tab"
	case "Checkbox":
		return "checkbox"
	case "RadioButton":
		return "radio"
	case "Switch":
		return "switch"
	case "Slider", "Rating":
		return "slider"
	case "TextField", "TextArea", "NumberField", "SearchBar", "OTPField":
		return "textbox"
	case "Select":
		return "combobox"
	case "DateRangePicker":
		return "group"
	case "Text":
		switch r := b.Node().(*Text).Role.Get(); {
		case r == "displayLarge", r == "displayMedium", r == "displaySmall",
			r == "headlineLarge", r == "headlineMedium", r == "headlineSmall",
			r == "titleLarge", r == "titleMedium", r == "titleSmall":
			return "heading"
		}
		return "text"
	case "RichText", "Markdown":
		return "text"
	case "Image", "SVG", "QRCode", "Barcode", "Shader", "Model3D", "CameraView":
		return "image"
	case "Divider":
		return "separator"
	case "Dialog", "BottomSheet", "SideSheet", "CommandPalette":
		return "dialog"
	case "Snackbar", "Banner":
		return "alert"
	case "LinearProgress", "CircularProgress", "LoadingIndicator":
		return "progressbar"
	case "Table", "TreeTable":
		return "table"
	case "TableRow":
		return "row"
	case "TableCell":
		return "cell"
	case "TableColumn":
		return "columnheader"
	case "Menu":
		return "menu"
	case "Stepper":
		return "list"
	case "Step":
		return "listitem"
	case "LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart",
		"GaugeChart", "CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart", "SankeyChart":
		return "image"
	case "Timeline":
		return "list"
	case "TimelineItem":
		return "listitem"
	case "TransferList":
		return "listbox"
	case "Menubar":
		return "menubar"
	case "Tabs":
		return "tablist"
	case "List":
		return "list"
	case "TreeView":
		return "tree"
	case "NavigationBar", "NavigationRail", "NavigationDrawer", "Breadcrumb", "Pagination":
		return "navigation"
	case "NavigationItem":
		return "link"
	case "Kbd":
		return "text"
	case "Icon":
		// A glyph is decoration unless the design names it.
		if b.SemanticLabel() != "" {
			return "image"
		}
	}
	return ""
}

// semanticValue is what a control reads as its current value.
func semanticValue(b *NodeBase) string {
	if c := chartCoreOf(b); c != nil {
		series := len(c.Data.Series)
		if cats := c.CategoryCount(); cats > 0 {
			return strconv.Itoa(cats) + " categories, " + strconv.Itoa(series) + " series"
		}
	}
	switch n := b.Node().(type) {
	case *Select:
		if q := n.Query(); q != "" {
			return q
		}
		return n.Selected()
	case *Slider:
		return formatSemanticNumber(n.Value.Get())
	case *Rating:
		return intPairText(n.RatingValue(), " of ", n.StarCount())
	case *CommandPalette:
		return n.Text.Get()
	case *DateRangePicker:
		start, end := n.Start.Get(), n.End.Get()
		if start == "" {
			return ""
		}
		if end == "" {
			return start
		}
		return start + " – " + end
	case *LinearProgress:
		return formatSemanticNumber(n.Value.Get())
	case *CircularProgress:
		return formatSemanticNumber(n.Value.Get())
	case *NumberField:
		return n.Text.Get()
	case *TextField:
		if n.Obscure.Get() {
			// A password is never read into a platform accessibility tree.
			return ""
		}
		return n.Text.Get()
	case *SearchBar:
		return n.Text.Get()
	case *TextArea:
		return n.Text.Get()
	case *OTPField:
		return n.Value.Get()
	case *TableCell:
		if v := n.Value.Get(); v != "" {
			return v
		}
	}
	return ""
}

// intPairText builds "a mid b" with a single string allocation.
func intPairText(a int, mid string, b int) string {
	var buf [32]byte
	p := strconv.AppendInt(buf[:0], int64(a), 10)
	p = append(p, mid...)
	p = strconv.AppendInt(p, int64(b), 10)
	return string(p)
}

// formatSemanticNumber writes a control value without float noise or an
// exponent.
func formatSemanticNumber(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	if len(s) > 0 {
		for len(s) > 1 && s[len(s)-1] == '0' {
			s = s[:len(s)-1]
		}
		if s[len(s)-1] == '.' {
			s = s[:len(s)-1]
		}
	}
	return s
}

// chartCoreOf returns the shared Chart core for any chart element.
func chartCoreOf(b *NodeBase) *Chart {
	if b == nil || b.Node() == nil {
		return nil
	}
	if h, ok := b.Node().(interface{ ChartCore() *Chart }); ok {
		return h.ChartCore()
	}
	return nil
}
