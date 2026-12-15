package tree

import "strings"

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

// SetCommands replaces the palette's commands and resets its selection.
func (p *CommandPalette) SetCommands(cmds ...Command) {
	if p == nil {
		return
	}
	p.items = append(p.items[:0], cmds...)
	p.hays = p.hays[:0]
	for _, cmd := range cmds {
		p.hays = append(p.hays, commandHay(cmd))
	}
	p.Active, p.Scroll = 0, 0
	p.lastQuery = ""
	p.Base().MarkDirty(DirtyPaint)
}

// AddCommands appends commands to the palette.
func (p *CommandPalette) AddCommands(cmds ...Command) {
	if p == nil {
		return
	}
	for _, cmd := range cmds {
		p.items = append(p.items, cmd)
		p.hays = append(p.hays, commandHay(cmd))
	}
	p.Base().MarkDirty(DirtyPaint)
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

// Filtered returns the indexes of the commands that match the query, in
// registration order. Every whitespace-separated word of the query has to
// appear in the label, detail, ID or keywords, case-insensitively. A query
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
	out := make([]int, 0, len(p.items))
	for i := range p.items {
		if len(tokens) == 0 {
			out = append(out, i)
			continue
		}
		hay := p.hays[i]
		match := true
		for _, t := range tokens {
			if !strings.Contains(hay, t) {
				match = false
				break
			}
		}
		if match {
			out = append(out, i)
		}
	}
	return out
}

// commandHay is the lower-cased searchable text of a command.
func commandHay(cmd Command) string {
	return strings.ToLower(cmd.Label + " " + cmd.Detail + " " + cmd.ID + " " + cmd.Keywords)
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
