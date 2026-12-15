package tree

import (
	"sort"

	"github.com/goi-gui/goi/internal/schema"
)

// TransferList is a dual-list selector: options live in a source pane on the
// leading side and, once moved, in a target pane on the trailing side. The
// selectedIndices property lists the option indexes currently in the target
// pane; both panes keep the original option order. Each pane highlights one
// row (the cursor), and the arrow buttons move that row across. A transfer
// emits Select with the moved option index.
//
// Keyboard: Up/Down walk the active pane, Left/Right switch panes, Enter or
// Space moves the highlighted row, Home/End jump to the ends.
type TransferList struct {
	Component
	Options     ListProp[string]
	Indices     ListProp[float64]
	SourceLabel Prop[string]
	TargetLabel Prop[string]

	// Runtime highlight and scroll state, owned by the input layer.
	SourceCursor int
	TargetCursor int
	SourceScroll int
	TargetScroll int
	ActivePane   int // 0 source, 1 target
}

// Kind implements Node.
func (*TransferList) Kind() string { return "TransferList" }

func (t *TransferList) namedProps() []NamedProp {
	return append(t.propsExcept("TransferList", "options", "selectedIndices", "sourceLabel", "targetLabel"),
		ListPropOf(&t.NodeBase, "options", DirtyLayout, &t.Options),
		ListPropOf(&t.NodeBase, "selectedIndices", DirtyPaint, &t.Indices),
		StringProp(&t.NodeBase, "sourceLabel", &t.SourceLabel),
		StringProp(&t.NodeBase, "targetLabel", &t.TargetLabel),
	)
}

// TransferList geometry, shared by layout, paint and input.
const (
	TransferHeader      = 36.0
	TransferRow         = 40.0
	TransferButton      = 40.0
	TransferButtonGap   = 8.0
	TransferPaneGap     = 12.0
	TransferPanePad     = 4.0
	TransferDefaultRows = 5
)

// TransferLayout is where the panes and arrow buttons sit inside a box. The
// source pane is always the one on the leading side (left in LTR, right in
// RTL); MoveToTarget and MoveToSource are the two arrow buttons, top and bottom.
type TransferLayout struct {
	SourcePane   Rect
	TargetPane   Rect
	SourceBody   Rect
	TargetBody   Rect
	MoveToTarget Rect
	MoveToSource Rect
	Rows         int
}

// TransferLayoutOf computes the dual-list geometry inside r.
func TransferLayoutOf(r Rect, rtl bool) TransferLayout {
	w := maxf(r.W, 0)
	h := maxf(r.H, 0)
	btnX := r.X + (w-TransferButton)/2
	leftX := r.X
	leftW := maxf(btnX-TransferPaneGap-leftX, 0)
	rightX := btnX + TransferButton + TransferPaneGap
	rightW := maxf(r.X+w-rightX, 0)
	leftPane := Rect{X: leftX, Y: r.Y, W: leftW, H: h}
	rightPane := Rect{X: rightX, Y: r.Y, W: rightW, H: h}
	source, target := leftPane, rightPane
	if rtl {
		source, target = rightPane, leftPane
	}
	headerH := TransferHeader
	if headerH > h {
		headerH = h
	}
	bodyY := r.Y + headerH
	bodyH := h - headerH
	if bodyH < 0 {
		bodyH = 0
	}
	bodyOf := func(p Rect) Rect {
		w := p.W - 2*TransferPanePad
		if w < 0 {
			w = 0
		}
		return Rect{X: p.X + TransferPanePad, Y: bodyY, W: w, H: bodyH}
	}
	rows := 1
	if bodyH > 0 {
		rows = int(bodyH / TransferRow)
		if rows < 1 {
			rows = 1
		}
	}
	buttonsH := 2*TransferButton + TransferButtonGap
	by := bodyY + (bodyH-buttonsH)/2
	if by < bodyY {
		by = bodyY
	}
	return TransferLayout{
		SourcePane:   source,
		TargetPane:   target,
		SourceBody:   bodyOf(source),
		TargetBody:   bodyOf(target),
		MoveToTarget: Rect{X: btnX, Y: by, W: TransferButton, H: TransferButton},
		MoveToSource: Rect{X: btnX, Y: by + TransferButton + TransferButtonGap, W: TransferButton, H: TransferButton},
		Rows:         rows,
	}
}

// SelectedIndices returns the target pane's option indexes, ascending and
// without duplicates or out-of-range values.
func (t *TransferList) SelectedIndices() []int {
	if t == nil {
		return nil
	}
	var out []int
	t.EachSelectedIndex(func(i int) { out = append(out, i) })
	return out
}

// EachSelectedIndex calls fn with each valid selected index in ascending order
// without allocating the intermediate slice and set SelectedIndices builds.
func (t *TransferList) EachSelectedIndex(fn func(int)) {
	if t == nil {
		return
	}
	n := len(t.Options.Get())
	vals := t.Indices.Get()
	if len(vals) == 0 || n == 0 {
		return
	}
	var small [16]int
	buf := small[:0]
	for _, v := range vals {
		i := int(v)
		if i < 0 || i >= n {
			continue
		}
		dup := false
		for _, x := range buf {
			if x == i {
				dup = true
				break
			}
		}
		if !dup {
			buf = append(buf, i)
		}
	}
	for i := 1; i < len(buf); i++ {
		for j := i; j > 0 && buf[j] < buf[j-1]; j-- {
			buf[j], buf[j-1] = buf[j-1], buf[j]
		}
	}
	for _, i := range buf {
		fn(i)
	}
}

