package tree

// Remove detaches a node and its subtree from the tree. Ids that were
// registered for the node go with it, so a later lookup is a plain not-found.
func (t *Tree) Remove(n Node) {
	if n == nil {
		return
	}
	b := n.Base()
	if b.parent == nil {
		return
	}
	p := b.parent
	for i, k := range p.kids {
		if k == b {
			p.kids = append(p.kids[:i], p.kids[i+1:]...)
			break
		}
	}
	b.parent = nil
	// A fragment instance whose root leaves the tree gives its setup state
	// back, so a list that adds and removes rows does not keep every copy.
	t.releaseInstances(b)
	// Ids that were registered for this node are gone with it; a later lookup
	// of a removed id is a plain not-found, which is what an app expects.
	if b.id != "" {
		if cur, ok := t.ids[b.id]; ok && cur == n {
			delete(t.ids, b.id)
		}
	}
	p.mark(DirtyLayout)
	if b.floats {
		// A removed panel must stop lifting the branch it lived in.
		t.recomputeFloats()
	}
}

// releaseInstances drops the setup state of every fragment instance root that
// leaves with a removed subtree, and forgets the node that owned each copy.
func (t *Tree) releaseInstances(root *NodeBase) {
	if t == nil || root == nil || len(t.scopeRoots) == 0 {
		return
	}
	stack := []*NodeBase{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id := n.inst; id != "" && t.scopeRoots[id] == n {
			delete(t.scopeRoots, id)
			delete(t.instances, id)
			if n.hooks != nil && n.hooks.Release != nil && n.AST != nil {
				n.hooks.Release(n.AST.Src, id)
			}
		}
		stack = append(stack, n.kids...)
	}
}

// recomputeFloats rebuilds the "subtree holds a floating panel" flags. It runs
// only when a floating subtree left the tree, so a whole-list refill of ordinary
// rows never pays for it.
func (t *Tree) recomputeFloats() {
	all := t.All()
	for _, n := range all {
		n.Base().floats = false
	}
	for _, n := range all {
		if p, ok := n.(*Popover); ok && p.Panel != nil {
			for a := p.Panel.Base(); a != nil && !a.floats; a = a.parent {
				a.floats = true
			}
		}
		if _, ok := n.(*Select); ok {
			for a := n.Base(); a != nil && !a.floats; a = a.parent {
				a.floats = true
			}
		}
	}
}

// Find returns the descendant of root whose .goi id is id, root included. A
// {#each} row's ids are scoped, so a row is reachable this way but not through
// Tree.ByID.
func Find(root Node, id string) (Node, bool) {
	if root == nil || id == "" {
		return nil, false
	}
	var out Node
	var walk func(*NodeBase) bool
	walk = func(b *NodeBase) bool {
		if b.id == id {
			out = b.node
			return true
		}
		for _, k := range b.kids {
			if walk(k) {
				return true
			}
		}
		return false
	}
	walk(root.Base())
	return out, out != nil
}
