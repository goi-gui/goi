package tree

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/goi-gui/goi/internal/syntax"
)

// loopRow is one built iteration of a {#each} loop. nodes holds its direct
// children in source order; controls holds the continue and break statements
// with the number of nodes built before each one.
type loopRow struct {
	nodes    []*NodeBase
	controls []loopControl
	// dead marks a row the next fill replaced. A nested loop built in it keeps a
	// pointer to the row, so it can tell that its own empty result is stale.
	dead bool
	// key is the identity the design gave this row, when it wrote one.
	key string
	// value is the item the row was built for, kept so an OnEach hook can be
	// replayed over a row a keyed fill reused.
	value any
	// fullLen is how many nodes the row built before a continue or break
	// trimmed it, so a refresh can tell whether it needs a rebuild.
	fullLen int
	// revivable is true while every node of a leaving row is still there and
	// no nested loop was pruned, so re-adding its key can bring it back.
	revivable bool
	// hasNested marks a row that contains its own loop; its inner blocks are
	// pruned when the row leaves, so it cannot be revived in place.
	hasNested bool
	// idxSc and valSc are the loop-variable scopes the row was built with.
	// A keyed fill updates their values in place, so the expressions in the
	// reused nodes read the new item without being rebuilt.
	idxSc, valSc *scope
	// oldIndex is the row's position before the last keyed fill, used to keep
	// a row that is playing its out in its old place.
	oldIndex int
}

// leavingRow is an out-of-date row that is still painting its out effect.
type leavingRow struct {
	row   *loopRow
	index int
}

// loopControl is one continue or break in a loop row. arm is the enclosing if
// arm, nil when the statement sits directly in the loop body.
type loopControl struct {
	after int
	brk   bool
	arm   *condBranch
}

// loopBuild is the current iteration while its members are built.
type loopBuild struct {
	parent *NodeBase
	row    *loopRow
}

// scope binds a loop variable to one value. Scopes chain, so a nested loop sees
// its own variables first and the outer ones through parent.
type scope struct {
	name  string
	value any
	// parent is the enclosing loop scope, or nil at the top.
	parent *scope
}

// eachBlock is one range loop: the value it walks, the arm it repeats and the
// nodes the last fill produced.
type eachBlock struct {
	// key and val are the loop variable names, "" when the design ignored them
	// with `_` or did not write them.
	key, val string
	// rng is the value the loop walks, evaluated on every fill so it follows a
	// store write.
	rng syntax.Value
	// listName is the store field a loop walks, when it walks one, so
	// OnEach can hook the rows it builds.
	listName string
	src      string
	// setupScope is the fragment instance a prop-provided range resolves
	// against; empty means the node's own scope.
	setupScope string
	arm        []syntax.Member
	// parent is the element the arm members are built under, and at is the
	// slot in its child list where the loop was declared. A refill inserts the
	// new rows there, not at the end, so a later sibling (a map marker, say)
	// keeps painting above the rows.
	parent *NodeBase
	at     int
	scope  *scope
	hooks  *Hooks
	nodes  []*NodeBase
	// owner is the enclosing loop row, nil for a top-level loop. It is how an
	// empty nested loop knows its row has gone away even though parent is shared.
	owner *loopRow
	// rows are the rows the last fill produced, so the next fill can mark them
	// dead for their nested loops.
	rows []*loopRow
	// leaving holds the rows that are still playing their out effect after the
	// data stopped naming them.
	leaving []*leavingRow
	// keyable is true when the body writes a key, so an empty list still knows
	// that its rows can leave with an effect instead of vanishing.
	keyable bool
	// initialized separates the first build from a later data fill: only a
	// later fill makes a new row play its in effect.
	initialized bool
	// dead marks a nested loop whose parent row was removed. A SetData snapshot
	// can still name it after an outer fill pruned it, so fillEach must skip it.
	dead bool
	// virtual is the window state when the loop's scroll container asked for
	// virtual: auto, nil when every row is built.
	virtual *virtualEach
	// virtualWarned keeps the fallback warning from repeating every fill.
	virtualWarned bool
}

// DataValues returns every value SetData has stored. Hot reload passes them
// into the next build so the design keeps its state.
func (t *Tree) DataValues() map[string]any {
	if t == nil {
		return nil
	}
	return t.vars
}

// DataVersion increments on every SetData, so a setup scope can refresh only
// when the store values actually changed.
func (t *Tree) DataVersion() uint64 {
	if t == nil {
		return 0
	}
	return t.dataVersion
}

// SetStoreValue writes a qualified "Store.field" key, which is how setup code
// flushes the store fields it assigned.
func (t *Tree) SetStoreValue(key string, v any) {
	store, field, ok := strings.Cut(key, ".")
	if !ok {
		return
	}
	t.SetStoreData(store, field, v)
}

// SetStoreData stores a value for `store.Name.field` and rebuilds the blocks
// that walk it. A design reads it through the store reference, a condition or
// an expression, so a set reaches the screen on the next frame.
//
// The value of a list field is any slice; its elements may be structs (fields
// are matched by `json` tag, then by name, ignoring case) or map[string]any.
func (t *Tree) SetStoreData(store, field string, v any) {
	if t == nil {
		return
	}
	name := store + "." + field
	if t.vars == nil {
		t.vars = map[string]any{}
	}
	t.vars[name] = v
	t.dataVersion++
	t.noteWatch(name)
	// A fill can register inner blocks and drop others, so walk a snapshot.
	for _, eb := range append([]*eachBlock(nil), t.eachs...) {
		if t.live(eb.parent) && eb.refers(name) {
			t.fillEach(eb)
		}
	}
	if t.Root != nil {
		t.Root.mark(DirtyLayout)
	}
}

// walks reports whether the loop's range expression reads the store field key,
// so setting that field rebuilds this loop. It looks inside a call, so
// `range len(store.Auth.rows)` follows the list it counts.
func (eb *eachBlock) walks(name string) bool {
	return mentions(eb.rng, name)
}

