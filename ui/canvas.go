package ui

import "github.com/goi-gui/goi/internal/tree"

// NewDrawPath starts a path for Canvas painter FillPath and StrokePath. It is a
// shorthand for tree.NewDrawPath, exposed so app code needs only the ui import.
func NewDrawPath() *DrawPath { return tree.NewDrawPath() }
