package tree

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Command is one action in a CommandPalette. Shortcut is the hint the row
// shows (such as "Ctrl+K"); bind the key itself with Window.BindShortcut.
type Command struct {
	ID       string
	Label    string
	Detail   string
	Icon     string
	Shortcut string
	Keywords string
	Run      func()
}

// CommandPalette is a modal, window-wide command launcher. It paints over the
// whole window while Shown (the `open` property), filters its commands by the
// text typed into its search field, and runs the active one on Enter or a
// click. Commands are registered from Go with SetCommands.
type CommandPalette struct {
	Component
	// Shown is the `open` property: whether the palette covers the window.
	Shown Prop[bool]
	// Active is the highlighted position in Filtered.
	Active int
	// Scroll is the first visible position in Filtered.
	Scroll int
	items  []Command
	// hays holds each command's lowered searchable text, rebuilt with items so
	// Filtered does not concatenate and lowercase every command on every frame.
	hays []string
	// lastQuery is the text Filtered was last computed for, so a query edit
	// returns the highlight to the first match.
	lastQuery string
	// design holds the Command children written in the file; their cells stay
	// live so expressions resolve every frame. added holds the commands Go
	// passed with SetCommands or AddCommands, and items is design + added.
	design []*PaletteCommand
	added  []Command
}

// PaletteCommand is one Command child of a CommandPalette, written in the
// design. Like a ChartSeries it is authoring data: adopt turns it into a
// Command and detaches it, because the palette paints its rows, not children.
type PaletteCommand struct {
	NodeBase
	Label    Prop[string]
	Detail   Prop[string]
	Icon     Prop[string]
	Shortcut Prop[string]
	Keywords Prop[string]
	Run      Event[struct{}]
	// run is the cached Command.Run that emits Run, nil when no handler is set.
	run func()
}

// Kind implements Node.
func (*PaletteCommand) Kind() string { return "Command" }

func (c *PaletteCommand) namedProps() []NamedProp {
	return append(commonProps(&c.NodeBase, 5),
		StringProp(&c.NodeBase, "label", &c.Label),
		StringProp(&c.NodeBase, "detail", &c.Detail),
		StringProp(&c.NodeBase, "icon", &c.Icon),
		StringProp(&c.NodeBase, "shortcut", &c.Shortcut),
		StringProp(&c.NodeBase, "keywords", &c.Keywords),
	)
}

func newPaletteCommand() *PaletteCommand {
	return &PaletteCommand{
		NodeBase: newNodeBase(),
		Label:    newProp(nil, "label", DirtyPaint, ""),
		Detail:   newProp(nil, "detail", DirtyPaint, ""),
		Icon:     newProp(nil, "icon", DirtyPaint, ""),
		Shortcut: newProp(nil, "shortcut", DirtyPaint, ""),
		Keywords: newProp(nil, "keywords", DirtyPaint, ""),
	}
}

// Kind implements Node.
func (*CommandPalette) Kind() string { return "CommandPalette" }

func (p *CommandPalette) namedProps() []NamedProp {
	return append(p.propsExcept("CommandPalette", "open"),
		BoolProp(&p.NodeBase, "open", DirtyPaint, &p.Shown))
}

// IsOpen reports whether the palette is showing.
func (p *CommandPalette) IsOpen() bool { return p != nil && p.Shown.Get() }

// Open shows the palette with an empty query and the first command active.
func (p *CommandPalette) Open() {
	if p == nil {
		return
	}
	p.Text.Set("")
	p.Caret = 0
	p.SelAnchor = -1
	p.TextScroll = 0
	p.ClearPreedit()
	p.ResetCaretBlink()
	p.Active, p.Scroll = 0, 0
	p.lastQuery = ""
	p.Shown.Set(true)
	p.Base().MarkDirty(DirtyPaint)
}

// Close hides the palette.
func (p *CommandPalette) Close() {
	if p == nil || !p.Shown.Get() {
		return
	}
	p.Shown.Set(false)
	p.Base().MarkDirty(DirtyPaint)
}

// Toggle opens a closed palette or closes an open one.
func (p *CommandPalette) Toggle() {
	if p == nil {
		return
	}
	if p.Shown.Get() {
		p.Close()
	} else {
		p.Open()
	}
}