// refers reports whether a store write to name changes which rows this loop builds.
// The range is the obvious case. A continue or break also depends on the
// conditions around it, so only those conditions count: an ordinary expression
// in the body can update in place and keep its transition running.
func (eb *eachBlock) refers(name string) bool {
	if eb.walks(name) {
		return true
	}
	return controlMentions(eb.arm, name)
}

// controlMentions walks the loop body for a continue/break whose enclosing
// condition reads name. Nested loops own their controls and are skipped.
func controlMentions(members []syntax.Member, name string) bool {
	for _, m := range members {
		b, ok := m.(*syntax.Block)
		if !ok {
			continue
		}
		switch b.Kind {
		case syntax.BlockContinue, syntax.BlockBreak, syntax.BlockFor:
			continue
		case syntax.BlockSwitch:
			depends := mentions(b.Subject, name)
			for _, br := range b.Branches {
				for _, v := range br.Vals {
					if mentions(v, name) {
						depends = true
					}
				}
			}
			if depends && branchesHaveControl(b) {
				return true
			}
			for _, br := range b.Branches {
				if controlMentions(br.Members, name) {
					return true
				}
			}
		default:
			for _, br := range b.Branches {
				if br.Cond != nil && mentions(br.Cond, name) && hasControl(br.Members) {
					return true
				}
				if controlMentions(br.Members, name) {
					return true
				}
			}
		}
	}
	return false
}

// branchesHaveControl reports whether a switch arm contains a continue/break.
func branchesHaveControl(b *syntax.Block) bool {
	for _, br := range b.Branches {
		if hasControl(br.Members) {
			return true
		}
	}
	return false
}

// hasControl reports whether an arm contains a continue or break at this loop
// level. A nested loop's statements belong to that loop.
func hasControl(members []syntax.Member) bool {
	for _, m := range members {
		b, ok := m.(*syntax.Block)
		if !ok {
			continue
		}
		switch b.Kind {
		case syntax.BlockContinue, syntax.BlockBreak:
			return true
		case syntax.BlockFor:
			continue
		}
		for _, br := range b.Branches {
			if hasControl(br.Members) {
				return true
			}
		}
	}
	return false
}

// mentions reports whether v reads the qualified store field key, however
// deeply the reference is nested.
func mentions(v syntax.Value, name string) bool {
	switch x := v.(type) {
	case *syntax.Ref:
		return x.ID == "store" && len(x.Path) > 0 && x.Prop+"."+x.Path[0] == name
	case *syntax.Index:
		return mentions(x.Base, name) || mentions(x.Key, name)
	case *syntax.Call:
		for _, a := range x.Args {
			if mentions(a, name) {
				return true
			}
		}
	case *syntax.Binary:
		return mentions(x.Left, name) || mentions(x.Right, name)
	case *syntax.Unary:
		return mentions(x.X, name)
	case *syntax.Ternary:
		return mentions(x.Cond, name) || mentions(x.Then, name) || mentions(x.Else, name)
	case *syntax.List:
		for _, it := range x.Items {
			if mentions(it, name) {
				return true
			}
		}
	case *syntax.Map:
		for _, e := range x.Entries {
			if mentions(e.Value, name) {
				return true
			}
		}
	case *syntax.Modifier:
		for _, e := range x.Entries {
			if mentions(e.Value, name) || mentions(e.Cond, name) {
				return true
			}
		}
	}
	return false
}

// Data returns the current value of a qualified store field.
func (t *Tree) Data(name string) (any, bool) {
	v, ok := t.vars[name]
	return v, ok
}

// OnEach registers fn for every row built from a qualified store field key.
// the row arm is passed along with the item, so an app can attach a handler to
// the row it just made; the hook runs again for each rebuilt row.
func (t *Tree) OnEach(data string, fn func(Node, any)) {
	if fn == nil {
		return
	}
	if t.eachHooks == nil {
		t.eachHooks = map[string][]func(Node, any){}
	}
	t.eachHooks[data] = append(t.eachHooks[data], fn)
	// Rows that already exist are hooked now, so registering after the first
	// fill still works.
	for _, eb := range append([]*eachBlock(nil), t.eachs...) {
		if eb.listName != data || !t.live(eb.parent) {
			continue
		}
		if !eb.initialized {
			t.suppressHooks = true
			t.fillEach(eb)
			t.suppressHooks = false
		}
		for _, row := range eb.rows {
			if len(row.nodes) > 0 {
				fn(row.nodes[0].node, row.value)
			}
		}
	}
}

// buildFor registers a range loop and fills it from the value it walks.
func (t *Tree) buildFor(blk *syntax.Block, parent *NodeBase, hooks *Hooks) error {
	var owner *loopRow
	if t.loop != nil {
		owner = t.loop.row
		owner.hasNested = true
	}
	eb := &eachBlock{
		key:    blk.LoopKey(),
		val:    blk.LoopVal(),
		rng:    blk.Range,
		src:    blk.Src,
		parent: parent,
		at:     len(parent.kids),
		scope:  t.scope,
		hooks:  hooks,
		owner:  owner,
	}
	if blk.CallerSrc != "" {
		eb.src, eb.setupScope = blk.CallerSrc, t.callScope(parent, blk.CallerScope)
	} else {
		eb.setupScope = nodeScope(parent)
	}
	if len(blk.Branches) > 0 {
		eb.arm = blk.Branches[0].Members
		eb.keyable = armKeyable(eb.arm)
	}
	if ref, ok := blk.Range.(*syntax.Ref); ok && ref.ID == "store" && len(ref.Path) > 0 {
		eb.listName = ref.Prop + "." + strings.Join(ref.Path, ".")
	}
	t.eachs = append(t.eachs, eb)
	t.initVirtual(eb)
	t.fillEach(eb)
	return nil
}

