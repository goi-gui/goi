package tree

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/componentdef"
	"github.com/goi-gui/goi/internal/i18n"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// Tree is a live node tree plus its id index.
type Tree struct {
	Root *Window
	ids  map[string]Node
	// instances finds the node a fragment instance was built from, so setup can
	// resolve the props that instance passed.
	instances map[string]*NodeBase
	// modifierNodes lists the nodes with at least one responsive, conditional
	// or state value, which the frame pass evaluates.
	modifierNodes []*NodeBase
	// exprNodes lists the nodes with at least one expression property, which
	// includes a node whose only expression is a conditional modifier.
	exprNodes []*NodeBase
	// colorNodes lists the nodes with at least one role-valued color,
	// shadowNodes the ones whose shadow names a role, and gradientNodes the
	// ones whose gradient stops do.
	colorNodes    []*NodeBase
	shadowNodes   []*NodeBase
	gradientNodes []*NodeBase
	// enterExitNodes lists the nodes with an in or out effect, which the frame
	// pass watches for visibility changes and steps while one runs.
	enterExitNodes []*NodeBase
	// accordions lists the accordions whose open share the frame steps while
	// expanded changes; a removed one is pruned on the next step.
	accordions []*Accordion
	// drawers lists the drawer wrappers whose slide the frame steps; a removed
	// one is pruned on the next step.
	drawers []*DrawerWrapper
	// routers lists the routers whose swipe snap the frame steps.
	routers []*Router
	// semanticSeq assigns the stable ids an accessibility tree exposes.
	semanticSeq int
	// removeOnExit collects nodes whose out finished on the frame it ended, so
	// the effect walk is not mutated while it runs.
	removeOnExit []*NodeBase
	// flipPending lists keyed rows a fill moved, waiting for the layout that
	// puts them in their new slot; flipActive lists the slides still running.
	flipPending []*NodeBase
	flipActive  []*NodeBase
	// drag is the one drag in progress, shared by input, paint and the drop
	// target hit-test.
	drag DragState
	// scrollEpoch advances once per paint pass, so a scroll container measures
	// its content extent once instead of once per child.
	scrollEpoch uint64
	// layoutDepth is positive while the layout engine walks the tree; scroll
	// extents are not cached mid-layout because bounds are still moving.
	layoutDepth int
	// maxShadow is the deepest shadow the design wrote, and a floor that covers
	// a component's M3 elevation. The paint cull adds it to a node's box before
	// deciding the node is offscreen.
	maxShadow float64
	// fragInst is the fragment instance the builder is inside, fragRow marks it
	// per-row (so a nested fragment gets its own copy), and instSeq numbers
	// those copies.
	fragInst string
	fragRow  bool
	instSeq  int
	// suppressHooks keeps buildRow quiet while OnEach replays a hook over the
	// rows that already exist, so one registration does not run it twice.
	suppressHooks bool
	// virtualScroll marks a refill caused by a window moving, not by data, so
	// the rows that enter the window do not replay their in effect.
	virtualScroll bool
	// quiet suppresses the dirty hook while a layout pass refills a window: the
	// pass that is already running will place the new rows, so asking for
	// another frame there would paint an identical one.
	quiet bool
	// syncDone marks that the effect pass has run at least once. A data fill
	// before the first frame is the startup state, not an insertion, so it
	// must not play an in effect.
	syncDone bool
	// reducedMotion turns every framework animation into a hard cut and stops
	// the decorative loops (waves, shimmers, loading shapes).
	reducedMotion bool
	// viewW and viewH are the last viewport in logical pixels, so an expression
	// can read window.width and window.height. modifierW is the width the last
	// breakpoint pass used; layout may measure at another width in a test, so
	// the two cannot share a field.
	viewW, viewH float64
	modifierW    float64
	// mode is the resolved scheme's light/dark mood, so `app.mode` and
	// `app.dark` follow any registered theme, not only one literally named
	// "dark". modeSet marks that the driver resolved it; before that a tree
	// reads the theme's name.
	mode    Mode
	modeSet bool
	// systemMode is the desktop's preference, or ModeUnknown when the platform
	// does not report one. A design follows it with `theme: app.systemMode`.
	systemMode Mode
	// systemLanguage is the desktop's preferred language code, read once at
	// startup and again on a locale change. `app.systemLanguage` exposes it.
	systemLanguage string
	// textScale is the phone's font-size setting, 1 when it has none. A design
	// reads it as `app.textScale` and can size its type from it; the framework
	// draws its own text at the sizes it always did.
	textScale float64
	// i18n is the design's catalog, nil when the app ships no i18n folder. The
	// language pair follows it: an empty code means "use systemLanguage", which
	// is why both defaults need no startup write.
	i18n             *i18n.Bundle
	language         string
	fallbackLanguage string
	// evalSeen is the scratch reference chain of an expression pass, so
	// evaluating one costs no allocation.
	evalSeen []refKey
	// cloning is set while a loop row is built: ids stay on the nodes so an app
	// can find them, but they are not registered, because another row would
	// otherwise collide with the same names.
	cloning bool
	// conds holds the arms of every {#if} block, in build order, so the frame
	// loop can toggle their visibility.
	conds []*condBranch
	// condDone memoizes the condition pass per frame without allocating a map
	// each time.
	condDone map[*condBranch]bool
	// vars holds the `data` values an app set with SetData. dataVersion counts
	// writes, so a setup scope only refreshes its store fields when one changed.
	vars        map[string]any
	dataVersion uint64
	// structureVersion counts node additions and removals, so a per-frame sync
	// pass can skip walking a tree whose shape has not changed.
	structureVersion uint64
	// watchSet holds the Go-side watchers on store fields, allocated only when
	// an app registers one.
	watchSet *watchState
	// roleCharts lists the charts whose series colours name a role, so the
	// colour pass can resolve them; a list has no cell of its own.
	roleCharts []*Chart
	// dynamicCharts lists the charts whose data reads a store field or an
	// expression, so the frame loop can rebuild them once those are resolved.
	dynamicCharts []*Chart
	// dynamicPalettes lists the palettes whose design Command cells are
	// expressions, so the frame loop can refresh their command lists.
	dynamicPalettes []*CommandPalette
	// retained holds detached authoring nodes whose expressions still have to
	// resolve, so prune keeps them in exprNodes.
	retained map[*NodeBase]struct{}
	// eachs lists the {#each} blocks, so setting a list rebuilds the blocks
	// that walk it.
	eachs []*eachBlock
	// eachHooks lists the app callbacks that run for every built row.
	eachHooks map[string][]func(Node, any)
	// scope is the loop scope during a build, nil outside an {#each} arm.
	scope *scope
	// loop is the iteration being built, nil outside an {#each} row. It collects
	// the direct nodes and continue/break markers of that iteration.
	loop *loopBuild
	// transitionNodes holds nodes with a live transition, so the frame loop
	// advances only the nodes that need it.
	transitionNodes []*NodeBase
	// heroPrev and heroNow record the visible Heroes of the previous and
	// current painted frame; heroFlights keeps the tags currently flying.
	heroPrev    map[string]heroSnapshot
	heroNow     map[string]heroSnapshot
	heroFlights map[string]*HeroFlight
	// building is true while a tree or a loop row is being built. The first
	// literal value of a transitioned property must not animate in from a
	// default or a responsive base.
	building bool
	// dataErr is the first error a data fill hit, reported to the app.
	dataErr error
	// stores holds the store declarations the tree can resolve, keyed by name.
	stores map[string]*syntax.DataStore
	// handlers holds the Go functions a design's store blocks declare.
	handlers *Handlers
	// report receives runtime errors, when the app supplied Hooks.Error.
	report func(error)
	// warn receives recoverable problems, when the app supplied Hooks.Warn.
	warn func(string)
	// setup resolves a file's setup block, when the app supplied Hooks.Setup.
	setup func(string, string) SetupScope
	// setupHas answers whether a name is a setup value or function without
	// creating an instance.
	setupHas func(src, name string) (value, function bool)
	// visibility reports a fragment's shown state to the setup registry.
	visibility func(src, scope string, visible bool)
	// scopeRoots finds the root node of each fragment instance and
	// scopeVisible remembers the last reported state.
	scopeRoots   map[string]*NodeBase
	scopeVisible map[string]bool
	// post queues work on the UI goroutine for a Terminal reader.
	post func(func())
	// window runs a window control a design called through an event.
	window func(string, []any) bool
}

