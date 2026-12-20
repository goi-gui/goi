package lsp

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"strings"

	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// setupDefinitionAt resolves an identifier inside a setup block. The block's
// body is Go, so this parses it and maps the file offset back to the Go token.
func setupDefinitionAt(file *syntax.File, st syntax.Setup, off int) (string, int, int, bool) {
	const prefix = "package setup\n"
	codeOff := off - int(st.Body)
	if codeOff < 0 || codeOff > len(st.Code) {
		return "", 0, 0, false
	}
	fset := token.NewFileSet()
	// Object resolution is what links a local name to the `:=`, parameter or
	// declaration that introduced it inside the setup body.
	pf, err := parser.ParseFile(fset, "_.go", prefix+st.Code, 0)
	if err != nil {
		return "", 0, 0, false
	}
	var ident *ast.Ident
	ast.Inspect(pf, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		start := fset.Position(id.Pos()).Offset - len(prefix)
		end := fset.Position(id.End()).Offset - len(prefix)
		if codeOff >= start && codeOff <= end {
			ident = id
		}
		return true
	})
	if ident == nil {
		return "", 0, 0, false
	}
	var sel *ast.SelectorExpr
	ast.Inspect(pf, func(n ast.Node) bool {
		if x, ok := n.(*ast.SelectorExpr); ok && x.Sel == ident {
			sel = x
		}
		return true
	})
	if sel != nil {
		if base, parts, ok := selectorPath(sel.X); ok && base == "store" {
			// selectorPath returns everything before the selected member; the
			// member the cursor is on is this selector's Sel.
			parts = append(parts, sel.Sel.Name)
			st := file.Store(parts[0])
			if st == nil {
				return "", 0, 0, false
			}
			if len(parts) == 1 {
				return st.Src, int(st.NameAt), len(st.Name), true
			}
			f := st.Field(parts[1])
			if f == nil {
				return "", 0, 0, false
			}
			if len(parts) == 2 {
				return st.Src, int(f.NameAt), len(f.Name), true
			}
			next, src := typeFieldAt(file, &f.Type, parts[2:], len(parts)-3)
			if next == nil {
				return "", 0, 0, false
			}
			return src, int(next.NameAt), len(next.Name), true
		}
	}
	// A local variable, parameter or type declared in the body resolves to the
	// identifier that introduced it.
	if ident.Obj != nil && ident.Obj.Pos().IsValid() {
		at := fset.Position(ident.Obj.Pos()).Offset - len(prefix)
		if at >= 0 && at <= len(st.Code) {
			return st.Src, int(st.Body) + at, len(ident.Name), true
		}
	}
	if at, ok := setupDeclAt(file, ident.Name); ok {
		return st.Src, at, len(ident.Name), true
	}
	return "", 0, 0, false
}

// selectorPath splits `store.Auth.selectedDevice.CPUUsage` into its base and the
// selected field names after it.
func selectorPath(e ast.Expr) (base string, parts []string, ok bool) {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name, nil, true
	case *ast.SelectorExpr:
		b, p, ok := selectorPath(x.X)
		if !ok {
			return "", nil, false
		}
		return b, append(p, x.Sel.Name), true
	}
	return "", nil, false
}

// typeFieldAt walks the fields a reference names after its first one and
// returns the field the index-th path segment names, with the source file of
// the shape that declares it.
func typeFieldAt(file *syntax.File, t *syntax.Type, path []string, want int) (*syntax.DataField, string) {
	for i := 0; i < len(path) && i <= want; i++ {
		sh := shapeOfType(file, t)
		if sh == nil {
			return nil, ""
		}
		var field *syntax.DataField
		for j := range sh.Fields {
			if fieldMatchesName(sh.Fields[j].Name, path[i]) {
				field = &sh.Fields[j]
				break
			}
		}
		if field == nil {
			return nil, ""
		}
		if i == want {
			return field, sh.Src
		}
		t = &field.Type
	}
	return nil, ""
}