// Err returns the first error a data fill hit and clears it. A design is
// validated before the tree is built, so this reports a shape the app disagrees
// with, not a design mistake.
func (t *Tree) Err() error {
	err := t.dataErr
	t.dataErr = nil
	return err
}

// setErr remembers a failed fill without stopping the frame.
func (t *Tree) setErr(err error) {
	if t.dataErr == nil {
		t.dataErr = err
	}
}

// fillEach replaces the block's nodes with one copy of the arm per iteration.
// A loop is one node cheaper than Svelte's `{#each}`: there is no else arm, and
// Go's rules decide what the names mean.
func (t *Tree) fillEach(eb *eachBlock) {
	if eb.owner != nil && eb.owner.dead {
		eb.dead = true
	}
	if eb.dead || !t.live(eb.parent) {
		return // its row is gone; prune marked the registration
	}
	if eb.virtual != nil {
		if t.fillVirtual(eb) {
			return
		}
		// The range could not be read lazily right now, so this fill builds
		// every row. Keep the window state: a later store write may make the
		// range readable, and PrepareVirtual can window it then.
		t.dropGap(&eb.virtual.lead)
		t.dropGap(&eb.virtual.trail)
		for _, row := range eb.virtual.pinned {
			t.removeRow(row)
		}
		eb.virtual.pinned = nil
		eb.parent.setVirtualExtent(0, AxisNone)
		if tab, ok := eb.parent.Node().(*Table); ok {
			tab.VirtualLead, tab.VirtualExtent = 0, 0
			tab.Virtual, tab.VirtualCount = false, 0
			tab.virtualSelection = nil
		}
	}
	pairs, ok := t.rangePairs(eb)
	if !ok || len(pairs) == 0 {
		old := eb.rows
		eb.rows, eb.nodes = nil, nil
		if eb.initialized && eb.keyable {
			for i, row := range old {
				if t.leaveRow(eb, row, i) {
					eb.leaving = append(eb.leaving, &leavingRow{row: row, index: i})
				}
			}
		} else {
			t.dropLeaving(eb)
			for _, row := range old {
				t.removeRow(row)
			}
		}
		t.prune()
		eb.parent.mark(DirtyLayout)
		eb.initialized = true
		return
	}

	iters := make([]eachIter, len(pairs))
	keyed := eb.keyable
	for i, p := range pairs {
		sc := eb.scope
		var idxSc, valSc *scope
		if eb.val != "" {
			valSc = &scope{name: eb.val, value: p.value, parent: sc}
			sc = valSc
		}
		if eb.key != "" {
			idxSc = &scope{name: eb.key, value: p.key, parent: sc}
			sc = idxSc
		}
		iters[i] = eachIter{pair: p, sc: sc, idxSc: idxSc, valSc: valSc}
		if keyed {
			k, ok := t.rowKey(eb, sc)
			if !ok {
				keyed = false
				continue
			}
			iters[i].key = k
		}
	}
	if keyed {
		t.reuseEach(eb, iters)
	} else {
		t.rebuildEach(eb, iters)
	}
	eb.initialized = true
}

// eachIter is one prepared iteration: the range values, the scope chain a
// reused row keeps, and the identity the design's key gives it.
type eachIter struct {
	pair         rangePair
	sc           *scope
	idxSc, valSc *scope
	key          string
}

// rebuildEach is the index path: every row is new, which is what a loop with no
// key, a missing key, or break/continue does.
func (t *Tree) rebuildEach(eb *eachBlock, iters []eachIter) {
	t.dropLeaving(eb)
	for _, row := range eb.rows {
		row.dead = true
	}
	eb.rows = nil
	for _, n := range eb.nodes {
		t.Remove(n.Node())
	}
	eb.nodes = nil

	start := len(eb.parent.kids)
	for _, it := range iters {
		row := t.buildRow(eb, it)
		stop := t.applyLoopControls(row)
		eb.rows = append(eb.rows, row)
		eb.nodes = append(eb.nodes, row.nodes...)
		if stop {
			break
		}
	}
	t.moveRowsToSlot(eb, start)
	t.prune()
	eb.parent.mark(DirtyLayout)
}

