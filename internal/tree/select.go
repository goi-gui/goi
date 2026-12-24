package tree

import (
	"sort"
	"strings"

	"github.com/goi-gui/goi/internal/schema"
)

// A Select is a field that opens a list of options and keeps one. The options
// are a plain string list, the way a chart's categories are, so a design can
// write them inline and an app can replace them from Go. With multiple it
// keeps several, and with searchable the typed field filters the options.
//
//	Select {
//		label:         "Country"
//		options:       ["Türkiye", "Deutschland"]
//		selectedIndex: 0
//	}
//
// The open list is painted by the select itself, outside its own box, and the
// branch floats above the siblings written after it the way a popover panel
// does. Only one select is open at a time: a press on another one closes the
// first.
type Select struct {
	Component

	// Options are the choices, in order.
	Options ListProp[string]
	// SelectedIndex is the chosen option in single mode; -1 means none, which
	// shows the placeholder.
	SelectedIndex Prop[float64]
	// Multiple keeps several choices in Indices instead of one SelectedIndex.
	Multiple Prop[bool]
	// Searchable lets the field take text and narrows the list to the options
	// that fuzzily match it.
	Searchable Prop[bool]
	// Indices holds the chosen options in multiple mode.
	Indices ListProp[float64]
	// Shown is the `open` property: whether the list is showing.
	Shown Prop[bool]
	// pinnedOpen is the state the pinned paint flags were last built from.
	pinnedOpen bool
	// Active is the row the keyboard is on while the list is open.
	Active int
	// Scroll is the first row the open list shows, for a list longer than the
	// panel.
	Scroll int
	// PanelRect is where the open list painted, in window coordinates.
	PanelRect Rect
	// VisibleRows is how many rows the panel last showed.
	VisibleRows int
}

// Select geometry. The panel is a fixed row height so the input layer can map a
// press back to a row without measuring text.
const (
	SelectRowHeight = 48.0
	SelectPanelPad  = 4.0
	SelectMaxRows   = 6
)

// Kind implements Node.
func (*Select) Kind() string { return "Select" }

func (s *Select) namedProps() []NamedProp {
	return append(s.propsExcept("Select", "options", "selectedIndex", "selectedIndices", "multiple", "searchable", "open"),
		ListPropOf(&s.NodeBase, "options", DirtyPaint, &s.Options),
		NumberProp(&s.NodeBase, "selectedIndex", DirtyLayout, &s.SelectedIndex),
		ListPropOf(&s.NodeBase, "selectedIndices", DirtyLayout, &s.Indices),
		BoolProp(&s.NodeBase, "multiple", DirtyLayout, &s.Multiple),
		BoolProp(&s.NodeBase, "searchable", DirtyLayout, &s.Searchable),
		BoolProp(&s.NodeBase, "open", DirtyLayout, &s.Shown),
	)
}

// Selected returns the chosen option, or the chosen options joined by a comma
// in multiple mode. It is what the field draws and what a screen reader reads.
func (s *Select) Selected() string {
	if s == nil {
		return ""
	}
	if s.Multiple.Get() {
		return strings.Join(s.SelectedValues(), ", ")
	}
	options := s.Options.Get()
	i := int(s.SelectedIndex.Get())
	if i < 0 || i >= len(options) {
		return ""
	}
	return options[i]
}

