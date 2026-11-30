package lsp

import (
	"encoding/json"
	"go/token"

	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// hasParentStep reports whether a reference walks to an enclosing element,
// either as `parent.…` or through an id (`card.parent.…`).
func hasParentStep(r *syntax.Ref) bool {
	if r.ID == "parent" || r.Prop == "parent" {
		return true
	}
	for _, step := range r.Path {
		if step == "parent" {
			return true
		}
	}
	return false
}

// refSegmentRange is the byte range of one dotted segment of a reference:
// 0 is the base name, 1 the property, 2 and up the path.
func refSegmentRange(r *syntax.Ref, seg int) (int, int) {
	if seg == 0 {
		return int(r.At), int(r.At) + len(r.ID)
	}
	start := int(r.At) + len(r.ID) + 1
	if seg == 1 {
		return start, start + len(r.Prop)
	}
	start += len(r.Prop) + 1
	for i, field := range r.Path {
		if i+2 == seg {
			return start, start + len(field)
		}
		start += len(field) + 1
	}
	return 0, 0
}

// parentTarget resolves the element a `parent` segment names. The base of a
// `parent.` reference is the element under the cursor; an id starts at the
// element it declares. Every step up moves one element, so the property
// segment names the last element the chain reached.
func parentTarget(file *syntax.File, r *syntax.Ref, off int) (*syntax.Element, bool) {
	seg := refSegment(r, off)
	if seg < 0 {
		return nil, false
	}
	propertySeg := 1 + len(r.Path)
	baseOff := off
	steps := 0
	if r.ID == "parent" {
		switch {
		case seg == 0:
			steps = 1
		case seg < propertySeg:
			steps = seg + 1
		default:
			steps = seg
		}
	} else {
		id, ok := idElementAt(file, r.ID)
		if !ok {
			return nil, false
		}
		baseOff = id.at
		switch {
		case seg == 0:
			steps = 0
		case seg < propertySeg:
			steps = seg
		default:
			steps = seg - 1
		}
	}
	chain := elementChain(file, baseOff)
	i := len(chain) - 1 - steps
	if i < 0 {
		return nil, false
	}
	return chain[i], true
}

// parentProperty returns the property name when the cursor sits on the last
// segment of a parent chain, rather than on the base or a step word.
func parentProperty(r *syntax.Ref, off int) (string, bool) {
	if refSegment(r, off) != 1+len(r.Path) {
		return "", false
	}
	if len(r.Path) == 0 {
		return r.Prop, true
	}
	return r.Path[len(r.Path)-1], true
}

// propertyOf returns the declaration of a property on an element, for a
// definition that lands on the line the design wrote it.
func propertyOf(e *syntax.Element, name string) *syntax.Property {
	for _, p := range e.Props() {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// idOccurrences lists every range that names id: its declaration and each
// `id.` reference, in source order.
func idOccurrences(file *syntax.File, id string) [][2]int {
	var out [][2]int
	for _, e := range fileIDElements(file) {
		if e.name == id {
			out = append(out, [2]int{e.at, e.at + len(id)})
		}
	}
	walkFileValues(file, func(v syntax.Value) {
		if r, ok := v.(*syntax.Ref); ok && r.ID == id {
			out = append(out, [2]int{int(r.At), int(r.At) + len(id)})
		}
	})
	return out
}

// idAt returns the declared id under off, which is what references and rename
// work on. A reference to an id the file does not declare is not renamed.
func idAt(file *syntax.File, off int) (string, int, int, bool) {
	for _, e := range fileIDElements(file) {
		if off >= e.at && off <= e.at+len(e.name) {
			return e.name, e.at, e.at + len(e.name), true
		}
	}
	if r := refAt(file, off); r != nil && off >= int(r.At) && off <= int(r.At)+len(r.ID) {
		for _, e := range fileIDElements(file) {
			if e.name == r.ID {
				return e.name, int(r.At), int(r.At) + len(r.ID), true
			}
		}
	}
	return "", 0, 0, false
}

// references lists every place the id or setup name under the cursor appears.
func (s *Server) references(raw json.RawMessage) any {
	d, pos, ok := s.atPos(raw)
	if !ok {
		return nil
	}
	file, diag := syntax.Parse(d.text)
	if !diag.Empty() || file == nil {
		return nil
	}
	idx := newLineIndex(d.text)
	if sn, ok := setupNameAt(file, idx.offset(pos)); ok {
		occ := setupOccurrences(file, sn.name, sn.scope)
		out := make([]location, 0, len(occ))
		for _, r := range occ {
			out = append(out, location{URI: d.uri, Range: idx.at(r[0], r[1])})
		}
		return out
	}
	id, _, _, ok := idAt(file, idx.offset(pos))
	if !ok {
		return nil
	}
	out := make([]location, 0, 4)
	for _, r := range idOccurrences(file, id) {
		out = append(out, location{URI: d.uri, Range: idx.at(r[0], r[1])})
	}
	return out
}

// prepareRename reports the id the rename would change, so the editor can show
// it before asking for a new name.
func (s *Server) prepareRename(raw json.RawMessage) any {
	d, pos, ok := s.atPos(raw)
	if !ok {
		return nil
	}
	file, diag := syntax.Parse(d.text)
	if !diag.Empty() || file == nil {
		return nil
	}
	idx := newLineIndex(d.text)
	if sn, ok := setupNameAt(file, idx.offset(pos)); ok {
		return map[string]any{"range": idx.at(sn.start, sn.end), "placeholder": sn.name}
	}
	id, at, end, ok := idAt(file, idx.offset(pos))
	if !ok {
		return nil
	}
	return map[string]any{"range": idx.at(at, end), "placeholder": id}
}

// rename rewrites the id declaration and every reference to it in this file.
func (s *Server) rename(raw json.RawMessage) any {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position struct {
			Line      int `json:"line"`
			Character int `json:"character"`
		} `json:"position"`
		NewName string `json:"newName"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}
	d, ok := s.docs[p.TextDocument.URI]
	if !ok {
		return nil
	}
	file, diag := syntax.Parse(d.text)
	if !diag.Empty() || file == nil {
		return nil
	}
	idx := newLineIndex(d.text)
	off := idx.offset(position{Line: p.Position.Line, Character: p.Position.Character})
	if sn, ok := setupNameAt(file, off); ok {
		if !token.IsIdentifier(p.NewName) {
			return nil
		}
		edits := make([]textEdit, 0, 4)
		for _, r := range setupOccurrences(file, sn.name, sn.scope) {
			edits = append(edits, textEdit{Range: idx.at(r[0], r[1]), NewText: p.NewName})
		}
		return map[string]any{"changes": map[string][]textEdit{d.uri: edits}}
	}
	id, _, _, ok := idAt(file, off)
	if !ok || !schema.ValidID(p.NewName) {
		return nil
	}
	edits := make([]textEdit, 0, 4)
	for _, r := range idOccurrences(file, id) {
		edits = append(edits, textEdit{Range: idx.at(r[0], r[1]), NewText: p.NewName})
	}
	return map[string]any{"changes": map[string][]textEdit{d.uri: edits}}
}

// documentHighlight marks every occurrence of the id under the cursor.
func (s *Server) documentHighlight(raw json.RawMessage) any {
	d, pos, ok := s.atPos(raw)
	if !ok {
		return nil
	}
	file, diag := syntax.Parse(d.text)
	if !diag.Empty() || file == nil {
		return nil
	}
	idx := newLineIndex(d.text)
	type highlight struct {
		Range rng `json:"range"`
		Kind  int `json:"kind"`
	}
	if sn, ok := setupNameAt(file, idx.offset(pos)); ok {
		out := make([]highlight, 0, 4)
		for _, r := range setupOccurrences(file, sn.name, sn.scope) {
			out = append(out, highlight{Range: idx.at(r[0], r[1]), Kind: 1})
		}
		return out
	}
	id, _, _, ok := idAt(file, idx.offset(pos))
	if !ok {
		return nil
	}
	out := make([]highlight, 0, 4)
	for _, r := range idOccurrences(file, id) {
		out = append(out, highlight{Range: idx.at(r[0], r[1]), Kind: 1})
	}
	return out
}

// documentLinks makes each import path clickable, opening the fragment file.
func (s *Server) documentLinks(raw json.RawMessage) any {
	d := s.docFor(raw)
	if d == nil {
		return nil
	}
	file, diag := syntax.Parse(d.text)
	if !diag.Empty() || file == nil {
		return nil
	}
	idx := newLineIndex(d.text)
	type link struct {
		Range  rng    `json:"range"`
		Target string `json:"target"`
	}
	out := make([]link, 0, len(file.Imports))
	for _, imp := range file.Imports {
		start, end, ok := importPathRange(d.text, int(imp.At))
		if !ok {
			continue
		}
		target, ok := s.resolveImport(d, imp.Path)
		if !ok {
			continue
		}
		out = append(out, link{Range: idx.at(start, end), Target: pathToURI(target)})
	}
	return out
}