// reuseEach keeps the row a key already named, updates its loop scopes in
// place, builds only the new keys, and lets a dropped row paint its out before
// it goes.
func (t *Tree) reuseEach(eb *eachBlock, iters []eachIter) {
	t.pruneLeaving(eb)
	// The rows that were on screen keep their bounds until layout runs, so this
	// is the last moment their old slots are known.
	t.recordFlip(eb.rows)
	old := eb.rows
	byKey := make(map[string]*loopRow, len(old))
	for i, row := range old {
		row.oldIndex = i
		if row.key == "" {
			continue
		}
		if _, exists := byKey[row.key]; !exists {
			byKey[row.key] = row
		}
	}
	leavingByKey := make(map[string]*leavingRow, len(eb.leaving))
	for _, lr := range eb.leaving {
		if lr.row.revivable && t.rowNodesLive(lr.row) {
			if _, exists := leavingByKey[lr.row.key]; !exists {
				leavingByKey[lr.row.key] = lr
			}
		}
	}
	used := make(map[*loopRow]bool, len(old))
	revived := make(map[*leavingRow]bool, len(eb.leaving))
	seen := make(map[string]bool, len(iters))
	active := make([]*loopRow, 0, len(iters))
	order := make([]*NodeBase, 0, len(iters))
	stopped := false
	for _, it := range iters {
		if stopped {
			continue
		}
		if seen[it.key] {
			t.warnf("for: duplicate key %q; the first row wins", it.key)
		}
		seen[it.key] = true

		if row, ok := byKey[it.key]; ok && !used[row] {
			used[row] = true
			row.dead = false
			t.updateRowScope(row, it)
			stop, ok := t.refreshControls(row)
			if !ok {
				// The row's controls now keep fewer nodes than it has, or would
				// need nodes a continue removed: build it again. It stays used so
				// a later duplicate key does not resurrect the old nodes.
				row.dead = true
				t.removeRow(row)
			} else {
				active = append(active, row)
				order = append(order, row.nodes...)
				t.refillNested(row)
				stopped = stop
				continue
			}
		}

		if lr, ok := leavingByKey[it.key]; ok && !revived[lr] {
			row := lr.row
			if t.reviveRow(row, it) {
				revived[lr] = true
				active = append(active, row)
				order = append(order, row.nodes...)
				continue
			}
		}

		row := t.buildRow(eb, it)
		stop := t.applyLoopControls(row)
		if eb.initialized && t.syncDone {
			for _, n := range row.nodes {
				n.startEnterOnBuild()
			}
		}
		active = append(active, row)
		order = append(order, row.nodes...)
		stopped = stop
	}

	leaving := make([]*leavingRow, 0, len(eb.leaving)+len(old))
	for _, lr := range eb.leaving {
		if !revived[lr] {
			leaving = append(leaving, lr)
		}
	}
	for i, row := range old {
		if used[row] {
			continue
		}
		row.dead = true
		if t.leaveRow(eb, row, i) {
			leaving = append(leaving, &leavingRow{row: row, index: i})
		}
	}

	eb.rows = active
	eb.nodes = eb.nodes[:0]
	for _, row := range active {
		eb.nodes = append(eb.nodes, row.nodes...)
	}
	eb.leaving = leaving

	// A leaving row keeps the slot it had when it left, so a delete does not
	// move the row that is still fading out; the surviving rows sit in their
	// new order around it.
	seq := order
	for _, lr := range leaving {
		seq = insertNodes(seq, lr.index, lr.row.nodes)
	}
	t.placeRows(eb, seq, old, active, leaving)
	t.prune()
	eb.parent.mark(DirtyLayout)
}

// updateRowScope points a reused row's loop variables at the item the new fill
// gives it. The expressions inside the row hold these scope objects, so the
// values change without rebuilding a node.
func (t *Tree) updateRowScope(row *loopRow, it eachIter) {
	if row.idxSc != nil {
		row.idxSc.value = it.pair.key
	}
	row.value = it.pair.value
	if row.valSc != nil {
		row.valSc.value = it.pair.value
	}
}

// rowNodesLive reports whether every node of a leaving row is still attached.
func (t *Tree) rowNodesLive(row *loopRow) bool {
	if len(row.nodes) == 0 {
		return false
	}
	for _, n := range row.nodes {
		if !t.live(n) {
			return false
		}
	}
	return true
}

// reviveRow brings a leaving row back when its key is named again. The out
// effect reverses from the values on screen because the visibility pass sees
// the node shown again.
func (t *Tree) reviveRow(row *loopRow, it eachIter) bool {
	if !row.revivable || !t.rowNodesLive(row) {
		return false
	}
	row.revivable = false
	row.dead = false
	t.updateRowScope(row, it)
	t.cancelRemovals(row.nodes)
	for _, n := range row.nodes {
		n.removeAfterExit = false
		n.SetVisible(true)
	}
	return true
}

// cancelRemovals keeps a revived row out of the pending-removal queue.
func (t *Tree) cancelRemovals(nodes []*NodeBase) {
	if len(t.removeOnExit) == 0 {
		return
	}
	keep := t.removeOnExit[:0]
	for _, n := range t.removeOnExit {
		drop := false
		for _, r := range nodes {
			if r == n {
				drop = true
				break
			}
		}
		if !drop {
			keep = append(keep, n)
		}
	}
	t.removeOnExit = keep
}

// refreshControls re-evaluates a reused row's continue/break with its new item.
// It reports the stop flag and whether the existing nodes can still express the
// result; when they cannot, the caller rebuilds the row.
func (t *Tree) refreshControls(row *loopRow) (stop, ok bool) {
	if len(row.controls) == 0 {
		return false, len(row.nodes) >= row.fullLen
	}
	done := make(map[*condBranch]bool, len(row.controls))
	for _, c := range row.controls {
		if c.arm != nil && !t.branchOK(c.arm, done) {
			continue
		}
		keep := min(c.after, row.fullLen)
		if keep > len(row.nodes) {
			return false, false
		}
		if keep < len(row.nodes) {
			for _, n := range row.nodes[keep:] {
				if t.live(n) {
					t.Remove(n.Node())
				}
			}
			row.nodes = row.nodes[:keep]
		}
		return c.brk, true
	}
	if len(row.nodes) < row.fullLen {
		return false, false
	}
	return false, true
}

// pruneLeaving forgets rows whose out finished and its nodes left the tree.
func (t *Tree) pruneLeaving(eb *eachBlock) {
	kept := eb.leaving[:0]
	for _, lr := range eb.leaving {
		if t.anyNodeLive(lr.row) {
			kept = append(kept, lr)
		}
	}
	eb.leaving = kept
}

// anyNodeLive reports whether any node of a row is still attached, which keeps
// a partly removed row in the leaving list until its last effect ends.
func (t *Tree) anyNodeLive(row *loopRow) bool {
	for _, n := range row.nodes {
		if t.live(n) {
			return true
		}
	}
	return false
}

// buildRow builds one iteration and runs the app's row hooks for it. A reused
// row skips both, which is the point of the key.
func (t *Tree) buildRow(eb *eachBlock, it eachIter) *loopRow {
	row := &loopRow{key: it.key, value: it.pair.value, idxSc: it.idxSc, valSc: it.valSc}
	prevLoop, prevBuilding := t.loop, t.building
	t.loop = &loopBuild{parent: eb.parent, row: row}
	t.building = true
	nodes, err := t.buildInto(eb, eb.arm, it.sc, true)
	t.building = prevBuilding
	t.loop = prevLoop
	if err != nil {
		t.setErr(err)
	}
	row.nodes = nodes
	row.fullLen = len(nodes)
	if len(row.nodes) > 0 && !t.suppressHooks {
		for _, fn := range t.eachHooks[eb.listName] {
			fn(row.nodes[0].node, it.pair.value)
		}
	}
	return row
}

