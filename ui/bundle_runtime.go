//go:build !goi_compiled

package ui

import (
	"io/fs"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// loadBundle reads the design and returns the expanded bundle. The error carries
// diagnostics formatted against the file each problem came from.
func loadBundle(fsys fs.FS, name string) (*asset.Bundle, error) {
	b, diag := asset.Load(fsys, name)
	if !diag.Empty() {
		return nil, &loadError{diag: diag, sources: b.Sources, name: name}
	}
	if _, diag := schema.ValidateEntry(b.File); !diag.Empty() {
		return nil, &loadError{diag: diag, sources: b.Sources, name: name}
	}
	if diag := schema.InlineDiagnostics(b.File); !diag.Empty() {
		return nil, &loadError{diag: diag, sources: b.Sources, name: name}
	}
	return b, nil
}

// loadError carries diagnostics so the caller can render them with snippets from
// every file that took part.
type loadError struct {
	diag    syntax.Diagnostics
	sources map[string][]byte
	name    string
}

func (e *loadError) Error() string {
	return e.diag.FormatFiles(e.name, e.sources[e.name], e.sources)
}