// TargetIndices returns the indexes in the target pane in display order.
func (t *TransferList) TargetIndices() []int {
	var out []int
	t.EachTargetIndex(func(i int) { out = append(out, i) })
	return out
}

// EachTargetIndex calls fn for each target-pane index in option order without
// allocating the slice TargetIndices returns.
func (t *TransferList) EachTargetIndex(fn func(int)) {
	if t == nil {
		return
	}
	options := t.Options.Get()
	for i := range options {
		if t.InTarget(i) {
			fn(i)
		}
	}
}

// SourceIndices returns the indexes still in the source pane in display order.
func (t *TransferList) SourceIndices() []int {
	var out []int
	t.EachSourceIndex(func(i int) { out = append(out, i) })
	return out
}

// EachSourceIndex calls fn for each source-pane index in option order without
// allocating the slice SourceIndices returns.
func (t *TransferList) EachSourceIndex(fn func(int)) {
	if t == nil {
		return
	}
	options := t.Options.Get()
	for i := range options {
		if !t.InTarget(i) {
			fn(i)
		}
	}
}

// InTarget reports whether option index is in the target pane.
func (t *TransferList) InTarget(index int) bool {
	if t == nil {
		return false
	}
	for _, v := range t.Indices.Get() {
		if int(v) == index {
			return true
		}
	}
	return false
}

// SelectedValues returns the labels of the options in the target pane, in
// option order.
func (t *TransferList) SelectedValues() []string {
	if t == nil {
		return nil
	}
	options := t.Options.Get()
	indices := t.TargetIndices()
	out := make([]string, 0, len(indices))
	for _, i := range indices {
		if i >= 0 && i < len(options) {
			out = append(out, options[i])
		}
	}
	return out
}

// SetSelectedIndices replaces the target pane's contents, dropping invalid and
// duplicate indexes. It is safe to call from Bind and Go handlers.
func (t *TransferList) SetSelectedIndices(list []int) {
	if t == nil {
		return
	}
	n := len(t.Options.Get())
	seen := make(map[int]bool, len(list))
	out := make([]float64, 0, len(list))
	for _, i := range list {
		if i < 0 || i >= n || seen[i] {
			continue
		}
		seen[i] = true
		out = append(out, float64(i))
	}
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	t.Indices.Set(out)
}

// MoveToTarget moves one option into the target pane and emits Select with its
// index. It reports whether anything changed.
func (t *TransferList) MoveToTarget(index int) bool {
	if t == nil || index < 0 || index >= len(t.Options.Get()) || t.InTarget(index) {
		return false
	}
	sel := t.SelectedIndices()
	sel = append(sel, index)
	t.SetSelectedIndices(sel)
	t.Select.Emit(index)
	t.Base().MarkDirty(DirtyPaint)
	return true
}

// MoveToSource moves one option back into the source pane and emits Select
// with its index. It reports whether anything changed.
func (t *TransferList) MoveToSource(index int) bool {
	if t == nil || !t.InTarget(index) {
		return false
	}
	sel := t.SelectedIndices()
	out := make([]int, 0, len(sel))
	for _, i := range sel {
		if i != index {
			out = append(out, i)
		}
	}
	t.SetSelectedIndices(out)
	t.Select.Emit(index)
	t.Base().MarkDirty(DirtyPaint)
	return true
}

// CanMoveToTarget reports whether the source cursor highlights an option that
// can move across.
func (t *TransferList) CanMoveToTarget() bool {
	if t == nil {
		return false
	}
	i := t.SourceCursor
	return i >= 0 && i < len(t.Options.Get()) && !t.InTarget(i)
}

// CanMoveToSource reports whether the target cursor highlights an option that
// can move back.
func (t *TransferList) CanMoveToSource() bool {
	if t == nil {
		return false
	}
	i := t.TargetCursor
	return i >= 0 && i < len(t.Options.Get()) && t.InTarget(i)
}

// ClampScroll keeps both panes' scroll offsets inside their row counts.
func (t *TransferList) ClampScroll(rows int) {
	if t == nil {
		return
	}
	if rows < 1 {
		rows = 1
	}
	maxSrc := len(t.SourceIndices()) - rows
	if maxSrc < 0 {
		maxSrc = 0
	}
	if t.SourceScroll > maxSrc {
		t.SourceScroll = maxSrc
	}
	if t.SourceScroll < 0 {
		t.SourceScroll = 0
	}
	maxDst := len(t.TargetIndices()) - rows
	if maxDst < 0 {
		maxDst = 0
	}
	if t.TargetScroll > maxDst {
		t.TargetScroll = maxDst
	}
	if t.TargetScroll < 0 {
		t.TargetScroll = 0
	}
}

// newTransferList is the zero value of the dual list: every option starts in
// the source pane, with no highlighted row.
func newTransferList() *TransferList {
	return &TransferList{
		Component:    newComponent(),
		Options:      ListProp[string]{parse: listParse[string](schema.TypeString)},
		Indices:      ListProp[float64]{parse: listParse[float64](schema.TypeNumber)},
		SourceLabel:  newProp(nil, "sourceLabel", DirtyPaint, "Available"),
		TargetLabel:  newProp(nil, "targetLabel", DirtyPaint, "Selected"),
		SourceCursor: -1,
		TargetCursor: -1,
	}
}