// refillNested brings the loops built inside a reused row up to date with the
// item's new fields.
func (t *Tree) refillNested(row *loopRow) {
	for _, nested := range t.eachs {
		if nested.owner == row && !nested.dead {
			t.fillEach(nested)
		}
	}
}

// removeRow drops every node of a row at once.
func (t *Tree) removeRow(row *loopRow) {
	for _, n := range row.nodes {
		if t.live(n) {
			t.Remove(n.Node())
		}
	}
	row.nodes = nil
}

// leaveRow removes a row that the data no longer names. A node with an out
// keeps its box and picture until the effect ends; the rest go at once.
func (t *Tree) leaveRow(eb *eachBlock, row *loopRow, index int) bool {
	kept := row.nodes[:0]
	animating := false
	missing := false
	for _, n := range row.nodes {
		if n.Visible() && n.hasExit() {
			n.removeAfterExit = true
			n.SetVisible(false)
			kept = append(kept, n)
			animating = true
			continue
		}
		missing = true
		if t.live(n) {
			t.Remove(n.Node())
		}
	}
	row.nodes = kept
	row.revivable = animating && !missing && !row.hasNested && len(row.controls) == 0 && t.rowNodesLive(row)
	return animating
}

// dropLeaving removes rows whose out was cut short by another fill. A data
// change starts a new order, and the old block cannot stay over it.
func (t *Tree) dropLeaving(eb *eachBlock) {
	if len(eb.leaving) == 0 {
		return
	}
	for _, lr := range eb.leaving {
		for _, n := range lr.row.nodes {
			n.removeAfterExit = false
			if t.live(n) {
				t.Remove(n.Node())
			}
		}
		lr.row.nodes = nil
	}
	eb.leaving = nil
}

// placeRows puts the loop's nodes back in its slot, in the order the fill
// decided, without disturbing the siblings around the block.
func (t *Tree) placeRows(eb *eachBlock, seq []*NodeBase, old, active []*loopRow, leaving []*leavingRow) {
	loop := make(map[*NodeBase]bool, len(seq)+len(eb.nodes))
	for _, row := range old {
		for _, n := range row.nodes {
			loop[n] = true
		}
	}
	for _, row := range active {
		for _, n := range row.nodes {
			loop[n] = true
		}
	}
	for _, lr := range leaving {
		for _, n := range lr.row.nodes {
			loop[n] = true
		}
	}
	for _, n := range eb.nodes {
		loop[n] = true
	}
	base := make([]*NodeBase, 0, len(eb.parent.kids))
	for _, k := range eb.parent.kids {
		if !loop[k] {
			base = append(base, k)
		}
	}
	at := min(eb.at, len(base))
	out := make([]*NodeBase, 0, len(base)+len(seq))
	out = append(out, base[:at]...)
	out = append(out, seq...)
	out = append(out, base[at:]...)
	eb.parent.kids = out
}

// moveRowsToSlot is the index path's slot move: the rows were appended while
// they were built, and go back where the loop was declared.
func (t *Tree) moveRowsToSlot(eb *eachBlock, start int) {
	k := eb.parent.kids
	if added := k[start:]; len(added) > 0 {
		at := min(eb.at, start)
		if at < start {
			out := make([]*NodeBase, 0, len(k))
			out = append(out, k[:at]...)
			out = append(out, added...)
			out = append(out, k[at:start]...)
			eb.parent.kids = out
		}
	}
}

// insertNodes inserts nodes at i, keeping the rest of the order.
func insertNodes(nodes []*NodeBase, i int, add []*NodeBase) []*NodeBase {
	if i < 0 {
		i = 0
	}
	if i > len(nodes) {
		i = len(nodes)
	}
	out := make([]*NodeBase, 0, len(nodes)+len(add))
	out = append(out, nodes[:i]...)
	out = append(out, add...)
	out = append(out, nodes[i:]...)
	return out
}

// rowKey evaluates the first direct member's key. An element inside an if arm
// is not a direct member, so a conditional row needs its key on the element
// the condition shows.
func (t *Tree) rowKey(eb *eachBlock, sc *scope) (string, bool) {
	for _, m := range eb.arm {
		el, ok := m.(*syntax.Element)
		if !ok {
			continue
		}
		p := el.Prop("key")
		if p == nil {
			continue
		}
		c := evalCtx{tree: t, sc: sc, src: eb.src, scopeID: eb.setupScope, node: eb.parent}
		if v, ok := c.eval(p.Value, 0); ok {
			if key, ok := keyString(v); ok {
				return key, true
			}
		}
	}
	return "", false
}

// keyString canonicalizes a scalar key. Numbers use the same spelling a format
// verb would, so 7 and "7" name the same row.
func keyString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

// warnf reports a recoverable problem without stopping a fill. It prefers
// the app's warning channel; a tree built with only an error hook still hears
// about it, the way an older build did.
func (t *Tree) warnf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if t.warn != nil {
		t.warn(msg)
		return
	}
	if t.report != nil {
		t.report(fmt.Errorf("%s", msg))
	}
}

// armKeyable reports whether a loop body writes a key on a direct member.
func armKeyable(members []syntax.Member) bool {
	for _, m := range members {
		if el, ok := m.(*syntax.Element); ok && el.Prop("key") != nil {
			return true
		}
	}
	return false
}