// Post runs fn on the UI goroutine. It is the tree's side of a reader that
// lives on another goroutine; without a hook it runs fn immediately.
func (t *Tree) Post(fn func()) {
	if fn == nil {
		return
	}
	if t != nil && t.post != nil {
		t.post(fn)
		return
	}
	fn()
}

// ByID returns the node with the given id.
func (t *Tree) ByID(id string) (Node, bool) {
	n, ok := t.ids[id]
	return n, ok
}

// IDs returns the number of indexed ids.
func (t *Tree) IDs() int { return len(t.ids) }

// All returns every node, parents before children.
// All returns every node in the tree, root first. It allocates, so it is for
// tests and one-off work; Walk is the per-frame variant.
func (t *Tree) All() []Node {
	var out []Node
	var walk func(*NodeBase)
	walk = func(b *NodeBase) {
		out = append(out, b.node)
		for _, c := range b.kids {
			walk(c)
		}
	}
	walk(&t.Root.NodeBase)
	return out
}

// Walk calls fn for every node, root first, without building a slice. Use it
// where All would run every frame or every pointer move: a hover update or a
// tick that scans for one kind of node.
// WalkVisible is Walk without the subtrees hidden by `visible: false`: an
// animation inside a hidden page costs nothing, and a pruned tree is the same
// one paint draws.
func (t *Tree) WalkVisible(fn func(Node)) {
	var walk func(*NodeBase)
	walk = func(b *NodeBase) {
		if !b.Visible() {
			return
		}
		fn(b.node)
		for _, c := range b.kids {
			walk(c)
		}
	}
	if t.Root != nil {
		walk(&t.Root.NodeBase)
	}
}

// SyncRouters matches every visible Router, outer before inner, so a path
// change starts its page transition before the frame's visibility pass.
func (t *Tree) SyncRouters() {
	if t == nil {
		return
	}
	t.WalkVisible(func(n Node) {
		if r, ok := n.(*Router); ok {
			r.Sync()
		}
	})
}

// StructureVersion is the tree's node-shape counter, bumped when a node is
// added or removed.
func (t *Tree) StructureVersion() uint64 {
	if t == nil {
		return 0
	}
	return t.structureVersion
}

func (t *Tree) Walk(fn func(Node)) {
	var walk func(*NodeBase)
	walk = func(b *NodeBase) {
		fn(b.node)
		for _, c := range b.kids {
			walk(c)
		}
	}
	if t.Root != nil {
		walk(&t.Root.NodeBase)
	}
}

// shadowFloor is the paint offset a cull keeps for shadows the shadow cell does
// not hold: a component's M3 elevation draws its own, with a blur of twice its
// level and a small offset. The deepest level reaches 24dp with a 6dp offset, so
// 32dp covers it.
const shadowFloor = 32.0

// Build instantiates a validated file. The schema defaults are applied first,
// then the literals from the file. hooks may be nil for headless tests.
func Build(f *syntax.File, hooks *Hooks) (*Tree, error) {
	if f == nil || f.Root == nil {
		return nil, errors.New("tree: no root element")
	}
	t := &Tree{
		maxShadow:    shadowFloor,
		ids:          map[string]Node{},
		instances:    map[string]*NodeBase{},
		scopeRoots:   map[string]*NodeBase{},
		scopeVisible: map[string]bool{},
		handlers:     &Handlers{},
		building:     true,
	}
	if hooks != nil {
		t.report = hooks.Error
		t.warn = hooks.Warn
		t.post = hooks.Post
		t.window = hooks.Window
		t.setup = hooks.Setup
		t.setupHas = hooks.SetupHas
		t.visibility = hooks.Visibility
	}
	// A store field starts at its type's zero value, so a design that reads one
	// before Go sets it still has a value. Keys are qualified as "Store.field".
	t.vars = map[string]any{}
	t.stores = make(map[string]*syntax.DataStore, len(f.Stores))
	for i := range f.Stores {
		st := &f.Stores[i]
		t.stores[st.Name] = st
		for _, fld := range st.Fields {
			if v, ok := zeroRuntime(fld.Type); ok {
				t.vars[st.Name+"."+fld.Name] = v
			}
		}
	}
	if hooks != nil {
		// A hot reload passes the previous tree's values here, so conditions
		// and loops are built from the state the app had, not the zero values.
		for key, v := range hooks.Data {
			fld := t.storeField(key)
			if fld == nil {
				continue // the store or field is gone
			}
			if valueFits(v, fld.Type) {
				t.vars[key] = v
				continue
			}
			// A field may have changed type since the value was set: keeping it
			// would feed the wrong shape to the design, so reset it and say why.
			if z, ok := zeroRuntime(fld.Type); ok {
				t.vars[key] = z
			} else {
				delete(t.vars, key)
			}
			if hooks.Warn != nil {
				hooks.Warn(fmt.Sprintf("%s: carried value has type %T, which no longer fits %s; reset to its zero value",
					key, v, fld.Type.String()))
			}
		}
	}
	root, err := t.build(f.Root, nil, hooks)
	t.building = false
	if err != nil {
		return nil, err
	}
	w, ok := root.(*Window)
	if !ok {
		return nil, fmt.Errorf("tree: root must be Window, got %s", root.Kind())
	}
	t.Root = w
	// Blocks show their first matching arm from the start, so a headless build
	// and the first frame agree before any expression has run.
	t.applyConds()
	t.syncScopeVisibility()
	t.clearDirty()
	return t, nil
}

// HasStore reports whether a store with this name is declared.
func (t *Tree) HasStore(name string) bool {
	return t != nil && t.stores[name] != nil
}

