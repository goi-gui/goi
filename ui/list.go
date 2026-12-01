package ui

import (
	"fmt"

	"github.com/goi-gui/goi/internal/tree"
)

// Descendant finds an element by its .goi id inside a subtree, root included.
// It reaches the scoped ids of a {#each} row, which Tree.ByID does not index.
func Descendant[T Node](root Node, id string) (T, error) {
	var zero T
	if root == nil || root.Base().TreeRef() == nil {
		return zero, fmt.Errorf("ui: no element with id %q", id)
	}
	n, ok := tree.Find(root, id)
	if !ok {
		return zero, fmt.Errorf("ui: no element with id %q", id)
	}
	t, ok := n.(T)
	if !ok {
		return zero, fmt.Errorf("ui: element %q is %s, not %T", id, n.Kind(), zero)
	}
	return t, nil
}

// Remove detaches a node from the tree, including its subtree. A list built by
// a {#each} loop is rebuilt by Store.SetData; this is for a node that should
// simply go away.
func Remove(w *Window, n Node) {
	if w == nil || w.tree == nil || n == nil {
		return
	}
	w.tree.Remove(n)
}