// rangeValue resolves what a loop walks. A list is not a value to the expression
// engine (nothing may read it in a property), so the bridge namespace is read
// here directly.
func (t *Tree) rangeValue(eb *eachBlock) (any, bool) {
	if id, ok := eb.rng.(*syntax.Ident); ok {
		for s := eb.scope; s != nil; s = s.parent {
			if s.name == id.Val {
				return s.value, true
			}
		}
	}
	if ref, ok := eb.rng.(*syntax.Ref); ok {
		switch ref.ID {
		case "store":
			src := ref.Src
			if src == "" {
				src = eb.src
			}
			if len(ref.Path) == 0 || t.storeFor(ref.Prop, src) == nil {
				return nil, false
			}
			if v, ok := t.vars[ref.Prop+"."+ref.Path[0]]; ok {
				return rawPath(v, ref.Path[1:])
			}
			return nil, false
		case "props":
			return nil, false // props are substituted before the tree is built
		}
		if eb.scope != nil {
			if v, ok := scopeValueAll(eb.scope, ref.ID, ref.Prop); ok {
				return rawPath(v, ref.Path)
			}
		}
	}
	c := evalCtx{tree: t, sc: eb.scope, src: eb.src, scopeID: eb.setupScope}
	return c.eval(eb.rng, 0)
}

// dataPath walks the fields a reference names after its first one, so
// bridge.device.Name reads inside the shape row the bridge holds. The steps
// before the last stay raw, because a shape field is a map or a struct and only
// the final value is turned into an expression value.
func dataPath(item any, path []string) (any, bool) {
	for i, field := range path {
		if i == len(path)-1 {
			return dataValue(item, field)
		}
		v, ok := rawField(item, field)
		if !ok {
			return nil, false
		}
		item = v
	}
	return item, true
}

// rawPath is dataPath without normalizing, so a loop can range over a list a
// shape holds.
func rawPath(item any, path []string) (any, bool) {
	for _, field := range path {
		v, ok := rawField(item, field)
		if !ok {
			return nil, false
		}
		item = v
	}
	return item, true
}

// scopeValueAll is dataValue without normalizing, so a list field of a row can
// be ranged over.
func scopeValueAll(sc *scope, name, field string) (any, bool) {
	for s := sc; s != nil; s = s.parent {
		if s.name != name {
			continue
		}
		if v, ok := rawField(s.value, field); ok {
			return v, true
		}
	}
	return nil, false
}

// rawField reads one field without turning it into an expression value.
func rawField(item any, field string) (any, bool) {
	if item == nil {
		return nil, false
	}
	if m, ok := item.(map[string]any); ok {
		return mapField(m, field)
	}
	rv := reflect.ValueOf(item)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.PkgPath != "" {
				continue
			}
			if n := dataFieldName(f); n != "" && fieldMatches(n, field) {
				return rv.Field(i).Interface(), true
			}
		}
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		return reflectMapField(rv, field)
	}
	return nil, false
}

// rangePair is one iteration: the key (index or map key) and the value.
type rangePair struct {
	key, value any
}

// rangePairs evaluates what a loop walks and lays out its iterations, exactly as
// Go's range does: a slice gives index and element, a map gives key and value,
// and a number counts from zero.
func (t *Tree) rangePairs(eb *eachBlock) ([]rangePair, bool) {
	v, ok := t.rangeValue(eb)
	if !ok {
		return nil, false
	}
	if items, isList := sliceItems(v); isList {
		out := make([]rangePair, len(items))
		for i, item := range items {
			out[i] = rangePair{key: float64(i), value: item}
		}
		return out, true
	}
	if m, isMap := mapItems(v); isMap {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]rangePair, len(keys))
		for i, k := range keys {
			out[i] = rangePair{key: k, value: m[k]}
		}
		return out, true
	}
	if n, ok := normalize(v); ok {
		f, isNum := n.(float64)
		if !isNum {
			return nil, false
		}
		count := int(f)
		if count < 0 {
			count = 0
		}
		out := make([]rangePair, count)
		for i := range out {
			out[i] = rangePair{key: float64(i), value: float64(i)}
		}
		return out, true
	}
	return nil, false
}

// collect records a direct node of the current loop row, so a later continue
// or break knows where the row's remaining nodes start.
func (t *Tree) collect(n *NodeBase, parent *NodeBase) {
	if t.loop == nil || parent != t.loop.parent || n == nil {
		return
	}
	t.loop.row.nodes = append(t.loop.row.nodes, n)
}

// applyLoopControls applies the first reached continue or break in a row. It
// removes the nodes that follow the statement from the tree and reports
// whether the loop should stop building later iterations.
func (t *Tree) applyLoopControls(row *loopRow) bool {
	done := map[*condBranch]bool{}
	for _, c := range row.controls {
		if c.arm != nil && !t.branchOK(c.arm, done) {
			continue
		}
		keep := c.after
		if keep > len(row.nodes) {
			keep = len(row.nodes)
		}
		for _, n := range row.nodes[keep:] {
			t.Remove(n.node)
		}
		row.nodes = row.nodes[:keep]
		return c.brk
	}
	return false
}

// buildInto builds one member list under the block's parent with sc in scope and
// returns the nodes it added.
func (t *Tree) buildInto(eb *eachBlock, members []syntax.Member, sc *scope, cloning bool) ([]*NodeBase, error) {
	before := len(eb.parent.kids)
	prevScope, prevCloning := t.scope, t.cloning
	t.scope = sc
	// A row's ids stay on the nodes, so two rows of
	// the same arm do not collide; reach them with ui.Descendant.
	t.cloning = cloning
	err := t.buildMembers(members, eb.parent, eb.hooks, nil)
	t.scope, t.cloning = prevScope, prevCloning
	return append([]*NodeBase(nil), eb.parent.kids[before:]...), err
}

// live reports whether b is still attached to the tree.
func (t *Tree) live(b *NodeBase) bool {
	if t.Root == nil {
		return true // still building
	}
	for n := b; n != nil; n = n.parent {
		if n == &t.Root.NodeBase {
			return true
		}
	}
	return false
}

