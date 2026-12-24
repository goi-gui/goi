package m3

import "github.com/goi-gui/goi/internal/pager"

// Measurer reports the advance size of a string.
type Measurer func(s string, size float64, weight int) (w, h float64)

// Metrics is the intrinsic size and content inset of one component.
//
// FillW/FillH mean "take the space you are given" rather than hugging content;
// layout uses them for bars, sheets and dividers.
type Metrics struct {
	W, H                     float64
	FillW, FillH             bool
	Top, Right, Bottom, Left float64 // content inset for child nodes
}

// labelStyle returns the type role a component uses for its label.
func labelStyle(kind string) TextStyle {
	t := typeScale
	switch kind {
	case "Button", "Chip", "SegmentedButton", "SplitButton", "MenuItem", "Tab", "FAB", "Badge":
		if kind == "Tab" {
			return t.TitleSmall
		}
		if kind == "Badge" {
			return t.LabelSmall
		}
		return t.LabelLarge
	case "ListItem", "TextField", "SearchBar", "Checkbox", "RadioButton", "Switch":
		return t.BodyLarge
	case "MenuButton":
		return t.LabelLarge
	case "Snackbar", "Tooltip":
		if kind == "Tooltip" {
			return t.BodySmall
		}
		return t.BodyMedium
	case "TopAppBar", "Dialog":
		if kind == "Dialog" {
			return t.HeadlineSmall
		}
		return t.TitleLarge
	case "Card", "NavigationDrawer", "BottomSheet", "SideSheet":
		if kind == "Card" {
			return t.TitleMedium
		}
		return t.TitleLarge
	case "DatePicker", "TimePicker", "ColorPicker":
		return t.LabelMedium
	}
	return t.BodyMedium
}

// labelWidth measures a component label.
func labelWidth(m Measurer, kind, s string) float64 {
	if m == nil || s == "" {
		return 0
	}
	st := labelStyle(kind)
	w, _ := m(s, st.Size, st.Weight)
	return w
}

// styledLabelWidth measures a label whose role, size or weight the design
// overrode, as a Button's text properties can.
func styledLabelWidth(m Measurer, kind, s, role string, fontSize, weight float64) float64 {
	if m == nil || s == "" {
		return 0
	}
	st := labelStyle(kind)
	if role != "" {
		st = RoleStyle(role)
	}
	if fontSize > 0 {
		st.Size = fontSize
	}
	if weight > 0 {
		st.Weight = int(weight)
	}
	w, _ := m(s, st.Size, st.Weight)
	return w
}

