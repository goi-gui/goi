package tree

// TreeView is a vertical group of TreeItems. It lays them out like a Column
// (one after another, with the container's spacing) and stretches each row to
// its own width by default, so a tree lines up at the right edge.
//
//	TreeView {
//		TreeItem {
//			label: "Documents"
//			expanded: true
//			TreeItem { label: "Report.pdf" }
//		}
//	}
type TreeView struct{ Container }

// Kind implements Node.
func (*TreeView) Kind() string              { return "TreeView" }
func (c *TreeView) namedProps() []NamedProp { return c.Container.namedProps() }