// StoreNames lists every declared store, sorted.
func (t *Tree) StoreNames() []string {
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(t.stores))
	for name := range t.stores {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// HasStoreField reports whether the store declares the named field.
func (t *Tree) HasStoreField(store, field string) bool {
	return t != nil && t.storeField(store+"."+field) != nil
}

// storeFor returns the named store when it is visible from src.
func (t *Tree) storeFor(name, src string) *syntax.DataStore {
	if t == nil {
		return nil
	}
	st := t.stores[name]
	if st == nil || (!st.Global && st.Src != src) {
		return nil
	}
	return st
}

// storeField resolves a qualified "Store.field" key to its declaration.
func (t *Tree) storeField(key string) *syntax.Field {
	if t == nil {
		return nil
	}
	name, field, ok := strings.Cut(key, ".")
	if !ok {
		return nil
	}
	st := t.stores[name]
	if st == nil {
		return nil
	}
	return st.Field(field)
}

// clearDirty marks every node clean, so a freshly built tree does not schedule
// a frame before anything changed.
func (t *Tree) clearDirty() {
	for _, n := range t.All() {
		n.Base().ClearDirty()
	}
}

// BuildSource parses, validates and instantiates in one go.
func BuildSource(src []byte, hooks *Hooks) (*Tree, syntax.Diagnostics) {
	f, diag := syntax.Parse(src)
	if !diag.Empty() {
		return nil, diag
	}
	if _, diag := schema.Validate(f); !diag.Empty() {
		return nil, diag
	}
	t, err := Build(f, hooks)
	if err != nil {
		return nil, syntax.Diagnostics{{Message: err.Error()}}
	}
	return t, nil
}

func (t *Tree) build(el *syntax.Element, parent *NodeBase, hooks *Hooks) (Node, error) {
	def, ok := schema.Lookup(el.Name)
	if !ok {
		return nil, fmt.Errorf("unknown element %q", el.Name)
	}
	n := newNode(el.Name)
	if n == nil {
		return nil, fmt.Errorf("unknown element %q", el.Name)
	}
	b := n.Base()
	b.node = n
	b.parent = parent
	b.tree = t
	b.scope = t.scope
	b.AST = el
	if el.Scope != "" {
		// A fragment's root is the first element whose parent belongs to
		// another file. A slot wrapper is built in the same file with no
		// scope of its own, so it must not replace the root.
		if parent == nil || parent.AST == nil || parent.AST.Src != el.Src {
			id := el.Scope
			// A fragment built again for a loop row, or inside another
			// per-row fragment, is its own instance: its setup state, props
			// and conditionals must not be shared with its siblings.
			if t.fragRow || t.loop != nil {
				t.instSeq++
				id = fmt.Sprintf("%s@%d", el.Scope, t.instSeq)
			}
			prevInst, prevRow := t.fragInst, t.fragRow
			t.fragInst, t.fragRow = id, t.fragRow || t.loop != nil
			defer func() { t.fragInst, t.fragRow = prevInst, prevRow }()
			t.scopeRoots[id] = b
			if len(el.InstanceProps) > 0 {
				b.instanceProps = el.InstanceProps
				t.instances[id] = b
			}
		}
	}
	b.inst = t.fragInst
	b.properties() // wires every Prop cell to b before any value is written
	applyDefaults(b, def)
	b.hooks = hooks
	if parent != nil {
		parent.kids = append(parent.kids, b)
		t.structureVersion++
	}
	if acc, ok := n.(*Accordion); ok {
		t.accordions = append(t.accordions, acc)
	}
	if dw, ok := n.(*DrawerWrapper); ok {
		t.drawers = append(t.drawers, dw)
	}
	if r, ok := n.(*Router); ok {
		t.routers = append(t.routers, r)
	}
	// A select draws its list outside its own box, so the branch that holds it
	// paints above the siblings written after it, the way a popover panel does.
	if _, ok := n.(*Select); ok {
		for a := b; a != nil && !a.floats; a = a.parent {
			a.floats = true
		}
	}

	for _, p := range el.Props() {
		if p.Name == "id" {
			id, _ := literalText(p.Value)
			b.id = id
			if id != "" && !t.cloning {
				if _, dup := t.ids[id]; dup {
					return nil, fmt.Errorf("duplicate id %q", id)
				}
				t.ids[id] = n
			}
			continue
		}
		if _, ok := schema.Event(p.Name); ok {
			if err := t.bindEvent(b, p.Name, p); err != nil {
				return nil, fmt.Errorf("%s: %w", el.Name, err)
			}
			continue
		}
		if p.Name == "transition" {
			tr, ok := p.Value.(*syntax.Transition)
			if !ok || !b.setTransitions(tr) {
				return nil, fmt.Errorf("%s.transition: expected a property and duration list, or a property it does not have", el.Name)
			}
			continue
		}
		if m, ok := p.Value.(*syntax.Map); ok {
			if !b.setResponsive(p.Name, m) {
				return nil, fmt.Errorf("%s.%s: invalid responsive value", el.Name, p.Name)
			}
			continue
		}
		if m, ok := p.Value.(*syntax.Modifier); ok {
			if !b.setModifier(p.Name, m) {
				return nil, fmt.Errorf("%s.%s: invalid %s value", el.Name, p.Name, m.Form)
			}
			continue
		}
		src, scope := nodeSource(b), nodeScope(b)
		if p.CallerSrc != "" {
			src, scope = p.CallerSrc, t.callScope(b, p.CallerScope)
		}
		if !b.applyValueFrom(p.Name, p.Value, src, scope) {
			return nil, fmt.Errorf("%s.%s: value not valid for the property type", el.Name, p.Name)
		}
	}

	if err := t.buildMembers(el.Members, b, hooks, nil); err != nil {
		return nil, err
	}
	// A markdown element's children are the document, so they are built here
	// rather than written in the file.
	if md, ok := n.(*Markdown); ok {
		md.Rebuild()
	}
	// Two elements author data as children: a RichText's runs and a chart's
	// series. The children become values and leave the tree.
	if a, ok := n.(interface{ adopt(*Tree) error }); ok {
		if err := a.adopt(t); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// buildMembers builds one member list under parent. A block's arms are built as
// ordinary children of the same parent, tagged with the arm that controls them.
func (t *Tree) buildMembers(members []syntax.Member, parent *NodeBase, hooks *Hooks, arm *condBranch) error {
	for _, m := range members {
		switch x := m.(type) {
		case *syntax.Element:
			if strings.HasPrefix(x.Name, "$") {
				n, err := t.buildSlot(x, parent, hooks)
				if err != nil {
					return err
				}
				if n != nil {
					t.collect(n.Base(), parent)
				}
				if arm != nil && n != nil {
					// A slot inside an arm follows the arm: the panel is built
					// once, under the parent, and hidden with the branch.
					arm.nodes = append(arm.nodes, n.Base())
					arm.own = append(arm.own, n.Base().Visible())
				}
				continue
			}
			n, err := t.build(x, parent, hooks)
			if err != nil {
				return err
			}
			t.collect(n.Base(), parent)
			if arm != nil {
				arm.nodes = append(arm.nodes, n.Base())
				arm.own = append(arm.own, n.Base().Visible())
			}
		case *syntax.Block:
			if x.Kind == syntax.BlockContinue || x.Kind == syntax.BlockBreak {
				if t.loop == nil || parent != t.loop.parent {
					name := "continue"
					if x.Kind == syntax.BlockBreak {
						name = "break"
					}
					return fmt.Errorf("%s is only allowed directly in a for body", name)
				}
				t.loop.row.controls = append(t.loop.row.controls, loopControl{
					after: len(t.loop.row.nodes),
					brk:   x.Kind == syntax.BlockBreak,
					arm:   arm,
				})
				continue
			}
			if x.Kind == syntax.BlockFor {
				before := len(parent.kids)
				if err := t.buildFor(x, parent, hooks); err != nil {
					return err
				}
				for _, k := range parent.kids[before:] {
					t.collect(k, parent)
				}
				continue
			}
			if err := t.buildBlock(x, parent, hooks, arm); err != nil {
				return err
			}
		}
	}
	return nil
}

// buildSlot builds a `$name` child slot of a built-in component. Only the
// component that declares the slot accepts one, and the elements become a panel
// that stays an ordinary child for paint and hit-testing; layout places it
// apart, against the anchor.
func (t *Tree) buildSlot(el *syntax.Element, parent *NodeBase, hooks *Hooks) (Node, error) {
	kind := parent.Node().Kind()
	if !componentdef.Slot(kind, el.Name) {
		return nil, fmt.Errorf("%s is not a slot of %s", el.Name, kind)
	}
	// Several elements in a slot are one body, so a column keeps them in order
	// instead of on top of each other; it draws nothing itself.
	wrap := &syntax.Element{
		Name: "Column", NameAt: el.NameAt, Open: el.Open, Close: el.Close,
		Src: el.Src, Members: el.Members,
	}
	switch p := parent.Node().(type) {
	case *Popover:
		if p.Panel != nil {
			return nil, fmt.Errorf("%s appears twice under %s: a slot is written once", el.Name, kind)
		}
		n, err := t.build(wrap, parent, hooks)
		if err != nil {
			return nil, err
		}
		p.Panel = n
		// The property is read before the slot is built, so the panel starts
		// closed instead of flashing on the first frame.
		n.Base().SetVisible(p.Shown.Get())
		// Paint and hit-testing lift the panel and every ancestor above the
		// siblings written after them, the way an overlay does.
		for a := n.Base(); a != nil && !a.floats; a = a.parent {
			a.floats = true
		}
		return n, nil
	case *MenuButton, *MenuItem, *ContextMenu:
		n, err := t.build(wrap, parent, hooks)
		if err != nil {
			return nil, err
		}
		var panel *Node
		var open bool
		switch p := parent.Node().(type) {
		case *MenuButton:
			panel, open = &p.Panel, p.Open.Get()
		case *MenuItem:
			panel, open = &p.Panel, p.Open.Get()
		case *ContextMenu:
			panel, open = &p.Panel, p.Open.Get()
		}
		if *panel != nil {
			return nil, fmt.Errorf("%s appears twice under %s: a slot is written once", el.Name, kind)
		}
		*panel = n
		n.Base().SetVisible(open)
		// The panel draws outside the wrapper, so the branch that holds it
		// paints above the siblings written after it, as a popover panel does.
		for a := n.Base(); a != nil && !a.floats; a = a.parent {
			a.floats = true
		}
		return n, nil
	case *DrawerWrapper:
		n, err := t.build(wrap, parent, hooks)
		if err != nil {
			return nil, err
		}
		var slot *Node
		switch el.Name {
		case "$leading":
			slot = &p.Leading
		case "$trailing":
			slot = &p.Trailing
		}
		if slot == nil {
			return nil, fmt.Errorf("%s is not a slot of %s", el.Name, kind)
		}
		if *slot != nil {
			return nil, fmt.Errorf("%s appears twice under %s: a slot is written once", el.Name, kind)
		}
		*slot = n
		return n, nil
	case *TextField, *ListItem, *SearchBar, *Button, *TreeItem:
		// A row and a field centre whatever they are given in the icon square,
		// the way the icon it replaces is centred.
		wrap.Members = append([]syntax.Member{
			&syntax.Property{Name: "mainAxisAlign", Value: &syntax.Ident{Val: "center"}},
			&syntax.Property{Name: "crossAxisAlign", Value: &syntax.Ident{Val: "center"}},
		}, wrap.Members...)
		lead, trail := p.(interface{ slotNodes() (*Node, *Node) }).slotNodes()
		slot := lead
		if el.Name == "$trailing" {
			slot = trail
		}
		if *slot != nil {
			return nil, fmt.Errorf("%s appears twice under %s: a slot is written once", el.Name, kind)
		}
		n, err := t.build(wrap, parent, hooks)
		if err != nil {
			return nil, err
		}
		*slot = n
		return n, nil
	}
	return nil, fmt.Errorf("%s: %s declares no slot build", el.Name, kind)
}

// applyDefaults seeds every property of the node from the schema.
func applyDefaults(b *NodeBase, def *schema.Element) {
	for _, pd := range def.Attrs {
		if pd.Name == "id" || pd.Default == nil {
			continue
		}
		b.SetPropDefault(pd.Name, defaultValueLiteral(pd.Default))
	}
	b.ClearDirty() // defaults are not a user-visible change
}

// literalText returns the text of a String or Ident literal.
func literalText(v syntax.Value) (string, bool) {
	switch x := v.(type) {
	case *syntax.String:
		return x.Val, true
	case *syntax.Ident:
		return x.Val, true
	}
	return "", false
}

// defaultValueLiteral converts a schema default into a syntax literal so the
// node property setters stay the single write path.
func defaultValueLiteral(v any) syntax.Value {
	switch x := v.(type) {
	case string:
		return &syntax.Ident{Val: x}
	case float64:
		return &syntax.Number{Val: x}
	case bool:
		return &syntax.Bool{Val: x}
	case uint32:
		return &syntax.Color{RGBA: x}
	case time.Duration:
		return &syntax.Duration{Val: x}
	}
	return &syntax.Ident{}
}

// newNodeBase seeds the common box properties every element shares.
func newNodeBase() NodeBase {
	return NodeBase{
		visible:           newProp(nil, "visible", DirtyLayout, true),
		key:               newProp(nil, "key", DirtyPaint, ""),
		flip:              newProp(nil, "flip", DirtyPaint, time.Duration(0)),
		margin:            newProp(nil, "margin", DirtyLayout, 0.0),
		padding:           newProp(nil, "padding", DirtyLayout, 0.0),
		paddingX:          newProp(nil, "paddingX", DirtyLayout, -1.0),
		paddingY:          newProp(nil, "paddingY", DirtyLayout, -1.0),
		marginX:           newProp(nil, "marginX", DirtyLayout, -1.0),
		marginY:           newProp(nil, "marginY", DirtyLayout, -1.0),
		marginTop:         newProp(nil, "marginTop", DirtyLayout, -1.0),
		marginRight:       newProp(nil, "marginRight", DirtyLayout, -1.0),
		marginBottom:      newProp(nil, "marginBottom", DirtyLayout, -1.0),
		marginLeft:        newProp(nil, "marginLeft", DirtyLayout, -1.0),
		paddingTop:        newProp(nil, "paddingTop", DirtyLayout, -1.0),
		paddingRight:      newProp(nil, "paddingRight", DirtyLayout, -1.0),
		paddingBottom:     newProp(nil, "paddingBottom", DirtyLayout, -1.0),
		paddingLeft:       newProp(nil, "paddingLeft", DirtyLayout, -1.0),
		borderT:           newProp(nil, "borderThickness", DirtyLayout, -1.0),
		borderType:        newProp(nil, "borderType", DirtyPaint, "solid"),
		borderXT:          newProp(nil, "borderXThickness", DirtyLayout, -1.0),
		borderYT:          newProp(nil, "borderYThickness", DirtyLayout, -1.0),
		borderTopT:        newProp(nil, "borderTopThickness", DirtyLayout, -1.0),
		borderRightT:      newProp(nil, "borderRightThickness", DirtyLayout, -1.0),
		borderBottomT:     newProp(nil, "borderBottomThickness", DirtyLayout, -1.0),
		borderLeftT:       newProp(nil, "borderLeftThickness", DirtyLayout, -1.0),
		borderXColor:      newProp(nil, "borderXColor", DirtyPaint, uint32(0)),
		borderYColor:      newProp(nil, "borderYColor", DirtyPaint, uint32(0)),
		borderTopColor:    newProp(nil, "borderTopColor", DirtyPaint, uint32(0)),
		borderRightColor:  newProp(nil, "borderRightColor", DirtyPaint, uint32(0)),
		borderBottomColor: newProp(nil, "borderBottomColor", DirtyPaint, uint32(0)),
		borderLeftColor:   newProp(nil, "borderLeftColor", DirtyPaint, uint32(0)),
		flex:              newProp(nil, "flex", DirtyLayout, 0.0),
		alignSelf:         newProp(nil, "alignSelf", DirtyLayout, ""),
		colSpan:           newProp(nil, "colSpan", DirtyLayout, 1.0),
		rowSpan:           newProp(nil, "rowSpan", DirtyLayout, 1.0),
		scale:             newProp(nil, "scale", DirtyPaint, IdentityScale),
		scroll:            newProp(nil, "scroll", DirtyPaint, false),
		virtual:           newProp(nil, "virtual", DirtyLayout, "none"),
		autoScroll:        newProp(nil, "autoScroll", DirtyPaint, false),
		hideScrollbar:     newProp(nil, "hideScrollbar", DirtyPaint, false),
		autoHideScrollbar: newProp(nil, "autoHideScrollbar", DirtyPaint, true),
		scrollbarWidth:    newProp(nil, "scrollbarWidth", DirtyPaint, ScrollbarThickness),
		scrollbarColor:    newProp(nil, "scrollbarColor", DirtyPaint, uint32(0)),
		ripple:            newProp(nil, "ripple", DirtyPaint, false),
		focusable:         newProp(nil, "focusable", DirtyPaint, false),
		semanticLabel:     newProp(nil, "semanticsLabel", DirtyPaint, ""),
		semanticHint:      newProp(nil, "semanticsHint", DirtyPaint, ""),
		semanticValue:     newProp(nil, "semanticsValue", DirtyPaint, ""),
		semanticRole:      newProp(nil, "semanticsRole", DirtyPaint, ""),
		semanticHidden:    newProp(nil, "semanticsHidden", DirtyPaint, false),
		scrollShadow:      newProp(nil, "scrollShadow", DirtyPaint, false),
		scrollShadowColor: newProp(nil, "scrollShadowColor", DirtyPaint, uint32(0)),
		scrollSnapType:    newProp(nil, "scrollSnapType", DirtyPaint, "none"),
		scrollSnapStop:    newProp(nil, "scrollSnapStop", DirtyPaint, "normal"),
		scrollSnapAlign:   newProp(nil, "scrollSnapAlign", DirtyPaint, "none"),
		scrollPadding:     newProp(nil, "scrollPadding", DirtyPaint, 0.0),
		opacity:           newProp(nil, "opacity", DirtyPaint, 1.0),
		enter:             newProp(nil, "in", DirtyPaint, Effect{}),
		exit:              newProp(nil, "out", DirtyPaint, Effect{}),
		backdropBlur:      newProp(nil, "backdropBlur", DirtyPaint, BackdropBlur{}),
		zIndex:            newProp(nil, "zIndex", DirtyPaint, 0.0),
		cursor:            newProp(nil, "cursor", DirtyPaint, ""),
		pointerEvents:     newProp(nil, "pointerEvents", DirtyPaint, ""),
		width:             newProp(nil, "width", DirtyLayout, -1.0),
		height:            newProp(nil, "height", DirtyLayout, -1.0),
		minWidth:          newProp(nil, "minWidth", DirtyLayout, 0.0),
		maxWidth:          newProp(nil, "maxWidth", DirtyLayout, -1.0),
		minHeight:         newProp(nil, "minHeight", DirtyLayout, 0.0),
		maxHeight:         newProp(nil, "maxHeight", DirtyLayout, -1.0),
		background:        newProp(nil, "background", DirtyPaint, uint32(0)),
		borderColor:       newProp(nil, "borderColor", DirtyPaint, uint32(0)),
		radius:            newProp(nil, "radius", DirtyPaint, 0.0),
		radiusTop:         newProp(nil, "radiusTop", DirtyPaint, -1.0),
		radiusRight:       newProp(nil, "radiusRight", DirtyPaint, -1.0),
		radiusBottom:      newProp(nil, "radiusBottom", DirtyPaint, -1.0),
		radiusLeft:        newProp(nil, "radiusLeft", DirtyPaint, -1.0),
		radiusTopLeft:     newProp(nil, "radiusTopLeft", DirtyPaint, -1.0),
		radiusTopRight:    newProp(nil, "radiusTopRight", DirtyPaint, -1.0),
		radiusBottomRight: newProp(nil, "radiusBottomRight", DirtyPaint, -1.0),
		radiusBottomLeft:  newProp(nil, "radiusBottomLeft", DirtyPaint, -1.0),
		fontFamily:        newProp(nil, "fontFamily", DirtyLayout, ""),
		// A fresh node starts at the top; an auto-scrolled chat reaches the
		// bottom later and fires its end event then.
		scrollAtStart: true,
	}
}

func newNode(name string) Node {
	b := newNodeBase
	switch name {
	case "Window":
		return &Window{
			NodeBase:        b(),
			Title:           newProp(nil, "title", DirtyPaint, ""),
			Direction:       newProp(nil, "direction", DirtyLayout, "ltr"),
			Theme:           newProp(nil, "theme", DirtyPaint, "light"),
			ThemeTransition: newProp(nil, "themeTransition", DirtyPaint, ThemeTransition{}),
			TitleBar:        newProp(nil, "titleBar", DirtyPaint, "system"),
			DisableResize:   newProp(nil, "disableResize", DirtyPaint, false),
			Resizable:       newProp(nil, "resizable", DirtyPaint, true),
			Minimizable:     newProp(nil, "minimizable", DirtyPaint, true),
			Maximizable:     newProp(nil, "maximizable", DirtyPaint, true),
			Minimized:       newProp(nil, "minimized", DirtyPaint, false),
			Maximized:       newProp(nil, "maximized", DirtyPaint, false),
			Fullscreen:      newProp(nil, "fullscreen", DirtyPaint, false),
			BarIcons:        newProp(nil, "barIcons", DirtyPaint, "auto"),
		}
	case "Column", "Row", "Flex", "Stack", "ClipRRect", "Wrap", "Grid", "SplitView", "TreeView", "ContextMenu", "Router", "Route", "TitleBar", "AspectRatio", "GestureDetector", "Hero", "Draggable", "DropTarget", "Dismissible", "RefreshIndicator", "DrawerWrapper", "Form":
		c := Container{
			NodeBase:   b(),
			Spacing:    newProp(nil, "spacing", DirtyLayout, 0.0),
			CrossAlign: newProp(nil, "crossAxisAlign", DirtyLayout, "start"),
			MainAlign:  newProp(nil, "mainAxisAlign", DirtyLayout, "start"),
		}
		switch name {
		case "Column":
			return &Column{Container: c}
		case "ClipRRect":
			return &ClipRRect{Container: c}
		case "Row":
			return &Row{Container: c}
		case "Flex":
			return &Flex{
				Container: c,
				Direction: newProp(nil, "direction", DirtyLayout, "row"),
				Accepts:   newProp(nil, "accepts", DirtyPaint, "any"),
			}
		case "TitleBar":
			return &TitleBar{Container: c}
		case "Wrap":
			return &Wrap{Container: c}
		case "Grid":
			return &Grid{
				Container: c,
				Columns:   newProp(nil, "columns", DirtyLayout, 2.0),
				Variant:   newProp(nil, "variant", DirtyLayout, "normal"),
			}
		case "TreeView":
			c.CrossAlign = newProp(nil, "crossAxisAlign", DirtyLayout, "stretch")
			return &TreeView{Container: c}
		case "Router":
			return &Router{
				Container:     c,
				Path:          newProp(nil, "path", DirtyLayout, "/"),
				Transition:    newProp(nil, "pageTransition", DirtyPaint, "fade"),
				Duration:      newProp(nil, "duration", DirtyPaint, DefaultPageTransitionDuration),
				SwipeDisabled: newProp(nil, "swipeDisabled", DirtyPaint, false),
			}
		case "Route":
			return &Route{
				Container:  c,
				Path:       newProp(nil, "path", DirtyLayout, "*"),
				Transition: newProp(nil, "pageTransition", DirtyPaint, "inherit"),
			}
		case "ContextMenu":
			return &ContextMenu{
				Container: c,
				Open:      newProp(nil, "open", DirtyLayout, false),
			}
		case "SplitView":
			return &SplitView{
				Container:   c,
				Orientation: newProp(nil, "orientation", DirtyLayout, "horizontal"),
				Ratio:       newProp(nil, "ratio", DirtyLayout, 0.5),
				Divider:     newProp(nil, "divider", DirtyLayout, 0.0),
				Min:         newProp(nil, "min", DirtyLayout, 0.0),
			}
		case "AspectRatio":
			return &AspectRatio{Container: c, Ratio: newProp(nil, "aspectRatio", DirtyLayout, 1.0)}
		case "GestureDetector":
			return &GestureDetector{
				Container:  c,
				DragHandle: newProp(nil, "dragHandle", DirtyPaint, false),
			}
		case "Draggable":
			return &Draggable{
				Container: c,
				Data:      newProp(nil, "data", DirtyPaint, ""),
				Disabled:  newProp(nil, "disabled", DirtyPaint, false),
			}
		case "DropTarget":
			return &DropTarget{
				Container: c,
				Accepts:   newProp(nil, "accepts", DirtyPaint, "any"),
			}
		case "Dismissible":
			return &Dismissible{
				Container: c,
				Direction: newProp(nil, "direction", DirtyLayout, "horizontal"),
				Disabled:  newProp(nil, "disabled", DirtyPaint, false),
			}
		case "Form":
			c.CrossAlign = newProp(nil, "crossAxisAlign", DirtyLayout, "stretch")
			return &Form{Container: c}
		case "RefreshIndicator":
			return &RefreshIndicator{
				Container:  c,
				Refreshing: newProp(nil, "refreshing", DirtyPaint, false),
				Disabled:   newProp(nil, "disabled", DirtyPaint, false),
			}
		case "DrawerWrapper":
			return &DrawerWrapper{
				Container:     c,
				Shown:         newProp(nil, "open", DirtyPaint, false),
				Reverse:       newProp(nil, "reverse", DirtyLayout, false),
				Mode:          newProp(nil, "mode", DirtyLayout, "overlay"),
				Scrim:         newProp(nil, "scrim", DirtyPaint, true),
				SwipeDisabled: newProp(nil, "swipeDisabled", DirtyPaint, false),
			}
		case "Hero":
			return &Hero{
				Container: c,
				Tag:       newProp(nil, "tag", DirtyPaint, ""),
				Duration:  newProp(nil, "duration", DirtyPaint, 300*time.Millisecond),
			}
		default:
			return &Stack{Container: c}
		}
	case "Rectangle":
		return &Rectangle{NodeBase: b()}
	case "Canvas":
		return &Canvas{NodeBase: b()}
	case "Shader":
		return &Shader{
			NodeBase: b(),
			HDR:      newProp(nil, "hdr", DirtyPaint, false),
			Exposure: newProp(nil, "exposure", DirtyPaint, 0.0),
			ToneMap:  newProp(nil, "toneMap", DirtyPaint, "aces"),
		}
	case "CameraView":
		return &CameraView{
			NodeBase:    b(),
			Facing:      newProp(nil, "facing", DirtyPaint, "any"),
			Mirror:      newProp(nil, "mirror", DirtyPaint, false),
			Fit:         newProp(nil, "fit", DirtyPaint, "cover"),
			Active:      newProp(nil, "active", DirtyPaint, true),
			Resolution:  newProp(nil, "resolution", DirtyPaint, "640x480"),
			FPS:         newProp(nil, "fps", DirtyPaint, 30.0),
			Zoom:        newProp(nil, "zoom", DirtyPaint, 1.0),
			cameraIndex: -1,
		}
	case "Model3D":
		return &Model3D{
			NodeBase:       b(),
			Src:            newProp(nil, "src", DirtyLayout, ""),
			AutoRotate:     newProp(nil, "autoRotate", DirtyPaint, false),
			Wireframe:      newProp(nil, "wireframe", DirtyPaint, false),
			CameraYaw:      newProp(nil, "cameraYaw", DirtyPaint, 0.0),
			CameraPitch:    newProp(nil, "cameraPitch", DirtyPaint, 20.0),
			CameraDistance: newProp(nil, "cameraDistance", DirtyPaint, 0.0),
			LightAzimuth:   newProp(nil, "lightAzimuth", DirtyPaint, 35.0),
			LightElevation: newProp(nil, "lightElevation", DirtyPaint, 45.0),
			Ambient:        newProp(nil, "ambient", DirtyPaint, 0.25),
			LightColor:     newProp(nil, "lightColor", DirtyPaint, uint32(0xFFFFFFFF)),
		}
	case "QRCode":
		return newQRCode()
	case "Barcode":
		return newBarcode()
	case "Audio":
		return &Audio{
			Media:   newMedia(),
			Session: newProp(nil, "mediaSession", DirtyPaint, false),
			Title:   newProp(nil, "title", DirtyPaint, ""),
			Artist:  newProp(nil, "artist", DirtyPaint, ""),
		}
	case "Video":
		return &Video{
			Media: newMedia(),
			Fit:   newProp(nil, "fit", DirtyPaint, "contain"),
		}
	case "Image":
		return &Image{
			NodeBase:     b(),
			Src:          newProp(nil, "src", DirtyLayout, ""),
			Fit:          newProp(nil, "fit", DirtyLayout, "cover"),
			CrossfadeSrc: newProp(nil, "crossfadeSrc", DirtyPaint, time.Duration(0)),
			Paused:       newProp(nil, "paused", DirtyPaint, false),
			Loop:         newProp(nil, "loop", DirtyPaint, true),
			Lazy:         newProp(nil, "lazy", DirtyPaint, false),
			Exposure:     newProp(nil, "exposure", DirtyPaint, 0.0),
			ToneMap:      newProp(nil, "toneMap", DirtyPaint, "aces"),
		}
	case "SVG":
		return &SVG{
			NodeBase:     b(),
			Src:          newProp(nil, "src", DirtyLayout, ""),
			Fit:          newProp(nil, "fit", DirtyLayout, "contain"),
			Color:        newProp(nil, "color", DirtyPaint, uint32(0)),
			CrossfadeSrc: newProp(nil, "crossfadeSrc", DirtyPaint, time.Duration(0)),
			Paused:       newProp(nil, "paused", DirtyPaint, false),
			Loop:         newProp(nil, "loop", DirtyPaint, true),
			Lazy:         newProp(nil, "lazy", DirtyPaint, false),
		}
	case "Positioned":
		return &Positioned{
			NodeBase:   b(),
			Left:       newProp(nil, "left", DirtyLayout, -1.0),
			Top:        newProp(nil, "top", DirtyLayout, -1.0),
			Right:      newProp(nil, "right", DirtyLayout, -1.0),
			Bottom:     newProp(nil, "bottom", DirtyLayout, -1.0),
			TranslateX: newProp(nil, "translateX", DirtyLayout, 0.0),
			TranslateY: newProp(nil, "translateY", DirtyLayout, 0.0),
		}
	case "Text":
		return &Text{
			NodeBase:            b(),
			Text:                newProp(nil, "text", DirtyLayout, ""),
			FontSize:            newProp(nil, "fontSize", DirtyLayout, 16.0),
			Color:               newProp(nil, "color", DirtyPaint, uint32(0x000000FF)),
			Align:               newProp(nil, "align", DirtyLayout, "start"),
			Wrap:                newProp(nil, "wrap", DirtyLayout, false),
			Role:                newProp(nil, "role", DirtyLayout, "bodyMedium"),
			Weight:              newProp(nil, "weight", DirtyLayout, 0.0),
			FontStyle:           newProp(nil, "fontStyle", DirtyPaint, "normal"),
			Decoration:          newProp(nil, "decoration", DirtyPaint, "none"),
			DecorationStyle:     newProp(nil, "decorationStyle", DirtyPaint, "solid"),
			DecorationThickness: newProp(nil, "decorationThickness", DirtyPaint, 0.0),
			DecorationColor:     newProp(nil, "decorationColor", DirtyPaint, uint32(0)),
			Selectable:          newProp(nil, "selectable", DirtyPaint, false),
		}
	case "RichText":
		// The style cells are the Text ones, so a RichText's role, size and
		// alignment resolve exactly as a Text's do.
		return &RichText{Text: Text{
			NodeBase: b(),
			Text:     newProp(nil, "text", DirtyLayout, ""),
			FontSize: newProp(nil, "fontSize", DirtyLayout, 16.0),
			Color:    newProp(nil, "color", DirtyPaint, uint32(0x000000FF)),
			Align:    newProp(nil, "align", DirtyLayout, "start"),
			Wrap:     newProp(nil, "wrap", DirtyLayout, false),
			Role:     newProp(nil, "role", DirtyLayout, "bodyMedium"),
		}}
	case "Geom":
		return newGeom(b())
	case "Point":
		return newPoint(b())
	case "Path":
		return newPath(b())
	case "ChartSeries":
		return &ChartSeries{
			NodeBase: b(),
			Label:    newProp(nil, "label", DirtyPaint, ""),
			Values:   ListProp[float64]{parse: listParse[float64](schema.TypeNumber)},
			Colors:   ListProp[schema.ListColor]{parse: listParse[schema.ListColor](schema.TypeColor)},
			Color:    newProp(nil, "color", DirtyPaint, uint32(0)),
		}
	case "Command":
		return newPaletteCommand()
	}
	if c := newM3Component(name); c != nil {
		return c
	}
	return nil
}

// newM3Component constructs any Material 3 component by element name.
func newM3Component(name string) Node {
	switch name {
	case "Button":
		label := newNode("Text").(*Text)
		label.Role.Set("labelLarge")
		label.FontSize.Set(0)
		label.Align.Set("center")
		return &Button{
			Component:        newComponent(),
			Color:            newProp(nil, "color", DirtyPaint, uint32(0)),
			LeadingIconSize:  newProp(nil, "leadingIconSize", DirtyLayout, 0.0),
			TrailingIconSize: newProp(nil, "trailingIconSize", DirtyLayout, 0.0),
			Gap:              newProp(nil, "gap", DirtyLayout, 8.0),
			LabelText:        label,
		}
	case "Kbd":
		return &Kbd{Component: newComponent(), HoverKey: -1}
	case "IconButton":
		return &IconButton{
			Component:  newComponent(),
			IconColor:  newProp(nil, "iconColor", DirtyPaint, uint32(0)),
			IconSize:   newProp(nil, "iconSize", DirtyPaint, 0.0),
			IconWidth:  newProp(nil, "iconWidth", DirtyPaint, 0.0),
			IconHeight: newProp(nil, "iconHeight", DirtyPaint, 0.0),
		}
	case "FAB":
		return &FAB{Component: newComponent()}
	case "FABMenu":
		return &FABMenu{Component: newComponent()}
	case "ButtonGroup":
		return &ButtonGroup{Component: newComponent()}
	case "SplitButton":
		return &SplitButton{Component: newComponent()}
	case "SegmentedButton":
		return &SegmentedButton{Component: newComponent()}
	case "Select":
		return newSelect()
	case "TransferList":
		return newTransferList()
	case "Banner":
		return &Banner{Component: newComponent()}
	case "Accordion":
		return &Accordion{Component: newComponent()}
	case "TreeItem":
		return &TreeItem{Component: newComponent()}
	case "Rating":
		return &Rating{
			Component: newComponent(),
			Stars:     newProp(nil, "stars", DirtyLayout, 5.0),
		}
	case "Pagination":
		return newPagination()
	case "Stepper":
		return newStepper()
	case "Step":
		return &Step{Component: newComponent()}
	case "Timeline":
		return newTimeline()
	case "TimelineItem":
		return newTimelineItem()
	case "Chip":
		return &Chip{Component: newComponent()}
	case "Badge":
		return &Badge{Component: newComponent()}
	case "Checkbox":
		return &Checkbox{Component: newComponent()}
	case "RadioButton":
		return &RadioButton{Component: newComponent()}
	case "Switch":
		label := newNode("Text").(*Text)
		label.Role.Set("bodyLarge")
		label.FontSize.Set(0)
		return &Switch{Component: newComponent(), LabelText: label}
	case "Slider":
		return &Slider{
			Component:   newComponent(),
			Orientation: newProp(nil, "orientation", DirtyLayout, "horizontal"),
			End:         newProp(nil, "end", DirtyPaint, 0.0),
			Center:      newProp(nil, "center", DirtyPaint, math.NaN()),
			ShowTooltip: newProp(nil, "showTooltip", DirtyPaint, false),
		}
	case "TextField":
		ti := &TextField{
			Component: newComponent(),
			Obscure:   newProp(nil, "obscureText", DirtyPaint, false),
		}
		ti.Max.Set(1)
		return ti
	case "OTPField":
		c := &OTPField{
			Component: newComponent(),
			Length:    newProp(nil, "length", DirtyLayout, 6.0),
			Value:     newProp(nil, "value", DirtyLayout, ""),
		}
		c.Keyboard = newProp(nil, "keyboardType", DirtyPaint, "number")
		return c
	case "NumberField":
		nf := &NumberField{TextField: TextField{
			Component: newComponent(),
			Obscure:   newProp(nil, "obscureText", DirtyPaint, false),
		}}
		nf.Step = newProp(nil, "step", DirtyLayout, 1.0)
		// A number takes digits, a sign and a decimal point; the parse on
		// commit decides whether the text is a number yet. The keyboard is the
		// platform's number pad, so a phone does not show letters.
		nf.Type = newProp(nil, "type", DirtyLayout, "-+,.0123456789")
		nf.Keyboard = newProp(nil, "keyboardType", DirtyPaint, "number")
		return nf
	case "SearchBar":
		return &SearchBar{Component: newComponent()}
	case "Tooltip":
		return &Tooltip{Component: newComponent()}
	case "Card":
		return &Card{Component: newComponent()}
	case "Dialog":
		return &Dialog{Component: newComponent()}
	case "BottomSheet":
		return &BottomSheet{Component: newComponent()}
	case "SideSheet":
		return &SideSheet{Component: newComponent()}
	case "Divider":
		return &Divider{Component: newComponent()}
	case "List":
		return &List{Component: newComponent()}
	case "ListItem":
		return &ListItem{Component: newComponent()}
	case "Table":
		return &Table{
			Component:      newComponent(),
			Striped:        newProp(nil, "striped", DirtyPaint, false),
			ShowHeader:     newProp(nil, "showHeader", DirtyLayout, true),
			RowHeight:      newProp(nil, "rowHeight", DirtyLayout, DefaultRowHeight),
			HeaderHeight:   newProp(nil, "headerHeight", DirtyLayout, DefaultHeaderHeight),
			SortColumn:     newProp(nil, "sortColumn", DirtyLayout, -1.0),
			SortAscending:  newProp(nil, "sortAscending", DirtyLayout, true),
			Selectable:     newProp(nil, "selectable", DirtyPaint, "none"),
			SelectedRow:    newProp(nil, "selectedRow", DirtyPaint, -1.0),
			SelectionColor: newProp(nil, "selectionColor", DirtyPaint, uint32(0)),
			Resizable:      newProp(nil, "resizable", DirtyPaint, false),
			Filter:         newProp(nil, "filter", DirtyLayout, ""),
			GroupKey:       newProp(nil, "groupBy", DirtyLayout, ""),
			FrozenColumns:  newProp(nil, "frozenColumns", DirtyLayout, 0.0),
		}
	case "TreeTable":
		return newTreeTable()
	case "TableColumn":
		return &TableColumn{
			Component: newComponent(),
			Key:       newProp(nil, "columnKey", DirtyPaint, ""),
			Align:     newProp(nil, "align", DirtyPaint, ""),
			Sortable:  newProp(nil, "sortable", DirtyPaint, false),
			Numeric:   newProp(nil, "numeric", DirtyPaint, false),
		}
	case "TableRow":
		return &TableRow{Component: newComponent()}
	case "TableCell":
		return &TableCell{
			Component: newComponent(),
			Value:     newProp(nil, "value", DirtyLayout, ""),
			Align:     newProp(nil, "align", DirtyPaint, ""),
			Editable:  newProp(nil, "editable", DirtyPaint, false),
		}
	case "Menu":
		return &Menu{Component: newComponent()}
	case "MenuItem":
		return &MenuItem{
			Component: newComponent(),
			Open:      newProp(nil, "open", DirtyLayout, false),
		}
	case "Menubar":
		c := newComponent()
		c.CrossAlign = newProp(nil, "crossAxisAlign", DirtyLayout, "stretch")
		return &Menubar{Component: c}
	case "CommandPalette":
		cp := &CommandPalette{
			Component: newComponent(),
			Shown:     newProp(nil, "open", DirtyPaint, false),
		}
		cp.Placeholder = newProp(nil, "placeholder", DirtyLayout, "Type a command…")
		return cp
	case "MenuButton":
		return &MenuButton{
			Component: newComponent(),
			Open:      newProp(nil, "open", DirtyLayout, false),
		}
	case "Popover":
		return &Popover{
			Component: newComponent(),
			Align:     newProp(nil, "align", DirtyLayout, "start"),
			Shown:     newProp(nil, "show", DirtyLayout, false),
		}
	case "Snackbar":
		return &Snackbar{Component: newComponent()}
	case "TopAppBar":
		return &TopAppBar{Component: newComponent()}
	case "NavigationBar":
		return &NavigationBar{Component: newComponent()}
	case "NavigationRail":
		return &NavigationRail{Component: newComponent()}
	case "NavigationDrawer":
		return &NavigationDrawer{Component: newComponent()}
	case "NavigationItem":
		return &NavigationItem{
			Component:              newComponent(),
			IconColor:              newProp(nil, "iconColor", DirtyPaint, uint32(0)),
			SelectedLabelColor:     newProp(nil, "selectedLabelColor", DirtyPaint, uint32(0)),
			SelectedIconColor:      newProp(nil, "selectedIconColor", DirtyPaint, uint32(0)),
			SelectedContainerColor: newProp(nil, "selectedContainerColor", DirtyPaint, uint32(0)),
		}
	case "Breadcrumb":
		bc := &Breadcrumb{
			Component:      newComponent(),
			Separator:      newProp(nil, "separator", DirtyLayout, "chevron_right"),
			SeparatorColor: newProp(nil, "separatorColor", DirtyPaint, uint32(0)),
			SeparatorSize:  newProp(nil, "separatorSize", DirtyLayout, 18.0),
		}
		return bc
	case "Tabs":
		return &Tabs{Component: newComponent()}
	case "Tab":
		return &Tab{Component: newComponent()}
	case "LinearProgress":
		return &LinearProgress{Component: newComponent()}
	case "CircularProgress":
		return &CircularProgress{Component: newComponent()}
	case "LoadingIndicator":
		return &LoadingIndicator{
			Component: newComponent(),
			Color:     newProp(nil, "color", DirtyPaint, uint32(0)),
		}
	case "Icon":
		return &Icon{
			Component: newComponent(),
			Color:     newProp(nil, "color", DirtyPaint, uint32(0)),
		}
	case "Skeleton":
		return &Skeleton{
			Component: newComponent(),
			Color:     newProp(nil, "color", DirtyPaint, uint32(0)),
			Highlight: newProp(nil, "highlight", DirtyPaint, uint32(0)),
			Animated:  newProp(nil, "animated", DirtyPaint, true),
		}
	case "DatePicker":
		return &DatePicker{Component: newComponent()}
	case "DateRangePicker":
		return &DateRangePicker{
			Component: newComponent(),
			Start:     newProp(nil, "start", DirtyPaint, ""),
			End:       newProp(nil, "end", DirtyPaint, ""),
		}
	case "ColorPicker":
		return &ColorPicker{Component: newComponent(), Alpha: 1}
	case "TimePicker":
		tp := &TimePicker{
			Component:  newComponent(),
			HourFormat: newProp(nil, "hourFormat", DirtyPaint, 12.0),
		}
		// The variant picks the card's size, so a Go-side switch has to lay the
		// tree out again; the shared cell is built for a repaint.
		tp.Variant.dirty = DirtyLayout
		return tp
	case "Carousel":
		return &Carousel{
			Component: newComponent(),
			Shrink:    newProp(nil, "shrink", DirtyLayout, 0.7),
		}
	case "CarouselItem":
		return &CarouselItem{Component: newComponent()}
	case "Toolbar":
		return &Toolbar{Component: newComponent()}
	case "TextArea":
		return &TextArea{Component: newComponent()}
	case "RichTextEditor":
		return &RichTextEditor{Component: newComponent()}
	case "Code":
		return &Code{
			Component:            newComponent(),
			Editable:             newProp(nil, "editable", DirtyPaint, false),
			LineNumbers:          newProp(nil, "lineNumbers", DirtyLayout, false),
			HighlightCurrentLine: newProp(nil, "highlightCurrentLine", DirtyPaint, false),
			TabSize:              newProp(nil, "tabSize", DirtyLayout, 4.0),
			InsertSpaces:         newProp(nil, "insertSpaces", DirtyLayout, true),
			WordWrap:             newProp(nil, "wordWrap", DirtyLayout, false),
			FontSize:             newProp(nil, "fontSize", DirtyLayout, 13.0),
		}
	case "Terminal":
		return &Terminal{
			Component:  newComponent(),
			FontSize:   newProp(nil, "fontSize", DirtyLayout, 13.0),
			Scrollback: newProp(nil, "scrollback", DirtyPaint, 1000.0),
			Foreground: newProp(nil, "foreground", DirtyPaint, uint32(0)),
		}
	case "WebView":
		hint := newNode("Text").(*Text)
		hint.Role.Set("bodySmall")
		hint.Wrap.Set(true)
		return &WebView{
			Component: newComponent(),
			Zoom:      newProp(nil, "zoom", DirtyPaint, 1.0),
			Devtools:  newProp(nil, "devtools", DirtyPaint, false),
			KeepAlive: newProp(nil, "keepAlive", DirtyPaint, false),
			Hint:      hint,
		}
	case "Markdown":
		return &Markdown{Component: newComponent()}
	case "Mermaid":
		return &Mermaid{
			Component: newComponent(),
			Source:    newProp(nil, "data", DirtyLayout, ""),
		}
	case "Map":
		return newMap()
	case "LineChart":
		return &LineChart{Chart: newChart()}
	case "AreaChart":
		return &AreaChart{Chart: newChart()}
	case "BarChart":
		return &BarChart{Chart: newChart()}
	case "PieChart":
		return &PieChart{Chart: newChart()}
	case "ScatterChart":
		return &ScatterChart{Chart: newChart()}
	case "RadarChart":
		return &RadarChart{Chart: newChart()}
	case "GaugeChart":
		return &GaugeChart{Chart: newChart()}
	case "CandlestickChart":
		return &CandlestickChart{Chart: newChart()}
	case "HeatmapChart":
		return &HeatmapChart{Chart: newChart()}
	case "FunnelChart":
		return &FunnelChart{Chart: newChart()}
	case "TreemapChart":
		return &TreemapChart{Chart: newChart()}
	case "SankeyChart":
		return newSankeyChart()
	case "SankeyLink":
		return newSankeyLink()
	}
	return nil
}
