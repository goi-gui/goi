package lsp

import (
	"encoding/json"
	"io/fs"
	"path/filepath"

	"github.com/goi-gui/goi/internal/goifmt"
	"github.com/goi-gui/goi/internal/syntax"
)

// textEdit is one edit the client applies. goifmt rewrites the whole document,
// so the server answers with one edit covering every byte.
type textEdit struct {
	Range   rng    `json:"range"`
	NewText string `json:"newText"`
}

// formatting formats a whole document. A file that does not parse comes back
// untouched, which is what a save mid-edit needs.
func (s *Server) formatting(raw json.RawMessage) any {
	d := s.docFor(raw)
	if d == nil {
		return nil
	}
	out := goifmt.Source(d.text)
	if string(out) == string(d.text) {
		return []textEdit{}
	}
	idx := newLineIndex(d.text)
	return []textEdit{{
		Range:   idx.at(0, len(d.text)),
		NewText: string(out),
	}}
}

// ---------------------------------------------------------------- symbols

type symbol struct {
	Name           string   `json:"name"`
	Kind           int      `json:"kind"`
	Range          rng      `json:"range"`
	SelectionRange rng      `json:"selectionRange"`
	Children       []symbol `json:"children,omitempty"`
}

func (s *Server) symbols(raw json.RawMessage) any {
	d := s.docFor(raw)
	if d == nil {
		return nil
	}
	file, diag := s.parseDoc(d)
	if !diag.Empty() || file == nil || file.Root == nil {
		return []symbol{}
	}
	idx := newLineIndex(d.text)
	return []symbol{symbolOf(idx, file.Root, d.text)}
}

func symbolOf(idx lineIndex, e *syntax.Element, src []byte) symbol {
	sym := symbol{
		Name:           e.Name,
		Kind:           19, // Object: a design element, not a language symbol
		Range:          idx.at(int(e.NameAt), int(e.Close)+1),
		SelectionRange: idx.at(int(e.NameAt), int(e.NameAt)+len(e.Name)),
	}
	for _, kid := range e.Children() {
		sym.Children = append(sym.Children, symbolOf(idx, kid, src))
	}
	for _, m := range e.Members {
		if blk, ok := m.(*syntax.Block); ok {
			sym.Children = append(sym.Children, symbolOfBlock(idx, blk, src))
		}
	}
	return sym
}

// symbolOfBlock shows a control block in the outline. Its arms are not nodes, so
// they have no kind of their own; the block is named after its first condition.
func symbolOfBlock(idx lineIndex, blk *syntax.Block, src []byte) symbol {
	name := "if"
	switch {
	case blk.Kind == syntax.BlockContinue:
		name = "continue"
	case blk.Kind == syntax.BlockBreak:
		name = "break"
	case blk.Kind == syntax.BlockFor:
		name = "for"
		if blk.Range != nil {
			name = "for " + sourceSpan(src, int(blk.RangeAt))
		}
	case blk.Kind == syntax.BlockSwitch:
		name = "switch"
		if blk.Subject != nil {
			name = "switch " + sourceSpan(src, int(blk.SubjectAt))
		}
	case len(blk.Branches) > 0 && blk.Branches[0].Cond != nil:
		name = "if " + sourceSpan(src, int(blk.Branches[0].Cond.Pos()))
	}
	end := int(blk.Close) + 1
	if blk.Kind == syntax.BlockContinue || blk.Kind == syntax.BlockBreak {
		end = int(blk.At) + len(name)
	}
	sym := symbol{
		Name:           name,
		Kind:           19,
		Range:          idx.at(int(blk.At), end),
		SelectionRange: idx.at(int(blk.At), end),
	}
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				sym.Children = append(sym.Children, symbolOf(idx, x, src))
			case *syntax.Block:
				sym.Children = append(sym.Children, symbolOfBlock(idx, x, src))
			}
		}
	}
	return sym
}

// ---------------------------------------------------------------- folding

type foldingRange struct {
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Kind      string `json:"kind,omitempty"`
}

func (s *Server) foldingRanges(raw json.RawMessage) any {
	d := s.docFor(raw)
	if d == nil {
		return nil
	}
	file, diag := s.parseDoc(d)
	if !diag.Empty() || file == nil || file.Root == nil {
		return []foldingRange{}
	}
	idx := newLineIndex(d.text)
	var out []foldingRange
	var walk func(e *syntax.Element)
	walk = func(e *syntax.Element) {
		start := idx.position(int(e.Open)).Line
		end := idx.position(int(e.Close)).Line
		if end > start {
			out = append(out, foldingRange{StartLine: start, EndLine: end, Kind: "region"})
		}
		for _, kid := range e.Children() {
			walk(kid)
		}
		for _, m := range e.Members {
			if blk, ok := m.(*syntax.Block); ok {
				walkBlockFold(blk, idx, &out, walk)
			}
		}
	}
	walk(file.Root)
	return out
}