// SetCommands replaces the palette's commands and resets its selection. A
// palette whose file declares Command children hands the list over to Go here;
// AddCommands keeps them and appends.
func (p *CommandPalette) SetCommands(cmds ...Command) {
	if p == nil {
		return
	}
	p.design = nil
	p.added = append([]Command(nil), cmds...)
	p.items = append([]Command(nil), cmds...)
	p.hays = p.hays[:0]
	for _, cmd := range cmds {
		p.hays = append(p.hays, commandHay(cmd))
	}
	p.Active, p.Scroll = 0, 0
	p.lastQuery = ""
	p.Base().MarkDirty(DirtyPaint)
}

// AddCommands appends commands after the ones the design and earlier calls
// already put in the list.
func (p *CommandPalette) AddCommands(cmds ...Command) {
	if p == nil {
		return
	}
	p.added = append(p.added, cmds...)
	p.syncCommands()
}

// adopt turns the Command children a design declared into the palette's
// commands and detaches them, so layout, paint and lookups never see them. The
// nodes stay as sources because their cells may be expressions, so the list is
// rebuilt as they resolve.
func (p *CommandPalette) adopt(t *Tree) error {
	for _, k := range p.kids {
		c, ok := k.Node().(*PaletteCommand)
		if !ok {
			return fmt.Errorf("CommandPalette children must be Command, not %s", k.Node().Kind())
		}
		p.design = append(p.design, c)
	}
	for _, c := range p.design {
		if c.Run.Len() > 0 {
			c := c
			c.run = func() { c.Run.Emit(struct{}{}) }
		}
		t.retain(c.Base())
	}
	for _, k := range append([]*NodeBase(nil), p.kids...) {
		t.Remove(k.node)
	}
	p.syncCommands()
	if p.designDynamic() {
		t.dynamicPalettes = append(t.dynamicPalettes, p)
	}
	return nil
}

// designDynamic reports whether any design Command cell is an expression, so
// the palette has to rebuild its list after the frame's expression pass.
func (p *CommandPalette) designDynamic() bool {
	for _, c := range p.design {
		for _, name := range []string{"label", "detail", "icon", "shortcut", "keywords"} {
			if _, ok := c.Base().exprSpecFor(name); ok {
				return true
			}
		}
	}
	return false
}

// syncCommands rebuilds the effective command list from the design's Command
// children and the commands Go added. An unchanged rebuild costs one comparison
// and schedules no repaint.
func (p *CommandPalette) syncCommands() {
	if p == nil {
		return
	}
	items := make([]Command, 0, len(p.design)+len(p.added))
	for _, c := range p.design {
		items = append(items, Command{
			ID:       c.Base().id,
			Label:    c.Label.Get(),
			Detail:   c.Detail.Get(),
			Icon:     c.Icon.Get(),
			Shortcut: c.Shortcut.Get(),
			Keywords: c.Keywords.Get(),
			Run:      c.run,
		})
	}
	items = append(items, p.added...)
	if sameCommands(p.items, items) {
		return
	}
	p.items = items
	p.hays = p.hays[:0]
	for _, cmd := range items {
		p.hays = append(p.hays, commandHay(cmd))
	}
	p.Base().MarkDirty(DirtyPaint)
}

// sameCommands reports whether two command lists carry the same row data. The
// handler is compared by presence: a design command keeps its cached closure
// and Go appends replace the whole entry when they change.
func sameCommands(cur, next []Command) bool {
	if len(cur) != len(next) {
		return false
	}
	for i := range cur {
		a, b := cur[i], next[i]
		if a.ID != b.ID || a.Label != b.Label || a.Detail != b.Detail ||
			a.Icon != b.Icon || a.Shortcut != b.Shortcut || a.Keywords != b.Keywords ||
			(a.Run == nil) != (b.Run == nil) {
			return false
		}
	}
	return true
}

// CommandCount reports how many commands are registered.
func (p *CommandPalette) CommandCount() int {
	if p == nil {
		return 0
	}
	return len(p.items)
}

// CommandAt returns the command at an index into the registered list.
func (p *CommandPalette) CommandAt(i int) (Command, bool) {
	if p == nil || i < 0 || i >= len(p.items) {
		return Command{}, false
	}
	return p.items[i], true
}