// fieldInShape finds a declared field by name, ignoring the first letter's case.
func fieldInShape(sh *syntax.DataShape, name string) *syntax.DataField {
	if sh == nil {
		return nil
	}
	for i := range sh.Fields {
		if fieldMatchesName(sh.Fields[i].Name, name) {
			return &sh.Fields[i]
		}
	}
	return nil
}

// loopVarDeclAt returns the position of the loop binding named name in the for
// block that contains off.
func loopVarDeclAt(file *syntax.File, off int, name string) (int, bool) {
	if file == nil || file.Root == nil {
		return 0, false
	}
	var at int
	found := false
	var walk func(*syntax.Block)
	walk = func(blk *syntax.Block) {
		if found || off <= int(blk.At) || off > int(blk.Close) {
			return
		}
		if blk.Kind == syntax.BlockFor {
			if blk.LoopVal() == name {
				at, found = int(blk.ValAt), true
				return
			}
			if blk.LoopKey() == name {
				at, found = int(blk.KeyAt), true
				return
			}
		}
		for _, br := range blk.Branches {
			for _, m := range br.Members {
				switch x := m.(type) {
				case *syntax.Block:
					walk(x)
				case *syntax.Element:
					walkElementsIn(x, walk)
				}
			}
		}
	}
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if blk, ok := m.(*syntax.Block); ok {
				walk(blk)
			}
		}
	})
	return at, found
}

// setupDeclAt returns the file offset of a setup declaration's name: a
// function, variable, constant or type the setup blocks declare.
func setupDeclAt(file *syntax.File, name string) (int, bool) {
	for _, st := range file.Setups {
		if at, ok := setupDeclIn(st, name); ok {
			return at, true
		}
	}
	return 0, false
}

// setupDeclIn returns the file offset of name in one setup body, when the body
// declares it at the top level.
func setupDeclIn(st syntax.Setup, name string) (int, bool) {
	const prefix = "package setup\n"
	// Blank the imports first, so a setup block that imports a package still
	// parses at its original offsets.
	body, _ := gosetup.PrepareImports(st.Code)
	fset := token.NewFileSet()
	pf, err := parser.ParseFile(fset, "_.go", prefix+body, parser.SkipObjectResolution)
	if err != nil {
		return 0, false
	}
	var at token.Pos
	for _, d := range pf.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == name {
				at = d.Name.Pos()
			}
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.ValueSpec:
					for _, id := range sp.Names {
						if id.Name == name {
							at = id.Pos()
						}
					}
				case *ast.TypeSpec:
					if sp.Name.Name == name {
						at = sp.Name.Pos()
					}
				}
			}
		}
	}
	if !at.IsValid() {
		return 0, false
	}
	off := fset.Position(at).Offset - len(prefix)
	if off < 0 || off > len(st.Code) {
		return 0, false
	}
	return int(st.Body) + off, true
}

// setupDeclInScope finds a declaration only in the setup block the element at
// scope belongs to, so two fragments with the same setup name never mix.
func setupDeclInScope(file *syntax.File, name, scope string) (int, bool) {
	for _, st := range file.Setups {
		if st.Src != scope {
			continue
		}
		if at, ok := setupDeclIn(st, name); ok {
			return at, true
		}
	}
	return 0, false
}

// setupName is the setup declaration a design name or a setup-body Go name
// refers to. start and end are the occurrence under the cursor, decl the name
// in the declaration.
type setupName struct {
	name       string
	scope      string
	decl       int
	start, end int
}