// walkBlockFold folds a block on its own and descends into its arms.
func walkBlockFold(blk *syntax.Block, idx lineIndex, out *[]foldingRange, walk func(*syntax.Element)) {
	start := idx.position(int(blk.At)).Line
	end := idx.position(int(blk.Close)).Line
	if end > start {
		*out = append(*out, foldingRange{StartLine: start, EndLine: end, Kind: "region"})
	}
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Element:
				walk(x)
			case *syntax.Block:
				walkBlockFold(x, idx, out, walk)
			}
		}
	}
}

// ---------------------------------------------------------------- definition

type location struct {
	URI   string `json:"uri"`
	Range rng    `json:"range"`
}

// declLocation maps a declaration's source position to the file that declares
// it. Store files are merged into the bundle, so their offsets belong to that
// file and a jump must leave the open document.
func (s *Server) declLocation(d *document, cur lineIndex, src string, at, n int) location {
	if s.localSource(d, src) {
		return location{URI: d.uri, Range: cur.at(at, at+n)}
	}
	root, _ := s.designRootFor(d)
	fsys, _ := s.designOverlay(d)
	body, err := fs.ReadFile(fsys, src)
	if err != nil {
		return location{URI: d.uri, Range: cur.at(at, at+n)}
	}
	return location{
		URI:   pathToURI(filepath.Join(root, filepath.FromSlash(src))),
		Range: newLineIndex(body).at(at, at+n),
	}
}

// typeLocation maps a declared type to the file that declares it.
func (s *Server) typeLocation(d *document, sh *syntax.DataShape, cur lineIndex) location {
	return s.declLocation(d, cur, sh.Src, int(sh.NameAt), len(sh.Name))
}