// Filtered returns the indexes of the commands that match the query, best
// match first. Matching is fuzzy and case-insensitive: every whitespace-
// separated word of the query has to be a subsequence of the command's label,
// detail, ID or keywords. Exact and consecutive matches, and matches at word
// starts, rank ahead of scattered ones; ties keep registration order. A query
// change resets the highlight and scroll.
func (p *CommandPalette) Filtered() []int {
	if p == nil {
		return nil
	}
	query := strings.ToLower(strings.TrimSpace(p.Text.Get()))
	if query != p.lastQuery {
		p.lastQuery = query
		p.Active, p.Scroll = 0, 0
	}
	tokens := strings.Fields(query)
	type ranked struct {
		index int
		score int
	}
	matches := make([]ranked, 0, len(p.items))
	for i := range p.items {
		if len(tokens) == 0 {
			matches = append(matches, ranked{index: i})
			continue
		}
		hay := p.hays[i]
		score := 0
		match := true
		for _, t := range tokens {
			s, ok := fuzzyScore(hay, t)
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

// fuzzyScore matches token as an ordered subsequence of one of hay's fields
// and returns a lower-is-better score: later first characters and wider gaps
// cost, word starts and adjacent runs help. Fields are newline-separated so a
// token cannot be spread across the label, detail, id and keywords.
func fuzzyScore(hay, token string) (int, bool) {
	for base := 0; base <= len(hay); {
		end := strings.IndexByte(hay[base:], '\n')
		if end < 0 {
			end = len(hay)
		} else {
			end += base
		}
		if score, ok := fuzzyScoreField(hay[base:end], token); ok {
			return score, true
		}
		if end == len(hay) {
			break
		}
		base = end + 1
	}
	return 0, false
}

func fuzzyScoreField(field, token string) (int, bool) {
	score, start, prevEnd := 0, 0, -1
	for _, want := range token {
		found := -1
		for i := start; i < len(field); {
			r, size := utf8.DecodeRuneInString(field[i:])
			if r == want {
				found = i
				start = i + size
				break
			}
			i += size
		}
		if found < 0 {
			return 0, false
		}
		if prevEnd < 0 {
			score += found
		} else if gap := found - prevEnd; gap > 0 {
			score += gap + 1
		}
		if wordStart(field, found) {
			score -= 3
		}
		prevEnd = start
	}
	return score, true
}

// wordStart reports whether at begins a word in hay, so prefixes and initials
// score ahead of letters found in the middle of a word.
func wordStart(hay string, at int) bool {
	if at <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(hay[:at])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// commandHay is the lower-cased searchable text of a command, one field per
// newline so fuzzy matching stays within each.
func commandHay(cmd Command) string {
	return strings.ToLower(cmd.Label + "\n" + cmd.Detail + "\n" + cmd.ID + "\n" + cmd.Keywords)
}

// Sync clamps the highlight and scroll to the filtered list and returns it.
func (p *CommandPalette) Sync() []int {
	list := p.Filtered()
	if len(list) == 0 {
		p.Active, p.Scroll = 0, 0
		return list
	}
	if p.Active < 0 {
		p.Active = 0
	}
	if p.Active >= len(list) {
		p.Active = len(list) - 1
	}
	if p.Scroll < 0 {
		p.Scroll = 0
	}
	if p.Scroll > p.Active {
		p.Scroll = p.Active
	}
	return list
}

// MoveActive moves the highlight by delta positions and scrolls the window of
// visible rows to keep it in view.
func (p *CommandPalette) MoveActive(delta, visible int) {
	list := p.Sync()
	if len(list) == 0 {
		return
	}
	p.Active += delta
	if p.Active < 0 {
		p.Active = 0
	}
	if p.Active >= len(list) {
		p.Active = len(list) - 1
	}
	if visible < 1 {
		visible = 1
	}
	if p.Active < p.Scroll {
		p.Scroll = p.Active
	}
	if p.Active >= p.Scroll+visible {
		p.Scroll = p.Active - visible + 1
	}
	p.Base().MarkDirty(DirtyPaint)
}

// ActiveCommand returns the command the highlight is on.
func (p *CommandPalette) ActiveCommand() (Command, bool) {
	list := p.Sync()
	if p.Active < 0 || p.Active >= len(list) {
		return Command{}, false
	}
	return p.CommandAt(list[p.Active])
}

// OpenCommandPalette returns the visible palette whose open property is set,
// or nil. It is the modal layer paint and input draw above everything else.
func OpenCommandPalette(t *Tree) *CommandPalette {
	if t == nil {
		return nil
	}
	var out *CommandPalette
	t.Walk(func(n Node) {
		if out != nil {
			return
		}
		if p, ok := n.(*CommandPalette); ok && p.Shown.Get() && p.Visible() {
			out = p
		}
	})
	return out
}