// retain keeps a detached authoring node in the expression pass across prune:
// its cells still feed the node that adopted it.
func (t *Tree) retain(b *NodeBase) {
	if t.retained == nil {
		t.retained = map[*NodeBase]struct{}{}
	}
	t.retained[b] = struct{}{}
}

// prune drops registrations of nodes that are no longer in the tree, which is
// what a rebuilt {#each} leaves behind.
func (t *Tree) prune() {
	live := t.live
	keepExprs := t.exprNodes[:0]
	for _, b := range t.exprNodes {
		if live(b) {
			keepExprs = append(keepExprs, b)
			continue
		}
		// A detached authoring node (a palette's Command) keeps its cells alive
		// for its owner, so its expressions still resolve after a list rebuild.
		if _, ok := t.retained[b]; ok {
			keepExprs = append(keepExprs, b)
		}
	}
	t.exprNodes = keepExprs

	keepConds := t.conds[:0]
	for _, cb := range t.conds {
		alive := len(cb.nodes) == 0
		for _, n := range cb.nodes {
			if live(n) {
				alive = true
				break
			}
		}
		if alive {
			keepConds = append(keepConds, cb)
		}
	}
	t.conds = keepConds

	keepMods := t.modifierNodes[:0]
	for _, b := range t.modifierNodes {
		if live(b) {
			keepMods = append(keepMods, b)
		}
	}
	t.modifierNodes = keepMods

	keepColors := t.colorNodes[:0]
	for _, b := range t.colorNodes {
		if live(b) {
			keepColors = append(keepColors, b)
		}
	}
	t.colorNodes = keepColors

	keepTransitions := t.transitionNodes[:0]
	for _, b := range t.transitionNodes {
		if live(b) {
			keepTransitions = append(keepTransitions, b)
		}
	}
	t.transitionNodes = keepTransitions

	keepShadows := t.shadowNodes[:0]
	for _, b := range t.shadowNodes {
		if live(b) {
			keepShadows = append(keepShadows, b)
		}
	}
	t.shadowNodes = keepShadows

	// An {#each} inside a rebuilt row is gone with the row: a new one was built
	// while the rows were made. Its parent can be the shared element above the
	// outer loop, so checking only the parent would keep the stale inner loop and
	// let the next SetData fill it into the same parent a second time.
	keepEachs := t.eachs[:0]
	for _, eb := range t.eachs {
		alive := live(eb.parent) && (eb.owner == nil || !eb.owner.dead)
		if alive && len(eb.nodes) > 0 {
			alive = false
			for _, n := range eb.nodes {
				if live(n) {
					alive = true
					break
				}
			}
		}
		if alive {
			keepEachs = append(keepEachs, eb)
		} else {
			eb.dead = true
		}
	}
	t.eachs = keepEachs
}

// sliceItems turns a data value into its elements. A nil or non-slice value is
// an empty list, because the first frame runs before the app has fetched.
func sliceItems(v any) ([]any, bool) {
	if v == nil {
		return nil, false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

// mapItems turns a map value into its entries, keyed by a string.
func mapItems(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	out := make(map[string]any, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		out[iter.Key().String()] = iter.Value().Interface()
	}
	return out, true
}

// dataValue reads one field of a data item: a struct field by `json` tag or
// name, or a map key. It returns a value an expression can use.
func dataValue(item any, field string) (any, bool) {
	if item == nil {
		return nil, false
	}
	if m, ok := item.(map[string]any); ok {
		v, ok := mapField(m, field)
		if !ok {
			return nil, false
		}
		return normalizeField(v)
	}
	rv := reflect.ValueOf(item)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.PkgPath != "" {
				continue
			}
			if fieldMatches(dataFieldName(f), field) {
				return normalizeField(rv.Field(i).Interface())
			}
		}
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		got, ok := reflectMapField(rv, field)
		if !ok {
			return nil, false
		}
		return normalizeField(got)
	}
	return nil, false
}

// mapField reads a map entry by name: exact first, then ignoring case, so
// `row.Title` reads the `"title"` a Go map holds.
func mapField(m map[string]any, field string) (any, bool) {
	if v, ok := m[field]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, field) {
			return v, true
		}
	}
	return nil, false
}

// reflectMapField reads a reflect map entry by name, exact then ignoring case.
func reflectMapField(rv reflect.Value, field string) (any, bool) {
	if v := rv.MapIndex(reflect.ValueOf(field)); v.IsValid() {
		return v.Interface(), true
	}
	iter := rv.MapRange()
	for iter.Next() {
		if strings.EqualFold(iter.Key().String(), field) {
			return iter.Value().Interface(), true
		}
	}
	return nil, false
}

// fieldMatches compares a design name with the name a Go value carries. The two
// differ only in the first letter's case often enough (`Title` against `title`)
// that the comparison ignores case.
func fieldMatches(got, want string) bool {
	return got != "" && strings.EqualFold(got, want)
}

// dataFieldName is the design-side name of a struct field: its `goi` tag when
// it has one, otherwise the field name with a lower first letter. A `-` tag
// hides the field.
func dataFieldName(f reflect.StructField) string {
	if tag, ok := f.Tag.Lookup("goi"); ok {
		name := strings.Split(tag, ",")[0]
		if name == "-" {
			return ""
		}
		if name != "" {
			return name
		}
	}
	if f.Name == "" {
		return ""
	}
	return strings.ToLower(f.Name[:1]) + f.Name[1:]
}

// normalize turns a Go value into the types the expression engine knows.
func normalize(v any) (any, bool) {
	switch x := v.(type) {
	case nil:
		return nil, false
	case string:
		return x, true
	case bool:
		return x, true
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return x, true
	case uint64:
		return float64(x), true
	}
	// A named string or integer type, such as an enum the app declared.
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String:
		return rv.String(), true
	case reflect.Bool:
		return rv.Bool(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint64:
		return float64(rv.Uint()), true
	case reflect.Float32, reflect.Float64:
		return rv.Float(), true
	case reflect.Array:
		// A fixed array is a coordinate, [lon, lat], which a list reads as a
		// nested list. A slice is not normalized here: a loop walks it, and
		// normalizeData decides when it is a value.
		out := make([]any, rv.Len())
		for i := range out {
			n, ok := normalize(rv.Index(i).Interface())
			if !ok {
				return nil, false
			}
			out[i] = n
		}
		return out, true
	case reflect.Pointer:
		if rv.IsNil() {
			return nil, false
		}
		return normalize(rv.Elem().Interface())
	}
	return nil, false
}