// setupNameAt resolves the setup declaration under off, from a design value (a
// bare name, a call or a `setup.` call) or from a name inside a setup body.
func setupNameAt(file *syntax.File, off int) (setupName, bool) {
	if st, ok := setupAt(file, off); ok {
		fset, pf, ok := parseSetup(st)
		if !ok {
			return setupName{}, false
		}
		const prefixLen = len("package setup\n")
		var id *ast.Ident
		ast.Inspect(pf, func(n ast.Node) bool {
			x, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			start := int(st.Body) + fset.Position(x.Pos()).Offset - prefixLen
			if off >= start && off <= start+len(x.Name) {
				id = x
			}
			return true
		})
		if id == nil || id.Obj == nil {
			return setupName{}, false
		}
		decl := int(st.Body) + fset.Position(id.Obj.Pos()).Offset - prefixLen
		// A local that shadows a setup name belongs to Go, not the design.
		if top, ok := setupDeclIn(st, id.Name); !ok || top != decl {
			return setupName{}, false
		}
		start := int(st.Body) + fset.Position(id.Pos()).Offset - prefixLen
		return setupName{name: id.Name, scope: st.Src, decl: decl, start: start, end: start + len(id.Name)}, true
	}

	scope := ""
	if el := elementAt(file, off); el != nil {
		scope = el.Src
	}
	if call := setupCallAt(file, off); call != nil {
		if at, ok := setupDeclInScope(file, call.Name, scope); ok {
			return setupName{name: call.Name, scope: scope, decl: at,
				start: int(call.At), end: int(call.At) + len(call.Name)}, true
		}
		return setupName{}, false
	}
	if r := refAt(file, off); r != nil && r.ID == "setup" {
		start := int(r.At) + len("setup.")
		if off < start || off > start+len(r.Prop) {
			return setupName{}, false
		}
		if at, ok := setupDeclInScope(file, r.Prop, scope); ok {
			return setupName{name: r.Prop, scope: scope, decl: at, start: start, end: start + len(r.Prop)}, true
		}
		return setupName{}, false
	}
	if id := identAt(file, off); id != nil {
		if _, shadowed := loopVarDeclAt(file, off, id.Val); shadowed {
			return setupName{}, false
		}
		if at, ok := setupDeclInScope(file, id.Val, scope); ok {
			return setupName{name: id.Val, scope: scope, decl: at,
				start: int(id.At), end: int(id.At) + len(id.Val)}, true
		}
	}
	return setupName{}, false
}

// parseSetup parses one setup body with Go's object resolution, so an
// identifier's Obj links it to the declaration that introduced it.
func parseSetup(st syntax.Setup) (*token.FileSet, *ast.File, bool) {
	const prefix = "package setup\n"
	body, _ := gosetup.PrepareImports(st.Code)
	fset := token.NewFileSet()
	pf, err := parser.ParseFile(fset, "_.go", prefix+body, 0)
	if err != nil || pf == nil {
		return nil, nil, false
	}
	return fset, pf, true
}

// setupOccurrences lists every place the setup name appears: the design's bare
// values and calls, and the Go identifiers that resolve to the declaration.
func setupOccurrences(file *syntax.File, name, scope string) [][2]int {
	var out [][2]int
	walkFileValues(file, func(v syntax.Value) {
		pos := -1
		switch x := v.(type) {
		case *syntax.Ident:
			if x.Val == name {
				pos = int(x.At)
			}
		case *syntax.Call:
			switch {
			case x.Name == name:
				pos = int(x.At)
			case x.Callee != nil && x.Callee.ID == "setup" && x.Callee.Prop == name:
				pos = int(x.Callee.At) + len("setup.")
			}
		}
		if pos < 0 {
			return
		}
		if el := elementAt(file, pos); el == nil || el.Src != scope {
			return
		}
		if _, shadowed := loopVarDeclAt(file, pos, name); shadowed {
			return
		}
		out = append(out, [2]int{pos, pos + len(name)})
	})
	const prefixLen = len("package setup\n")
	for _, st := range file.Setups {
		if st.Src != scope {
			continue
		}
		decl, ok := setupDeclIn(st, name)
		if !ok {
			continue
		}
		fset, pf, ok := parseSetup(st)
		if !ok {
			continue
		}
		var declIdent *ast.Ident
		ast.Inspect(pf, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || id.Obj == nil {
				return true
			}
			if int(st.Body)+fset.Position(id.Pos()).Offset-prefixLen == decl {
				declIdent = id
			}
			return true
		})
		if declIdent == nil || declIdent.Obj == nil {
			continue
		}
		ast.Inspect(pf, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || id.Obj != declIdent.Obj {
				return true
			}
			start := int(st.Body) + fset.Position(id.Pos()).Offset - prefixLen
			out = append(out, [2]int{start, start + len(id.Name)})
			return true
		})
	}
	return out
}