// MetricsFor computes the intrinsic size and content inset of a component.
// A nil measurer falls back to an estimate, which keeps headless tests stable.
func MetricsFor(kind string, c *ComponentView, m Measurer) Metrics {
	if m == nil {
		m = func(s string, size float64, weight int) (float64, float64) {
			return float64(len([]rune(s))) * size * 0.55, size * 1.2
		}
	}
	label := c.Label
	text := c.Text
	hasIcon := c.Icon != ""
	iconGap := 8.0
	iconW := 18.0

	// w adds an icon's width and gap when the component shows one.
	withIcon := func(w float64) float64 {
		if hasIcon {
			return w + iconW + iconGap
		}
		return w
	}

	switch kind {
	case "Button":
		lw := styledLabelWidth(m, kind, label, c.LabelRole, c.LabelFontSize, c.LabelWeight)
		pad := 24.0
		if c.Variant == "text" {
			pad = 12
		}
		w := lw + pad*2
		gap := c.Gap
		if c.Icon != "" {
			size := c.LeadingIconSize
			if size <= 0 {
				size = 18
			}
			w += size + gap
		} else if c.LeadingSlot {
			w += 24 + gap
		}
		if c.Trailing != "" {
			size := c.TrailingIconSize
			if size <= 0 {
				size = 18
			}
			w += size + gap
		} else if c.TrailingSlot {
			w += 24 + gap
		}
		return Metrics{W: w, H: 40}
	case "IconButton":
		return Metrics{W: 40, H: 40}
	case "FAB":
		if label != "" {
			// Extended: 20dp on each end, the 24dp icon and a 12dp gap when
			// there is one, and nothing where the icon would be otherwise.
			lw := labelWidth(m, kind, label)
			w := 20 + lw + 20
			if hasIcon {
				w += 24 + 12
			}
			return Metrics{W: w, H: 56}
		}
		return Metrics{W: 56, H: 56}
	case "FABMenu", "Toolbar":
		if kind == "Toolbar" {
			// The pill is 40dp tall inside a 64dp box, so the actions get 12dp
			// of padding on every side instead of touching the rounded edge.
			return Metrics{W: 0, H: 64, Top: 12, Right: 12, Bottom: 12, Left: 12}
		}
		return Metrics{W: 56, H: 56}
	case "SplitButton":
		lw := labelWidth(m, kind, label)
		return Metrics{W: withIcon(lw) + 24 + 40 + 8, H: 40}
	case "SegmentedButton":
		lw := labelWidth(m, kind, label)
		w := lw + 24
		if c.Selected || hasIcon {
			w += 8
			if c.Selected && !hasIcon {
				w += 18
			}
		}
		return Metrics{W: maxf(w, 48), H: 40}
	case "Chip":
		lw := labelWidth(m, kind, label)
		// 16dp at each end. A leading icon — or the check a selected chip
		// shows in its place — moves the text 18dp right, and a trailing icon
		// takes the same 18dp back on the other side.
		w := lw + 32
		if hasIcon || c.Selected {
			w += 18
		}
		if c.Trailing != "" {
			w += 18
		}
		return Metrics{W: w, H: 32}
	case "Badge":
		if label == "" {
			return Metrics{W: 6, H: 6}
		}
		return Metrics{W: maxf(labelWidth(m, kind, label)+8, 16), H: 16}
	case "Kbd":
		keys := KbdKeys(c.Keys)
		if len(keys) == 0 {
			return Metrics{}
		}
		st := typeScale.LabelMedium
		w := 0.0
		for i, key := range keys {
			if i > 0 {
				w += KbdGap
			}
			kw := KbdGlyphSize
			if KbdGlyph(key) == "" {
				kw, _ = m(key, st.Size, st.Weight)
			}
			w += KbdKeyWidth(kw)
		}
		return Metrics{W: w, H: KbdKeyHeight}
	case "Checkbox":
		return Metrics{W: withLabel(18, 8, labelWidth(m, kind, label)), H: 18}
	case "RadioButton":
		return Metrics{W: withLabel(20, 8, labelWidth(m, kind, label)), H: 20}
	case "Switch":
		return Metrics{W: withLabel(52, 8, styledLabelWidth(m, kind, label, c.LabelRole, c.LabelFontSize, c.LabelWeight)), H: 32}
	case "Slider":
		if c.Orientation == "vertical" {
			return Metrics{W: 44, H: 200}
		}
		return Metrics{W: 200, H: 44}
	case "TextField", "NumberField", "Select":
		_ = text
		// Supporting text is drawn under the box, so the field asks for its
		// line: a column would otherwise start the next field over it.
		h := 56.0
		if c.Supporting != "" {
			h += 20
		}
		return Metrics{W: 200, H: h}
	case "SearchBar":
		return Metrics{W: 360, H: 56}
	case "Tooltip":
		// The bubble is an overlay, not flow: the box is exactly the child it
		// floats above, so the text does not widen anything.
		return Metrics{}
	case "Card":
		return Metrics{W: 200, H: 0, Top: 16, Right: 16, Bottom: 16, Left: 16}
	case "Dialog":
		top := 24.0
		if label != "" {
			top += 32
		}
		if c.Supporting != "" {
			top += 8
		}
		return Metrics{W: 328, Top: top, Right: 24, Bottom: 24, Left: 24}
	case "BottomSheet":
		return Metrics{W: 0, H: 0, FillW: true, Top: 72, Right: 24, Bottom: 24, Left: 24}
	case "SideSheet":
		return Metrics{W: 320, FillH: true, Top: 72, Right: 16, Bottom: 16, Left: 16}
	case "Divider":
		if c.Variant == "vertical" {
			return Metrics{W: 1, FillH: true}
		}
		return Metrics{W: 0, H: 1, FillW: true}
	case "List":
		return Metrics{W: 0, FillW: true}
	case "Audio":
		// A player is one control bar wide and one bar tall.
		return Metrics{W: 320, H: 48, FillW: true}
	case "Video":
		// 16:9 by default, so a design that only sets a width still gets a
		// sensible box.
		return Metrics{W: 320, H: 180, FillW: true}
	case "LineChart", "AreaChart", "BarChart", "PieChart", "ScatterChart", "RadarChart", "GaugeChart",
		"CandlestickChart", "HeatmapChart", "FunnelChart", "TreemapChart", "SankeyChart":
		// A chart fills the width it is given and keeps a readable height,
		// which a design overrides with an explicit one. The intrinsic width is
		// what it asks for inside a Row, where `flex` splits the space.
		return Metrics{W: 240, H: 220, FillW: true}
	case "Map":
		// A map fills its width like a chart; the design usually gives it a
		// height, and 220 is the readable default when it does not.
		return Metrics{W: 240, H: 220, FillW: true}
	case "ListItem":
		h := 56.0
		if c.Supporting != "" {
			h = 72
		}
		return Metrics{W: 0, H: h, FillW: true, Left: 16, Right: 16}
	case "Menu":
		// An empty menu is still wide enough for its rows' 16dp insets and a
		// 112dp content column.
		return Metrics{W: 112 + 24, FillW: false}
	case "Menubar":
		return Metrics{W: 0, H: 40, FillW: true}
	case "MenuButton":
		return Metrics{W: labelWidth(m, kind, label) + 32, H: 40}
	case "CommandPalette":
		return Metrics{}
	case "MenuItem":
		return Metrics{W: labelWidth(m, kind, label) + 60, H: 48}
	case "Snackbar":
		w := labelWidth(m, kind, label) + 48
		if c.Action != "" {
			w += labelWidth(m, kind, c.Action) + 24
		}
		return Metrics{W: w, H: 48}
	case "Rating":
		n := int(c.Stars)
		if n < 1 {
			n = 1
		}
		return Metrics{
			W: float64(n)*24 + float64(n-1)*4,
			H: 24,
		}
	case "Pagination":
		n := pager.Count(int(c.Pages), int(c.Page))
		return Metrics{
			W: float64(n)*40 + float64(n-1)*4,
			H: 40,
		}
	case "Accordion":
		h := 56.0
		if c.Supporting != "" {
			h = 72
		}
		return Metrics{Top: h}
	case "Banner":
		if c.Supporting != "" {
			return Metrics{W: 0, H: 76, FillW: true}
		}
		return Metrics{W: 0, H: 56, FillW: true}
	case "TopAppBar":
		return Metrics{W: 0, H: 64, FillW: true}
	case "NavigationBar":
		return Metrics{W: 0, H: 80, FillW: true}
	case "NavigationRail":
		return Metrics{W: 80, H: 0, FillH: true}
	case "NavigationDrawer":
		top := 16.0
		if label != "" {
			top += 40
		}
		return Metrics{W: 360, FillH: true, Top: top, Left: 12, Right: 12}
	case "NavigationItem":
		return Metrics{W: 0, H: 64, FillW: true, Top: 12, Bottom: 12}
	case "Tabs":
		// Primary tabs stack an icon over the label; secondary ones are the
		// shorter, text-only bar.
		if c.Variant == "primary" {
			return Metrics{W: 0, H: 64, FillW: true}
		}
		return Metrics{W: 0, H: 48, FillW: true}
	case "LinearProgress":
		// A wavy bar is a ribbon, so it needs the room the wave's own height
		// takes; the paint pass scales it down if a design pins a smaller box.
		if c.Variant == "wavy" {
			return Metrics{W: 0, H: waveHeight(c.Thickness, 6), FillW: true}
		}
		return Metrics{W: 0, H: strokeOr(c.Thickness, 4), FillW: true}
	case "CircularProgress":
		return Metrics{W: 48, H: 48}
	case "LoadingIndicator":
		return Metrics{W: 48, H: 48}
	case "Icon":
		// The M3 glyph size; `size` or width/height in the design override it.
		return Metrics{W: 24, H: 24}
	case "TextArea":
		// Three lines is the usual resting height for a multiline field; a
		// design that wants more sets height itself. Supporting text is drawn
		// under the box, so it reserves its line too.
		h := 132.0
		if c.Supporting != "" {
			h += 20
		}
		return Metrics{W: 0, H: h, FillW: true}
	case "Terminal":
		// A terminal has no content of its own to measure; this is the size a
		// design gets when it leaves width and height out.
		return Metrics{W: 640, H: 360}
	case "Code":
		// Height follows the hard line breaks, since a code block does not
		// wrap: what is counted here is exactly what the painter draws.
		lines := 1
		for i := 0; i < len(text); i++ {
			if text[i] == '\n' {
				lines++
			}
		}
		return Metrics{W: 0, H: float64(lines)*20.15 + 24, FillW: true}
	case "Markdown":
		// The document's blocks are real children, so the height is their sum
		// and the width is whatever the design gives it.
		return Metrics{W: 0, H: 0, FillW: true}
	case "DatePicker":
		return Metrics{W: 328, H: 400, Top: 56, Right: 24, Bottom: 24, Left: 24}
	case "TimePicker":
		// A dial needs the clock below the fields; the input variant is only the
		// header and the actions.
		h := 420.0
		if c.Variant == "input" {
			h = 188
		}
		return Metrics{W: 328, H: h, Top: 56, Right: 24, Bottom: 24, Left: 24}
	case "ColorPicker":
		return Metrics{W: 328, H: 392, Top: 56, Right: 24, Bottom: 24, Left: 24}
	case "Carousel":
		return Metrics{W: 0, H: 200, FillW: true}
	case "CarouselItem":
		// A carousel card is wider than tall; the carousel stretches its height
		// to the strip.
		return Metrics{W: 180, H: 200}
	}
	return Metrics{W: 0, H: 0}
}