// definition jumps from an import path or alias to the fragment file.
func (s *Server) definition(raw json.RawMessage) any {
	d, pos, ok := s.atPos(raw)
	if !ok {
		return nil
	}
	file, diag := s.parseDoc(d)
	if !diag.Empty() || file == nil {
		return nil
	}
	idx := newLineIndex(d.text)
	off := idx.offset(pos)
	for _, imp := range file.Imports {
		// The alias names the element that instantiates the fragment.
		if off >= int(imp.AliasAt) && off <= int(imp.AliasAt)+len(imp.Alias) {
			if target, ok := s.resolveImport(d, imp.Path); ok {
				return []location{{URI: pathToURI(target)}}
			}
			return nil
		}
		// The path itself: find the quoted token that follows `import`.
		if start, end, ok := importPathRange(d.text, int(imp.At)); ok && off >= start && off <= end {
			if target, ok := s.resolveImport(d, imp.Path); ok {
				return []location{{URI: pathToURI(target)}}
			}
			return nil
		}
	}
	// A name written inside a setup block is Go: a setup function call, a
	// bridge field or a selector into one.
	if st, ok := setupAt(file, off); ok {
		if src, at, n, ok := setupDefinitionAt(file, st, off); ok {
			return []location{s.declLocation(d, idx, src, at, n)}
		}
	}
	// A declared type's name jumps to the `type` that declares it.
	if t := typeRefAt(file, off, func(src string) bool { return s.localSource(d, src) }); t != nil {
		if sh := file.Shape(t.Name); sh != nil {
			return []location{s.typeLocation(d, sh, idx)}
		}
	}
	// A bare setup value or function used as a value jumps to its declaration.
	// A loop variable shadows a setup name, so it wins when it is in scope.
	if id := identAt(file, off); id != nil {
		if at, ok := loopVarDeclAt(file, off, id.Val); ok {
			return []location{{URI: d.uri, Range: idx.at(at, at+len(id.Val))}}
		}
	}
	// A setup name jumps to its declaration: a call, a bare value, or a
	// `setup.` call, in the block that owns the element.
	if sn, ok := setupNameAt(file, off); ok {
		return []location{{URI: d.uri, Range: idx.at(sn.decl, sn.decl+len(sn.name))}}
	}
	// A state read has no declaration to jump to; its base is the element.
	if r := refAt(file, off); r != nil {
		if _, seg, ok := stateRefAt(r, off); ok && seg >= len(r.Path) {
			return nil
		}
	}
	// A reference jumps to the declaration each of its parts names: the
	// bridge or props block, its variable or prop, and a shape field.
	if r := refAt(file, off); r != nil {
		seg := refSegment(r, off)
		// A parent chain jumps to the element it names: the base goes to its
		// id, a step to the ancestor, and the property to the line that wrote
		// it on that ancestor.
		if hasParentStep(r) && (r.ID == "parent" || seg > 0) {
			target, ok := parentTarget(file, r, off)
			if !ok {
				return nil
			}
			at, n := int(target.NameAt), len(target.Name)
			if prop, isProp := parentProperty(r, off); isProp {
				if p := propertyOf(target, prop); p != nil {
					at, n = int(p.NameAt), len(p.Name)
				}
			}
			return []location{{URI: d.uri, Range: idx.at(at, at+n)}}
		}
		switch r.ID {
		case "store":
			st := file.Store(r.Prop)
			switch {
			case seg == 0:
				if int(file.StoreAt)+len("store") <= len(d.text) &&
					string(d.text[file.StoreAt:file.StoreAt+syntax.Pos(len("store"))]) == "store" {
					return []location{{URI: d.uri, Range: idx.at(int(file.StoreAt), int(file.StoreAt)+len("store"))}}
				}
			case seg == 1:
				if st != nil {
					return []location{s.declLocation(d, idx, st.Src, int(st.NameAt), len(st.Name))}
				}
			default:
				if st == nil || len(r.Path) == 0 {
					return nil
				}
				field := st.Field(r.Path[0])
				if field == nil {
					return nil
				}
				if seg == 2 {
					return []location{s.declLocation(d, idx, st.Src, int(field.NameAt), len(field.Name))}
				}
				if next, src := typeFieldAt(file, &field.Type, r.Path[1:], seg-3); next != nil {
					return []location{s.declLocation(d, idx, src, int(next.NameAt), len(next.Name))}
				}
			}
		case "props":
			switch {
			case seg == 0:
				at := int(file.PropsAt)
				if at+len("props") <= len(d.text) && string(d.text[at:at+len("props")]) == "props" {
					return []location{{URI: d.uri, Range: idx.at(at, at+len("props"))}}
				}
			case seg == 1:
				if pr := file.Prop(r.Prop); pr != nil {
					return []location{{URI: d.uri, Range: idx.at(int(pr.NameAt), int(pr.NameAt)+len(pr.Name))}}
				}
			default:
				if pr := file.Prop(r.Prop); pr != nil {
					if field, src := typeFieldAt(file, &pr.Type, r.Path, seg-2); field != nil {
						return []location{s.declLocation(d, idx, src, int(field.NameAt), len(field.Name))}
					}
				}
			}
		default:
			// A loop variable names the binding in its for, and its fields
			// name the declared shape of the element the loop walks.
			if sh := loopShapeAt(file, d.text, off, r.ID); sh != nil {
				switch seg {
				case 0:
					if at, ok := loopVarDeclAt(file, off, r.ID); ok {
						return []location{{URI: d.uri, Range: idx.at(at, at+len(r.ID))}}
					}
				case 1:
					if field := fieldInShape(sh, r.Prop); field != nil {
						return []location{s.declLocation(d, idx, sh.Src, int(field.NameAt), len(field.Name))}
					}
				default:
					if field := fieldInShape(sh, r.Prop); field != nil {
						if next, src := typeFieldAt(file, &field.Type, r.Path, seg-2); next != nil {
							return []location{s.declLocation(d, idx, src, int(next.NameAt), len(next.Name))}
						}
					}
				}
			}
		}
		// A reference namespace jumps to the element that declares the id.
		if seg == 0 && off < int(r.At)+len(r.ID) {
			for _, id := range fileIDElements(file) {
				if id.name == r.ID {
					return []location{{URI: d.uri, Range: idx.at(id.at, id.at+len(id.name))}}
				}
			}
		}
	}
	// A call site jumps to the fragment it instantiates.
	if _, _, el := elementNameAt(file, off); el != nil {
		for _, imp := range file.Imports {
			if imp.Alias == el.Name {
				if target, ok := s.resolveImport(d, imp.Path); ok {
					return []location{{URI: pathToURI(target)}}
				}
				return nil
			}
		}
	}
	return nil
}

// importPathRange returns the offsets of the quoted path after an `import`
// keyword at kw.
func importPathRange(src []byte, kw int) (start, end int, ok bool) {
	i := kw
	for i < len(src) && src[i] != '"' {
		if src[i] == '\n' {
			return 0, 0, false
		}
		i++
	}
	if i >= len(src) {
		return 0, 0, false
	}
	start = i
	for i++; i < len(src); i++ {
		if src[i] == '"' {
			return start, i + 1, true
		}
	}
	return 0, 0, false
}