// setupDoc explains a setup declaration: what it is and the Go type the
// interpreter gives it.
func setupDoc(file *syntax.File, name, scope string) string {
	kind, detail := "variable", ""
	for _, st := range file.Setups {
		if st.Src != scope {
			continue
		}
		a := gosetup.AnalyzeWithStores(st.Code, visibleStoresFor(file, st.Src), file.Shapes, st.Props)
		for _, sym := range a.Symbols() {
			if sym.Name == name {
				kind, detail = sym.Kind, sym.Detail
			}
		}
	}
	body := "**" + name + "**\n\nA setup " + setupKindName(kind)
	if detail != "" {
		body += ": `" + detail + "`"
	}
	return body + "\n\nDeclared in this file's `setup` block."
}

// loopRefDoc explains `row` or `row.title` when row is a loop variable.
func loopRefDoc(file *syntax.File, src []byte, off int, r *syntax.Ref) (doc, bool) {
	sh := loopShapeAt(file, src, off, r.ID)
	if sh == nil {
		return doc{}, false
	}
	for _, f := range sh.Fields {
		if fieldMatchesName(f.Name, r.Prop) {
			return doc{Kind: "markdown", Value: "**" + r.ID + "." + r.Prop + "**\n\n" + declDoc(f, "row")}, true
		}
	}
	return doc{Kind: "markdown", Value: "**" + r.ID + "** — loop variable\n\nHolds one `" + sh.Name + "`: " + fieldList(sh)}, true
}

// fieldMatchesName compares a declared field name with the one a reference
// reads, ignoring the first letter's case.
func fieldMatchesName(got, want string) bool {
	return got != "" && strings.EqualFold(got, want)
}

// loopVarAt returns the bare loop variable under off, if there is one.
func loopVarAt(file *syntax.File, off int) (int, int, string) {
	var out struct {
		start, end int
		name       string
	}
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			blk, ok := m.(*syntax.Block)
			if !ok {
				continue
			}
			walkBlocks(blk, func(b *syntax.Block) {
				if b.Kind != syntax.BlockFor {
					return
				}
				for _, v := range []struct {
					name string
					at   syntax.Pos
				}{{b.LoopKey(), b.KeyAt}, {b.LoopVal(), b.ValAt}} {
					if v.name == "" {
						continue
					}
					start, end := int(v.at), int(v.at)+len(v.name)
					if off >= start && off <= end {
						out.start, out.end, out.name = start, end, v.name
					}
				}
			})
		}
	})
	return out.start, out.end, out.name
}

// walkBlocks visits a block and every block nested in its arms.
func walkBlocks(blk *syntax.Block, fn func(*syntax.Block)) {
	fn(blk)
	for _, br := range blk.Branches {
		for _, m := range br.Members {
			switch x := m.(type) {
			case *syntax.Block:
				walkBlocks(x, fn)
			case *syntax.Element:
				for _, sm := range x.Members {
					if nested, ok := sm.(*syntax.Block); ok {
						walkBlocks(nested, fn)
					}
				}
			}
		}
	}
}

