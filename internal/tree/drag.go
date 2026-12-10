package tree

// Drag returns the tree's live drag state. It is nil when the tree is nil.
func (t *Tree) Drag() *DragState {
	if t == nil {
		return nil
	}
	return &t.drag
}

// DragState is the one drag in progress. The input layer starts it, paint reads
// it for the ghost and the target highlight, and a drop clears it.
type DragState struct {
	Active bool
	// Files marks an operating-system file drag. It has no Source; Data is the
	// first path and the paths are kept by the input layer.
	Files bool

	Source Node
	Data   string
	X, Y   float64
	// GrabX and GrabY are where the pointer held the source, measured from its
	// top-left corner. The ghost sits at pointer - grab.
	GrabX, GrabY float64

	Target Node
	// Index is the insertion slot inside a target Flex, -1 when the target does
	// not lay its children in a line.
	Index int
}

// DragEvent is a drag step or a drop. A drop carries the data and the target
// slot; X and Y are in window coordinates.
type DragEvent struct {
	Data   string
	Source Node
	Target Node
	Index  int
	X, Y   float64
}

// DropFileEvent is one file an operating system dropped on the window. Target
// is nil when the drop landed outside every DropTarget, which is what a global
// Window.OnDropFile handler sees.
type DropFileEvent struct {
	Path   string
	Index  int
	X, Y   float64
	Target Node
}

// ReorderEvent is one live reorder step inside a Flex. From and To are indexes
// among the direct Draggable children, source excluded from the count.
type ReorderEvent struct {
	From, To int
}

// Draggable marks a subtree the pointer can lift. Its child is what paint copies
// for the ghost; a GestureDetector with dragHandle inside it, when present,
// is the only place a drag may start.
type Draggable struct {
	Container
	Data     Prop[string]
	Disabled Prop[bool]
	Start    Event[DragEvent]
	End      Event[DragEvent]
}

// Kind implements Node.
func (*Draggable) Kind() string { return "Draggable" }

func (d *Draggable) namedProps() []NamedProp {
	return append(d.Container.namedProps(),
		StringProp(&d.NodeBase, "data", &d.Data),
		BoolProp(&d.NodeBase, "disabled", DirtyPaint, &d.Disabled),
	)
}

// OnDragStart and OnDragEnd are the Go side of a Draggable's lifecycle.
func (d *Draggable) OnDragStart(fn func(DragEvent)) (off func()) { return d.Start.On(fn) }
func (d *Draggable) OnDragEnd(fn func(DragEvent)) (off func())   { return d.End.On(fn) }

// DropTarget is a hit area that accepts a drag. It wraps one child like a
// Stack. A linear list should use Flex's drop events instead, so it gets an
// insertion index.
type DropTarget struct {
	Container
	Accepts  Prop[string]
	Enter    Event[DragEvent]
	Leave    Event[DragEvent]
	Drop     Event[DragEvent]
	DropFile Event[DropFileEvent]
}

// Kind implements Node.
func (*DropTarget) Kind() string { return "DropTarget" }

func (d *DropTarget) namedProps() []NamedProp {
	return append(d.Container.namedProps(),
		EnumProp(&d.NodeBase, "accepts", DirtyPaint, &d.Accepts, AcceptsValues),
	)
}

// OnDragEnter, OnDragLeave and OnDrop are the Go side of a DropTarget.
func (d *DropTarget) OnDragEnter(fn func(DragEvent)) (off func()) { return d.Enter.On(fn) }
func (d *DropTarget) OnDragLeave(fn func(DragEvent)) (off func()) { return d.Leave.On(fn) }
func (d *DropTarget) OnDrop(fn func(DragEvent)) (off func())      { return d.Drop.On(fn) }
func (d *DropTarget) OnDropFile(fn func(DropFileEvent)) (off func()) {
	return d.DropFile.On(fn)
}

// AcceptsValues lists what a DropTarget or Flex accepts: an internal drag, an
// operating-system file drop, or both.
var AcceptsValues = []string{"any", "files", "all"}

// AcceptsInternal reports whether accepts admits a dragged subtree. An empty
// value is the default, internal drags.
func AcceptsInternal(accepts string) bool {
	return accepts == "" || accepts == "any" || accepts == "all"
}

// AcceptsFiles reports whether accepts admits operating-system files.
func AcceptsFiles(accepts string) bool {
	return accepts == "files" || accepts == "all"
}