// ComponentView is the subset of node state metrics need. It keeps m3 free of
// an import cycle with tree.
type ComponentView struct {
	Label, Supporting, Text, Placeholder  string
	Keys                                  string
	Action                                string
	Page, Pages                           float64
	Stars                                 float64
	Icon, Trailing, Variant               string
	Thickness                             float64
	Disabled, Checked, Selected, Expanded bool
	Value, Min, Max, Step                 float64
	Spacing                               float64
	CrossAlign, MainAlign, Orientation    string
	LabelRole                             string
	LabelFontSize, LabelWeight            float64
	LeadingIconSize, TrailingIconSize     float64
	// Gap is a Button's icon/label gap; LeadingSlot and TrailingSlot say the
	// button fills that end from a $leading/$trailing body rather than a glyph.
	Gap                       float64
	LeadingSlot, TrailingSlot bool
}

// strokeOr is a stroke width with the component's own fallback.
func strokeOr(v, def float64) float64 {
	if v > 0 {
		return v
	}
	return def
}

// waveHeight is the box a wavy bar needs: the ribbon is the stroke plus the
// amplitude above and below it, which is three quarters of the stroke.
func waveHeight(thickness, def float64) float64 {
	return strokeOr(thickness, def) * 1.75
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// withLabel adds the gap and label width to a control's own width.
func withLabel(control, gap, label float64) float64 {
	if label <= 0 {
		return control
	}
	return control + gap + label
}