// loopVarDoc explains a loop variable, and the shape it holds when the loop
// walks a list of a declared type.
func loopVarDoc(file *syntax.File, src []byte, off int, name string) string {
	var blk *syntax.Block
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if b, ok := m.(*syntax.Block); ok {
				walkBlocks(b, func(x *syntax.Block) {
					if x.Kind == syntax.BlockFor && off > int(x.At) && off <= int(x.Close) &&
						(x.LoopKey() == name || x.LoopVal() == name) {
						blk = x
					}
				})
			}
		}
	})
	if blk == nil {
		return "**" + name + "**"
	}
	value := "**" + name + "** — loop variable\n\nFrom `for … := range " + sourceSpan(src, int(blk.RangeAt)) + "`."
	if sh := rangeElemShape(file, blk); sh != nil {
		value += "\n\nEach iteration holds one `" + sh.Name + "`: " + fieldList(sh)
	} else if blk.LoopKey() == name && blk.LoopVal() == "" {
		value += "\n\nThe index, or the key of a map."
	}
	return value
}

// fieldList writes a shape's fields as `Name type, …` for a hover line.
func fieldList(sh *syntax.DataShape) string {
	parts := make([]string, len(sh.Fields))
	for i, f := range sh.Fields {
		parts[i] = f.Name + " " + f.Type.String()
	}
	return strings.Join(parts, ", ")
}

// declaredPropDoc explains one `props` declaration.
func declaredPropDoc(f syntax.Field) string {
	return "**props." + f.Name + "**\n\n" + declDoc(f, "props")
}

func elementDoc(el *schema.Element) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s**", el.Name)
	if el.Children {
		b.WriteString(" — container")
	} else {
		b.WriteString(" — leaf")
	}
	if len(el.Attrs) > 0 {
		names := make([]string, 0, len(el.Attrs))
		for _, p := range el.Attrs {
			names = append(names, p.Name)
		}
		fmt.Fprintf(&b, "\n\nProperties: %s", strings.Join(names, ", "))
	}
	return b.String()
}

func propDetail(el string, p schema.Prop) string {
	s := fmt.Sprintf("%s · %s", el, p.Type)
	if len(p.Enum) > 0 {
		s += " (" + strings.Join(p.Enum, " | ") + ")"
	}
	if p.Default != nil {
		s += fmt.Sprintf(" · default %v", p.Default)
	}
	return s
}

// isNaN reports the unset value of a numeric property such as Slider.center,
// which would otherwise print as a bare NaN default.
func isNaN(v any) bool {
	f, ok := v.(float64)
	return ok && math.IsNaN(f)
}