// scopeRawVar reads a loop variable without normalizing it, so an inline
// function receives a row shape which the generated converter can turn into the
// declared Go type.
func scopeRawVar(sc *scope, name string) (any, bool) {
	for s := sc; s != nil; s = s.parent {
		if s.name == name {
			return s.value, true
		}
	}
	return nil, false
}

// scopeVar resolves a bare loop variable name to its value.
func scopeVar(sc *scope, name string) (any, bool) {
	for s := sc; s != nil; s = s.parent {
		if s.name == name {
			return normalize(s.value)
		}
	}
	return nil, false
}

// scopeValue resolves `name.field` against the loop scopes of a node.
func scopeValue(sc *scope, name, field string) (any, bool) {
	for s := sc; s != nil; s = s.parent {
		if s.name != name {
			continue
		}
		return dataValue(s.value, field)
	}
	return nil, false
}

// normalizeData turns a data variable into the type the expression engine uses.
// A list becomes a list value, so a list property can read it (a coordinate
// list from an API); the loop path does not use this, it walks the raw slice.
// normalizeField keeps a list or a map raw, because a loop has to walk it and
// a shape row inside it is not an expression value on its own. Scalars go
// through normalizeData.
func normalizeField(v any) (any, bool) {
	if _, ok := sliceItems(v); ok {
		return v, true
	}
	if _, ok := mapItems(v); ok {
		return v, true
	}
	return normalizeData(v)
}

func normalizeData(v any) (any, bool) {
	if items, isList := sliceItems(v); isList {
		out := make([]any, len(items))
		for i, it := range items {
			// Nested lists are values too: a [][]float64 is a coordinate list
			// (a list of [lon, lat] pairs), not a list of scalars.
			n, ok := normalizeData(it)
			if !ok {
				return nil, false
			}
			out[i] = n
		}
		return out, true
	}
	return normalize(v)
}

// valueFits reports whether v can feed a store field declared as t. The
// design type is a declaration rather than a Go type identity, so the check
// uses the value's Go kind and recurses into a list's element type.
func valueFits(v any, t syntax.Type) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch t.Kind {
	case syntax.TypeSlice:
		if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			return false
		}
		return t.Elem == nil || rv.Len() == 0 || valueFits(rv.Index(0).Interface(), *t.Elem)
	case syntax.TypeMap:
		return rv.Kind() == reflect.Map
	case syntax.TypeFunc:
		return rv.Kind() == reflect.Func
	}
	switch t.Name {
	case "bool":
		return rv.Kind() == reflect.Bool
	case "string":
		return rv.Kind() == reflect.String
	case "color":
		return rv.Kind() == reflect.Uint32
	}
	if isNumericName(t.Name) {
		return isNumericKind(rv.Kind())
	}
	// A declared shape or a type built from a primitive: Go supplies a struct
	// or a map for the former and a scalar for the latter.
	switch rv.Kind() {
	case reflect.Struct, reflect.Map, reflect.String, reflect.Bool:
		return true
	}
	return isNumericKind(rv.Kind())
}

func isNumericKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// zeroRuntime is Go's zero value for a declared bridge type, so an unset
// variable still reads (`Count: 0`, `Name: ""`). A slice or a map starts empty;
// a handler has no value to fake.
func zeroRuntime(t syntax.Type) (any, bool) {
	switch t.Kind {
	case syntax.TypeSlice:
		return []any{}, true
	case syntax.TypeMap:
		return map[string]any{}, true
	case syntax.TypeFunc:
		return nil, false
	}
	switch t.Name {
	case "bool":
		return false, true
	case "string":
		return "", true
	case "color":
		return uint32(0), true
	}
	if isNumericName(t.Name) {
		return float64(0), true
	}
	return nil, false
}

// isNumericName reports whether a declared type is a Go number.
func isNumericName(name string) bool {
	switch name {
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "byte", "rune":
		return true
	}
	return false
}

// RefreshLoops rebuilds every range block after handlers are registered. A
// range over a store handler cannot be evaluated while the tree is built,
// because Bind runs after it; the first refresh fills those loops with the
// values the handlers return.
func (t *Tree) RefreshLoops() {
	if t == nil {
		return
	}
	for _, eb := range append([]*eachBlock(nil), t.eachs...) {
		// Fill a hidden handler loop too: showing its arm later must not reveal
		// an empty list built while the handler did not exist.
		if callsHandler(eb.rng) {
			t.fillEach(eb)
		}
	}
	if t.Root != nil {
		t.Root.mark(DirtyLayout)
	}
}

// callsHandler reports whether a range names a store handler call, which is the
// only kind of range that has to wait for Bind. A range over store data or a
// setup value was already filled while the tree was built.
func callsHandler(v syntax.Value) bool {
	switch x := v.(type) {
	case *syntax.Call:
		if x.Callee != nil && x.Callee.ID == "store" {
			return true
		}
		for _, a := range x.Args {
			if callsHandler(a) {
				return true
			}
		}
	case *syntax.Binary:
		return callsHandler(x.Left) || callsHandler(x.Right)
	case *syntax.Unary:
		return callsHandler(x.X)
	case *syntax.Ternary:
		return callsHandler(x.Cond) || callsHandler(x.Then) || callsHandler(x.Else)
	case *syntax.Index:
		return callsHandler(x.Base) || callsHandler(x.Key)
	}
	return false
}