// SelectedIndices returns the chosen indexes in multiple mode, ascending and
// without duplicates. An index outside the options is ignored.
func (s *Select) SelectedIndices() []int {
	if s == nil || !s.Multiple.Get() {
		return nil
	}
	options := len(s.Options.Get())
	seen := make(map[int]bool, len(s.Indices.Get()))
	out := make([]int, 0, len(s.Indices.Get()))
	for _, v := range s.Indices.Get() {
		i := int(v)
		if i < 0 || i >= options || seen[i] {
			continue
		}
		seen[i] = true
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// SelectedValues returns the chosen options in multiple mode.
func (s *Select) SelectedValues() []string {
	if s == nil {
		return nil
	}
	options := s.Options.Get()
	out := make([]string, 0, len(s.Indices.Get()))
	for _, i := range s.SelectedIndices() {
		out = append(out, options[i])
	}
	return out
}

// SetSelectedIndices replaces the choice in multiple mode, dropping indexes
// outside the options and duplicates.
func (s *Select) SetSelectedIndices(list []int) {
	if s == nil || !s.Multiple.Get() {
		return
	}
	options := len(s.Options.Get())
	seen := make(map[int]bool, len(list))
	out := make([]float64, 0, len(list))
	for _, i := range list {
		if i < 0 || i >= options || seen[i] {
			continue
		}
		seen[i] = true
		out = append(out, float64(i))
	}
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	s.Indices.Set(out)
}

// ToggleIndex adds or removes one option in multiple mode, as a click on its
// row does, and fires onSelect with its index.
func (s *Select) ToggleIndex(i int) bool {
	if s == nil || !s.Multiple.Get() {
		return false
	}
	if i < 0 || i >= len(s.Options.Get()) {
		return false
	}
	list := s.SelectedIndices()
	found := -1
	for k, v := range list {
		if v == i {
			found = k
			break
		}
	}
	if found >= 0 {
		list = append(list[:found], list[found+1:]...)
	} else {
		list = append(list, i)
		sort.Ints(list)
	}
	s.SetSelectedIndices(list)
	s.Select.Emit(i)
	s.Base().MarkDirty(DirtyPaint)
	return true
}

// Query is the text typed into a searchable field, which is what the open list
// is narrowed by.
func (s *Select) Query() string {
	if s == nil || !s.Searchable.Get() {
		return ""
	}
	return s.Text.Get()
}

// Matches returns the option indexes the open list shows, in order: every
// option, or those that fuzzily match the query, best match first. Each
// whitespace-separated word of the query must be an ordered subsequence of the
// option, case-insensitively; compact and word-start matches rank ahead and
// ties keep option order.
func (s *Select) Matches() []int {
	if s == nil {
		return nil
	}
	options := s.Options.Get()
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(s.Query())))
	if len(tokens) == 0 {
		out := make([]int, len(options))
		for i := range out {
			out[i] = i
		}
		return out
	}
	type ranked struct {
		index int
		score int
	}
	matches := make([]ranked, 0, len(options))
	for i, opt := range options {
		hay := strings.ToLower(opt)
		score, match := 0, true
		for _, token := range tokens {
			s, ok := fuzzyScore(hay, token)
			if !ok {
				match = false
				break
			}
			score += s
		}
		if match {
			matches = append(matches, ranked{index: i, score: score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score < matches[j].score })
	out := make([]int, len(matches))
	for i, m := range matches {
		out[i] = m.index
	}
	return out
}

// activePos is the highlighted row's position in Matches. When the query
// filtered the active option out, the first match takes its place.
func (s *Select) activePos() int {
	list := s.Matches()
	for i, idx := range list {
		if idx == s.Active {
			return i
		}
	}
	if len(list) > 0 {
		return 0
	}
	return -1
}

// ActiveOption is the option the keyboard highlight is on, or -1 when the
// filtered list is empty.
func (s *Select) ActiveOption() int {
	if s == nil {
		return -1
	}
	list := s.Matches()
	pos := s.activePos()
	if pos < 0 {
		return -1
	}
	return list[pos]
}

// MoveActive moves the highlighted row by delta in the filtered list.
func (s *Select) MoveActive(delta int) {
	if s == nil {
		return
	}
	list := s.Matches()
	pos := s.activePos()
	if pos < 0 {
		return
	}
	pos += delta
	if pos < 0 {
		pos = 0
	}
	if pos >= len(list) {
		pos = len(list) - 1
	}
	s.Active = list[pos]
}

// PickActive picks or toggles the highlighted row, and reports whether there
// was one to pick.
func (s *Select) PickActive() bool {
	if s == nil {
		return false
	}
	list := s.Matches()
	pos := s.activePos()
	if pos < 0 {
		return false
	}
	s.Active = list[pos]
	if s.Multiple.Get() {
		return s.ToggleIndex(s.Active)
	}
	s.SelectIndex(s.Active)
	return true
}

// PinnedOpen reports the state the pinned paint flags were last built from.
func (s *Select) PinnedOpen() bool { return s.pinnedOpen }

// SetPinnedOpen records the state the pinned flags were just built from.
func (s *Select) SetPinnedOpen(open bool) { s.pinnedOpen = open }

// SetOpen opens or closes the list.
func (s *Select) SetOpen(on bool) {
	if s == nil || s.Shown.Get() == on {
		return
	}
	s.Shown.Set(on)
	// A searchable field starts each visit empty, so typing filters from the
	// first letter instead of appending to the value it showed.
	if s.Searchable.Get() {
		s.Text.Set("")
		s.Caret = 0
		s.ClearSelection()
		s.Scroll = 0
	}
	s.Active = int(s.SelectedIndex.Get())
	if s.Multiple.Get() {
		s.Active = 0
	}
	if s.Active < 0 {
		s.Active = 0
	}
	if options := len(s.Options.Get()); s.Active >= options {
		s.Active = max(options-1, 0)
	}
	if on {
		s.EnsureVisible(s.VisibleRows)
	}
	s.Base().MarkDirty(DirtyPaint)
}

// Toggle flips the list and reports the new state.
func (s *Select) Toggle() bool {
	if s == nil {
		return false
	}
	s.SetOpen(!s.Shown.Get())
	return s.Shown.Get()
}

// SelectIndex chooses an option, as a click or `id.select(2)` does: the value
// is written, the event fires with the index, and the list closes.
func (s *Select) SelectIndex(i int) {
	if s == nil {
		return
	}
	options := s.Options.Get()
	if len(options) == 0 {
		return
	}
	if i < 0 {
		i = 0
	}
	if i >= len(options) {
		i = len(options) - 1
	}
	s.SelectedIndex.Set(float64(i))
	s.Select.Emit(i)
	s.SetOpen(false)
}

// EnsureVisible scrolls the panel so the active row is inside it.
func (s *Select) EnsureVisible(rows int) {
	list := s.Matches()
	if len(list) == 0 {
		s.Scroll = 0
		return
	}
	if rows <= 0 {
		rows = SelectMaxRows
	}
	pos := s.activePos()
	if pos < s.Scroll {
		s.Scroll = pos
	}
	if pos >= s.Scroll+rows {
		s.Scroll = pos - rows + 1
	}
	if s.Scroll > max(len(list)-rows, 0) {
		s.Scroll = max(len(list)-rows, 0)
	}
	if s.Scroll < 0 {
		s.Scroll = 0
	}
}

// Panel computes the open list's box and how many rows fit in it. It hangs
// under the field, or above it when that leaves more room, and never more than
// SelectMaxRows rows tall. viewport is the window.
func (s *Select) Panel(field, viewport Rect) (Rect, int) {
	options := len(s.Matches())
	if options == 0 {
		return Rect{}, 0
	}
	fit := func(avail float64) int {
		n := int((avail - 2*SelectPanelPad) / SelectRowHeight)
		if n > SelectMaxRows {
			n = SelectMaxRows
		}
		if n > options {
			n = options
		}
		if n < 0 {
			n = 0
		}
		return n
	}
	below := viewport.Bottom() - (field.Bottom() + 4)
	above := field.Y - viewport.Y - 4
	rows := fit(below)
	y := field.Bottom() + 4
	if rows < options && fit(above) > rows {
		rows = fit(above)
		if rows < 1 {
			rows = 1
		}
		y = field.Y - 4 - (float64(rows)*SelectRowHeight + 2*SelectPanelPad)
	}
	if rows < 1 {
		rows = 1
	}
	if rows > options {
		rows = options
	}
	if s.Scroll < 0 {
		s.Scroll = 0
	}
	if s.Scroll > options-rows {
		s.Scroll = max(options-rows, 0)
	}
	s.VisibleRows = rows
	return Rect{
		X: field.X,
		Y: y,
		W: field.W,
		H: float64(rows)*SelectRowHeight + 2*SelectPanelPad,
	}, rows
}

// RowAt maps a window-space point inside the panel to an option index, or -1.
func (s *Select) RowAt(panel Rect, y float64) int {
	rows := s.VisibleRows
	if rows <= 0 {
		rows = SelectMaxRows
	}
	row := int((y - panel.Y - SelectPanelPad) / SelectRowHeight)
	if row < 0 || row >= rows {
		return -1
	}
	i := s.Scroll + row
	list := s.Matches()
	if i < 0 || i >= len(list) {
		return -1
	}
	return list[i]
}

// newSelect is the zero value of a select: no choice, closed list.
func newSelect() *Select {
	s := &Select{
		Component:     newComponent(),
		Options:       ListProp[string]{parse: listParse[string](schema.TypeString)},
		SelectedIndex: newProp(nil, "selectedIndex", DirtyLayout, -1.0),
		Multiple:      newProp(nil, "multiple", DirtyLayout, false),
		Searchable:    newProp(nil, "searchable", DirtyLayout, false),
		Indices:       ListProp[float64]{parse: listParse[float64](schema.TypeNumber)},
		Shown:         newProp(nil, "open", DirtyLayout, false),
	}
	return s
}