func propDoc(el string, p schema.Prop) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** on `%s`\n\nType: `%s`", p.Name, el, p.Type)
	if len(p.Enum) > 0 {
		fmt.Fprintf(&b, "\n\nValues: %s", codeList(p.Enum))
	}
	if p.Default != nil && !isNaN(p.Default) {
		fmt.Fprintf(&b, "\n\nDefault: `%v`", p.Default)
	}
	if p.Common {
		b.WriteString("\n\nAccepted by every element.")
	}
	if p.Type == schema.TypeColor {
		b.WriteString("\n\nA theme role (`theme.primary`, `theme.onSurface`), an app colour " +
			"(`customColor.brand`, defined with `ui.SetCustomColor`), or CSS colour syntax: " +
			"`#rrggbb`, any of the 148 CSS names (`white`, `rebeccapurple`), " +
			"`rgb()`/`rgba()` and `hsl()`/`hsla()`. " +
			"Quote a function or a gradient: `background: \"linear-gradient(90deg, red, blue)\")`. " +
			"Any form takes `/ 0-100` for opacity: `theme.primary / 50`.")
	}
	if p.Name == "src" {
		b.WriteString("\n\n`goi://path` reads the design's asset container, `./path` or an absolute " +
			"path reads this machine, and `http(s)://` is fetched in the background.")
		switch el {
		case "Image":
			b.WriteString(" `SetImage` from Go skips the file entirely. An animated GIF or " +
				"APNG plays on its own; `paused` stops it.")
		case "SVG":
			b.WriteString(" `currentColor` in the file takes the element's `color`, so one icon " +
				"follows the theme; `SetDataString`/`SetDataBytes` supply the document from Go. " +
				"A SMIL `<animate>` or `<animateTransform>` plays on its own; `paused` stops it.")
		}
	}
	switch p.Name {
	case "size":
		b.WriteString("\n\nSets width and height together: `size: 32` is a 32 by 32 box. " +
			"A later `width` or `height` moves only the axis it names.")
	case "opacity":
		b.WriteString("\n\n0 to 1, or a percentage such as `50%`. Fades the element and " +
			"everything under it. From Go: `node.SetOpacity(0.5)`, which a `Tween` can drive.")
	case "hideScrollbar":
		b.WriteString("\n\nRemoves the scrollbar of a scrolling element. The gesture still scrolls.")
	case "autoHideScrollbar":
		b.WriteString("\n\n`true` (default) shows the bar only while the pointer is over the " +
			"area or it scrolled in the last two seconds. `false` keeps it up.")
	case "scrollbarWidth":
		b.WriteString("\n\nThickness of the scrollbar in dp, 4 by default. The thumb keeps its " +
			"rounded pill shape at any width.")
	case "sortable":
		b.WriteString("\n\n`true` makes a table header clickable: it gets a pointer cursor and an " +
			"arrow that follows the direction.")
	case "sortColumn":
		b.WriteString("\n\nThe sorted column index, `-1` (default) for declaration order. A " +
			"header click sets it; `Table.Sort` and `SortBy` set it from Go.")
	case "sortAscending":
		b.WriteString("\n\nSort direction, `true` by default. Reversing the same header flips it.")
	case "selectable":
		b.WriteString("\n\nHow rows are selected: `none` (default) makes cells inert, " +
			"`single` holds one row, `multiple` adds or removes a row per click. " +
			"Clicking a selected row deselects it.")
	case "selectedRow":
		b.WriteString("\n\nThe selected row index, `-1` by default. It counts rows as they are " +
			"shown, so it stays meaningful after sorting. In `multiple` mode use " +
			"`Table.SelectedRows` and the rows' own `selected` flags.")
	case "striped":
		b.WriteString("\n\nTints every second row; off by default.")
	case "showHeader":
		b.WriteString("\n\n`true` by default. `false` hides the header band and starts the rows " +
			"at the table's top edge.")
	case "rowHeight":
		b.WriteString("\n\nRow height in dp; 48 by default. A row's own `height` wins.")
	case "headerHeight":
		b.WriteString("\n\nHeader height in dp; 40 by default.")
	case "theme":
		b.WriteString("\n\n`light` and `dark` are built in, and `app.systemMode` follows the " +
			"desktop. A scheme the app defines with `Window.DefineTheme` is selected by its " +
			"`Theme.Name`; `ui.NewThemeFromSeed(color, dark)` names its result " +
			"`lightFromSeed` or `darkFromSeed`. A name defined after `LoadWindow` still " +
			"applies on the next frame.")
	case "rotate":
		b.WriteString("\n\nCSS `rotate`: `none`, an angle (`90deg`, `0.25turn`, `1.57rad`), " +
			"an axis plus angle (`x 90deg`, `y 0.25turn`, `z 1.57rad`) or a vector plus " +
			"angle (`1 1 1 90deg`). It turns the element and its subtree about its own " +
			"centre; layout ignores it. The renderer is two-dimensional, so only a z-axis " +
			"turn shows.")
	case "data":
		if el == "Mermaid" {
			b.WriteString("\n\nThe Mermaid source. A block string (`!\"…\"!`) keeps line breaks and " +
				"strips the common indentation. The diagram is rendered when its box is on screen, " +
				"off the UI goroutine, and the bitmap is cached by source and scheme.")
		}
	case "lazy":
		b.WriteString("\n\nDefers reading, fetching or probing the source until the element's " +
			"box is on screen. The box itself is laid out at once, so declare a `width` and " +
			"`height`; an image or SVG with no size loads immediately because its content is " +
			"what gives it one. A player that has loaded stays loaded after it scrolls away.")
	case "paused":
		b.WriteString("\n\nHolds an animation where it is: a GIF or APNG frame, or an SVG's " +
			"SMIL clock. A design can start it paused with `paused: true`; from Go, " +
			"`Paused.Set(false)` resumes it, and the node's `play()`, `pause()` and " +
			"`stop()` do the same from an event: `onClick: spin.pause`.")
	case "loop":
		b.WriteString("\n\n`true` (default) loops an animation forever. `false` plays one pass " +
			"and holds the last frame, whatever loop count the file declares.")
	case "center":
		b.WriteString("\n\nThe value a `centered` slider fills from. Left out, it is the " +
			"midpoint of `min` and `max`, so the fill marks above or below the middle.")
	case "end":
		b.WriteString("\n\nThe high value of a `range` slider; `value` is the low one. " +
			"From Go: `SetRange(lo, hi)` and `OnRange`.")
	case "text":
		if el == "Text" {
			b.WriteString("\n\nEmoji draw in colour from the embedded Noto Color Emoji font, " +
				"at the size of the run, so a line can mix text and emoji.")
		}
		if el == "ColorPicker" {
			b.WriteString("\n\nThe value as `#rrggbb`, or `#rrggbbaa` when translucent. Any CSS " +
				"colour is read, and picking, typing in the hex field or moving the alpha " +
				"bar rewrites it; `onEdit` fires on every change, `onSubmit` on release and " +
				"`onOK`/`onCancel` on the actions.")
		}
	case "type":
		b.WriteString("\n\nFilters what reaches the value: `text` (default), `numeric`, " +
			"`alpha`, `alphanumeric`, or the characters themselves " +
			"(`type: \"0123456789.\"`). Typed, pasted and IME text all take the same path.")
	case "mask":
		b.WriteString("\n\nFormats typed text: `#` is a digit, `@` a letter, `*` either, " +
			"and every other character is a literal the field inserts itself. " +
			"`mask: \"(###) ###-####\"` turns `5551234567` into `(555) 123-4567`; " +
			"the value keeps the literals. A backslash makes the next character " +
			"literal, so `\\#` is a hash to show; a `.goi` string spells it `\"\\\\#\"`.")
	case "keyboardType":
		b.WriteString("\n\nThe on-screen keyboard the field asks for: `text` (the default), " +
			"`multiline`, `number`, `phone`, `datetime`, `emailAddress`, `url`, " +
			"`visiblePassword`, `name` or `streetAddress`. `emailAddress` puts @ and " +
			".com on a phone's keyboard, `number` a keypad, `phone` the dial pad. It " +
			"shapes the keyboard only; `type` filters what the field accepts. A hidden " +
			"value takes the password keyboard and a TextArea the multiline one unless " +
			"the design names another.")
	case "numeric":
		b.WriteString("\n\nRight-aligns the column by default and sorts by the number inside " +
			"each cell's `value`, so `1,200` orders as 1200.")
	case "value":
		if el == "TableCell" {
			b.WriteString("\n\nThe sort key for this cell, which may differ from what the cell " +
				"draws: `value: \"2026-11-08\"` with a `Text` showing \"8 Nov 2026\". " +
				"A string, number or bool all work, and two numbers compare as numbers.")
		}
	case "key":
		b.WriteString("\n\nNames a table column for Go: `table.SortBy(\"age\", false)` needs no " +
			"index.")
	case "cursor":
		b.WriteString("\n\nThe pointer shape over this element, named the way CSS names it: " +
			"`pointer`, `text`, `move`, `not-allowed`, `grab`, the resize arrows, " +
			"`wait`, `crosshair`, `none` and every other CSS cursor value. A child " +
			"inherits it; `cursor: auto` asks for the framework's own shape again. " +
			"From Go: `node.SetCursor(\"grab\")`.")
	case "zIndex":
		b.WriteString("\n\nPaint order among siblings, like CSS: a higher value paints later, " +
			"so it lands on top, and equal values keep document order. Layout ignores " +
			"it, so a design can restack without moving anything. Negative values go " +
			"below siblings with the default 0. From Go: `node.SetZIndex(2)`.")
	case "scrollbarColor":
		b.WriteString("\n\nColour of the bar; defaults to the scheme's onSurfaceVariant at " +
			"40%. A hex literal is used as written, alpha included.")
	case "scrollShadow":
		b.WriteString("\n\nDraws a gradient at each edge the content has scrolled away from, " +
			"so it marks hidden content the way CSS scroll shadows do. Tint it with " +
			"`scrollShadowColor`.")
	case "scrollShadowColor":
		b.WriteString("\n\nColour of the `scrollShadow` gradient; defaults to the scheme's " +
			"shadow colour.")
	case "disableResize":
		b.WriteString("\n\n`true` turns off the user's resize and the title bar's maximize button. " +
			"`resizable` is the same switch read the other way round. `fullscreen` is a " +
			"separate switch and still works. Reactive: a `Set` from Go reaches the " +
			"platform on the next frame.")
	case "resizable":
		b.WriteString("\n\n`false` turns off the user's resize and the title bar's maximize " +
			"button. `disableResize: true` is the older spelling of the same thing. " +
			"Reactive from Go with `SetResizable`.")
	case "minimizable":
		b.WriteString("\n\n`false` makes the framework refuse minimize requests, so a " +
			"custom title bar can hide its button. SDL has no flag for the platform's " +
			"own title bar button. Reactive from Go with `SetMinimizable`.")
	case "maximizable":
		b.WriteString("\n\n`false` makes the framework refuse maximize requests, and restores " +
			"a window that is already maximized. Reactive from Go with `SetMaximizable`.")
	case "minimized":
		b.WriteString("\n\na request: `true` asks the window to minimize and `false` to " +
			"restore. Read the live state as `window.minimized` or with `Window.Minimized`, " +
			"which follow the user's title bar and task bar actions too.")
	case "maximized":
		b.WriteString("\n\na request: `true` asks the window to maximize and `false` to " +
			"restore. Read the live state as `window.maximized` or with `Window.Maximized`, " +
			"which follow the user's title bar actions too.")
	case "fullscreen":
		b.WriteString("\n\n`true` fills the display. A request when written; read the live " +
			"state as `window.fullscreen` or with `Window.Fullscreen`. Reactive from Go, " +
			"with no reload.")
	case "barIcons":
		b.WriteString("\n\nThe system bar icons: `auto` (the default) reads what the design " +
			"draws behind each bar and picks light or dark icons to contrast with it, " +
			"following scrolls and picture changes. `light` forces light icons on a " +
			"dark backdrop and `dark` forces dark ones. Only a phone has system bars, " +
			"so a desktop window ignores it.")
	case "minWidth", "minHeight":
		b.WriteString("\n\nThe smallest the element may lay out, and on `Window` the smallest the user " +
			"may drag the native window.")
	case "maxWidth", "maxHeight":
		b.WriteString("\n\nThe largest the element may lay out, and on `Window` the largest the user " +
			"may drag the native window. `-1` means no limit.")
	case "shadow":
		where := "the element's box, like CSS `box-shadow`"
		if el == "Text" {
			where = "the glyphs, like CSS `text-shadow`"
		}
		b.WriteString("\n\nShadows " + where + ":\n\n" +
			"`x y [blur [spread]] [color] [inset]`, and several comma separated. " +
			"`x y` is the offset, `blur` softens the edge, `spread` grows the shape " +
			"(box only), and `inset` paints inside it. A colour is a `#rrggbb` " +
			"literal, a CSS name such as `red`, `theme.<role>` or " +
			"`customColor.<name>`, or left out for the scheme's shadow. " +
			"`shadow: none` removes it.")
	}
	return b.String()
}

func codeList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "`" + v + "`"
	}
	return strings.Join(quoted, ", ")
}
