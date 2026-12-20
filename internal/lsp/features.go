package lsp

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// diagnostic is one published problem, in LSP shape.
type diagnostic struct {
	Range    rng    `json:"range"`
	Severity int    `json:"severity"` // 1 error, 2 warning, 3 info, 4 hint
	Source   string `json:"source"`
	Message  string `json:"message"`
}

// parseDoc parses an open document. A `*.store.goi` file has no root element,
// so it uses the store parser; every other file is a page or fragment.
func (s *Server) parseDoc(d *document) (*syntax.File, syntax.Diagnostics) {
	if d == nil {
		return nil, nil
	}
	if strings.HasSuffix(d.path, ".store.goi") {
		return syntax.ParseStore([]byte(d.text), filepath.Base(d.path))
	}
	f, diag := syntax.Parse(d.text)
	if f == nil || s == nil {
		return f, diag
	}
	// The open page may be incomplete while the editor types, so the stores are
	// scanned on their own instead of loading the whole design.
	stores, shapes := s.globalStores(d)
	for _, st := range stores {
		if f.Store(st.Name) == nil {
			f.Stores = append(f.Stores, st)
		}
	}
	for _, sh := range shapes {
		if f.Shape(sh.Name) == nil {
			f.Shapes = append(f.Shapes, sh)
		}
	}
	return f, diag
}

// globalStores scans the *.store.goi files under the document's container. A
// short cache keeps one keystroke from repeating the walk for every completion
// path; a new or edited store shows up within the cache window.
func (s *Server) globalStores(d *document) ([]syntax.DataStore, []syntax.DataShape) {
	fsys, _ := s.designOverlay(d)
	if s.storeRoot == fsys.dir && time.Since(s.storeAt) < 300*time.Millisecond {
		return s.storeStores, s.storeShapes
	}
	stores, shapes, _ := asset.ScanStores(fsys)
	s.storeRoot, s.storeAt = fsys.dir, time.Now()
	s.storeStores, s.storeShapes = stores, shapes
	return stores, shapes
}

// validate parses and validates one open document, publishing diagnostics to
// every file they point at (a broken import is reported in the fragment, not in
// the entry file).
func (s *Server) validate(d *document) {
	idx := newLineIndex(d.text)
	if _, diag := s.parseDoc(d); !diag.Empty() {
		s.publish(d.uri, convertDiags(idx, diag))
		return
	}

	fsys, name := s.designOverlay(d)
	if strings.HasSuffix(name, ".store.goi") {
		bundle, diag := asset.LoadStore(fsys, name)
		if !diag.Empty() {
			s.publishDiagSet(d, idx, diag, bundle)
			return
		}
		_, vdiag := schema.ValidateStore(bundle.File)
		s.publishDiagSet(d, idx, vdiag, bundle)
		return
	}
	bundle, diag := asset.Load(fsys, name)
	if !diag.Empty() {
		// The bundle carries the sources it managed to read, so each diagnostic
		// can land in its own file.
		s.publishDiagSet(d, idx, diag, bundle)
		return
	}
	// The editor never requires a Window root: a design split into pages has
	// many roots, and the runtime is where the entry point is checked.
	_, vdiag := schema.Validate(bundle.File)
	vdiag = append(vdiag, schema.SetupDiagnostics(bundle.File)...)
	vdiag = append(vdiag, schema.InlineDiagnostics(bundle.File)...)
	s.publishDiagSet(d, idx, vdiag, bundle)
}

// publishDiagSet groups diagnostics by file and publishes each group, then
// clears any file in this design that no longer has one.
func (s *Server) publishDiagSet(d *document, idx lineIndex, diag syntax.Diagnostics, bundle *asset.Bundle) {
	root, _ := s.designRootFor(d)
	byURI := map[string]syntax.Diagnostics{}
	for _, item := range diag {
		// An empty Src means "the file being validated".
		uri := d.uri
		if item.Src != "" {
			target := filepath.Join(root, filepath.FromSlash(item.Src))
			if filepath.Clean(target) != filepath.Clean(d.path) {
				uri = pathToURI(target)
			}
		}
		byURI[uri] = append(byURI[uri], item)
	}

	for uri, items := range byURI {
		useIdx := idx
		if uri != d.uri {
			// Each file has its own offsets, so the index follows the file.
			if body, ok := bundle.Sources[items[0].Src]; ok {
				useIdx = newLineIndex(body)
			}
		}
		s.publish(uri, convertDiags(useIdx, items))
	}
	// A fix removes the squiggle from files that had one.
	for uri := range s.published {
		if _, ok := byURI[uri]; ok {
			continue
		}
		if _, ok := relUnder(root, uriToPath(uri)); ok {
			s.publish(uri, nil)
		}
	}
}

// convertDiags turns parser diagnostics into LSP diagnostics for one file.
func convertDiags(idx lineIndex, diag syntax.Diagnostics) []diagnostic {
	if len(diag) == 0 {
		return nil
	}
	out := make([]diagnostic, 0, len(diag))
	for _, item := range diag {
		msg := item.Message
		if item.Hint != "" {
			msg += fmt.Sprintf(" (did you mean %q?)", item.Hint)
		}
		out = append(out, diagnostic{
			Range:    idx.at(int(item.Pos), int(item.End)),
			Severity: 1,
			Source:   "goipls",
			Message:  msg,
		})
	}
	return out
}
