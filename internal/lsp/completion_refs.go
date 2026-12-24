package lsp

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// routerMethod describes one Router action exposed through the window's router
// handle.
type routerMethod struct {
	sig string
	doc string
}

var routerMethodDocs = map[string]routerMethod{
	"push": {
		sig: "router.push(path string)",
		doc: "Records a new location and shows its Route with a transition. The current page stays on the stack; use router.replace for a one-way page such as login.",
	},
	"replace": {
		sig: "router.replace(path string)",
		doc: "Replaces the current stack entry with path. Going back skips the page that was replaced, so a signed-in Dashboard does not return to Login.",
	},
	"replaceAll": {
		sig: "router.replaceAll(path string)",
		doc: "Clears the whole navigation stack and starts it at path. Use it for sign-out or sign-in flows that must forget every previous page.",
	},
	"reset": {
		sig: "router.reset(path string)",
		doc: "Starts a fresh history at path, like replaceAll.",
	},
	"openURL": {
		sig: "router.openURL(raw string)",
		doc: "Routes an app link: an https URL contributes its path, and a custom scheme such as myapp://users/42 contributes its host and path. The result is pushed.",
	},
	"back": {
		sig: "router.back()",
		doc: "Steps to the previous history entry and keeps the page left behind for router.forward. Takes no arguments, so it can be passed directly as a handler: onClick: router.back.",
	},
	"forward": {
		sig: "router.forward()",
		doc: "Moves to the next history entry when one exists; a new router.push discards the forward entries. Takes no arguments and can be passed directly as a handler.",
	},
	"param": {
		sig: "router.param(name string) string",
		doc: "Returns the value captured for a :name segment of the active Route, or \"\" when there is none. For example router.param(\"id\") is \"42\" on /users/42.",
	},
	"query": {
		sig: "router.query(name string) string",
		doc: "Returns a query parameter of the current location, or \"\" when it is missing or empty. For example router.query(\"tab\") is \"posts\" on /users/42?tab=posts.",
	},
}

func routerNamespaceDoc() string {
	var b strings.Builder
	b.WriteString("**router**\n\nThe window's one Router handle. Actions:")
	for _, name := range schema.RouterMethods {
		if m, ok := routerMethodDocs[name]; ok {
			b.WriteString("\n\n- " + m.sig + " - " + m.doc)
		}
	}
	return b.String()
}

func routerMethodDoc(name string) (string, bool) {
	m, ok := routerMethodDocs[name]
	if !ok {
		return "", false
	}
	return "**" + m.sig + "**\n\n" + m.doc, true
}

// routerItems completes router. with the Router actions in schema order.
func routerItems() []completionResult {
	out := make([]completionResult, 0, len(schema.RouterMethods))
	for _, name := range schema.RouterMethods {
		m, ok := routerMethodDocs[name]
		if !ok {
			m = routerMethod{sig: "router." + name + "(…)"}
		}
		out = append(out, completionResult{
			Label: name, Kind: kindFunction,
			Detail:        m.sig + " · Router action",
			Documentation: &doc{Kind: "markdown", Value: "**" + m.sig + "**\n\n" + m.doc},
		})
	}
	return out
}

// routerGoMemberAt finds router or a router.method selector at off inside Go
// source. member is empty when the cursor is on the router identifier.
func routerGoMemberAt(src string, off int) (start, end int, member string, ok bool) {
	if off < 0 || off > len(src) {
		return 0, 0, "", false
	}
	start = off
	for start > 0 && isWordByte(src[start-1]) {
		start--
	}
	end = start
	for end < len(src) && isWordByte(src[end]) {
		end++
	}
	if end == start && off < len(src) && isWordByte(src[off]) {
		end = off + 1
		for end < len(src) && isWordByte(src[end]) {
			end++
		}
	}
	word := src[start:end]
	if word == "router" {
		return start, end, "", true
	}
	if word == "" {
		return 0, 0, "", false
	}
	j := start
	for j > 0 && (src[j-1] == ' ' || src[j-1] == '\t') {
		j--
	}
	if j == 0 || src[j-1] != '.' {
		return 0, 0, "", false
	}
	j--
	for j > 0 && (src[j-1] == ' ' || src[j-1] == '\t') {
		j--
	}
	e := j
	for j > 0 && isWordByte(src[j-1]) {
		j--
	}
	if src[j:e] != "router" {
		return 0, 0, "", false
	}
	return start, end, word, true
}

// routerQualifierAt reports whether the completion cursor follows router.
func routerQualifierAt(src string, off int) bool {
	if off < 0 || off > len(src) {
		return false
	}
	start := off
	for start > 0 && isWordByte(src[start-1]) {
		start--
	}
	if start == 0 || src[start-1] != '.' {
		return false
	}
	e := start - 1
	for e > 0 && isWordByte(src[e-1]) {
		e--
	}
	return src[e:start-1] == "router"
}

// routerFixItems gives the synthetic router members their human-readable
// signatures and documentation; go/types only knows them as struct fields.
func routerFixItems(items []completionResult, isRouter bool) {
	for i := range items {
		if isRouter {
			if m, ok := routerMethodDocs[items[i].Label]; ok {
				items[i].Kind = kindFunction
				items[i].Detail = m.sig + " · Router action"
				items[i].Documentation = &doc{Kind: "markdown", Value: "**" + m.sig + "**\n\n" + m.doc}
			}
			continue
		}
		if items[i].Label == "router" {
			items[i].Kind = kindClass
			items[i].Detail = "router · the window's navigation handle"
			items[i].Documentation = &doc{Kind: "markdown", Value: routerNamespaceDoc()}
		}
	}
}

// enclosingRefPath reports the dotted path the cursor is completing, given the
// text before the word being typed: `store.Auth.` yields ["store","Auth"].
// The second result is the last segment, which a one-dot reference uses as its
// namespace.
func enclosingRefPath(before []byte) ([]string, string) {
	// Only the current line counts: a dot on an earlier line belongs to
	// another value.
	if i := lastIndexByte(before, '\n'); i >= 0 {
		before = before[i+1:]
	}
	end := lastIndexByte(before, '.')
	if end < 0 {
		return nil, ""
	}
	var segs []string
	for {
		start := end
		for start > 0 && isWordByte(before[start-1]) {
			start--
		}
		if start == end {
			return nil, ""
		}
		segs = append(segs, string(before[start:end]))
		if start == 0 || before[start-1] != '.' {
			break
		}
		end = start - 1
	}
	for i, j := 0, len(segs)-1; i < j; i, j = i+1, j-1 {
		segs[i], segs[j] = segs[j], segs[i]
	}
	return segs, segs[len(segs)-1]
}

// nestedRefItems completes a field of a shape value: `store.Auth.device.` offers the
// fields Device declares, and a second dot walks one field further.
func nestedRefItems(file *syntax.File, src []byte, off int, path []string) []completionResult {
	// `parent.state.` or `card.state.` lists the state keys a value can read.
	if len(path) >= 2 && path[len(path)-1] == "state" &&
		path[0] != "store" && path[0] != "props" {
		for _, step := range path[1 : len(path)-1] {
			if step != "parent" {
				return nil
			}
		}
		return stateValueItems()
	}
	if path[0] == "store" {
		if len(path) < 2 {
			return nil
		}
		st := file.Store(path[1])
		if st == nil || (!st.Global && st.Src != file.Src) {
			return nil
		}
		if len(path) == 2 {
			return storeFieldItems(st)
		}
		field := st.Field(path[2])
		if field == nil {
			return nil
		}
		sh := shapeInPath(file, shapeOfType(file, &field.Type), path[3:])
		if sh == nil {
			return nil
		}
		return fieldItems(sh.Fields, strings.Join(path, "."), "Field of `"+sh.Name+"`.")
	}
	if path[0] == "parent" {
		// `parent.parent.` walks that many elements up from the one at the
		// cursor; only a parent step can stand before the property.
		for _, step := range path[1:] {
			if step != "parent" {
				return nil
			}
		}
		return parentItems(file, off, len(path))
	}
	sh := shapeAtPath(file, src, off, path)
	if sh == nil {
		return nil
	}
	return fieldItems(sh.Fields, strings.Join(path, "."), "Field of `"+sh.Name+"`.")
}

// shapeAtPath resolves the shape a dotted path holds, so completion can list its
// fields. A store field or a prop names a declared type, a loop variable holds a
// row, and every later segment is a shape field.
func shapeAtPath(file *syntax.File, src []byte, off int, path []string) *syntax.DataShape {
	if file == nil || len(path) == 0 {
		return nil
	}
	switch path[0] {
	case "props":
		if len(path) < 2 {
			return nil
		}
		pr := file.Prop(path[1])
		if pr == nil {
			return nil
		}
		return shapeInPath(file, shapeOfType(file, &pr.Type), path[2:])
	case "store":
		if len(path) < 3 {
			return nil
		}
		st := file.Store(path[1])
		if st == nil || (!st.Global && st.Src != file.Src) {
			return nil
		}
		field := st.Field(path[2])
		if field == nil {
			return nil
		}
		return shapeInPath(file, shapeOfType(file, &field.Type), path[3:])
	}
	return shapeInPath(file, loopShapeAt(file, src, off, path[0]), path[1:])
}

// shapeOfType resolves a field type to the shape it names, if any.
func shapeOfType(file *syntax.File, t *syntax.Type) *syntax.DataShape {
	if t == nil || t.Kind != syntax.TypeScalar {
		return nil
	}
	return file.Shape(t.Name)
}

// shapeInPath walks shape fields, returning the shape the last name holds.
func shapeInPath(file *syntax.File, sh *syntax.DataShape, path []string) *syntax.DataShape {
	for _, name := range path {
		if sh == nil {
			return nil
		}
		var next *syntax.Type
		for i := range sh.Fields {
			if sh.Fields[i].Name == name {
				next = &sh.Fields[i].Type
				break
			}
		}
		sh = shapeOfType(file, next)
	}
	return sh
}

// refItems completes the member of a dotted reference: a reserved namespace
// (`app.`, `window.`), the `props` block, the `store` namespace, a loop variable
// or an element id.
func refItems(file *syntax.File, src []byte, off int, ref string) []completionResult {
	if file == nil {
		return nil
	}
	switch ref {
	case "theme":
		// The scheme's colour roles, which is the whole list a colour position
		// accepts after `theme.`.
		return colourRoleItems("theme.")
	case "customColor":
		return []completionResult{{
			Label:  "myColor",
			Kind:   kindColor,
			Detail: "customColor.name · the app defines it",
			Documentation: &doc{Kind: "markdown", Value: "**customColor.name**\n\n" +
				"A colour the app defined with `ui.SetCustomColor(\"name\", …)`. " +
				"The design cannot list these, because they are declared in Go."},
		}}
	case "app", "window":
		return globalItems(ref)
	case "router":
		return routerItems()
	case "parent":
		return parentItems(file, off, 1)
	case "props":
		return fieldItems(file.Props, "props", "An instance sets it as a property on the call.")
	case "store":
		return storeNameItems(file)
	}
	sh := loopShapeAt(file, src, off, ref)
	if sh == nil {
		return idMemberItems(file, ref)
	}
	return fieldItems(sh.Fields, ref, "Field of `"+sh.Name+"`.")
}

// storeNameItems lists the stores a file may read: every global store plus the
// local store declared in the same file.
func storeNameItems(file *syntax.File) []completionResult {
	if file == nil {
		return nil
	}
	out := make([]completionResult, 0, len(file.Stores))
	for _, st := range file.Stores {
		if !st.Global && st.Src != file.Src {
			continue
		}
		out = append(out, completionResult{
			Label:  st.Name,
			Kind:   kindClass,
			Detail: "store",
			Documentation: &doc{Kind: "markdown", Value: "**store." + st.Name + "**\n\n" +
				"A named store declared in " + st.Src + ". Set a field from Go with `window.Store(\"" + st.Name + "\").SetData(…)`; register a handler with `SetHandler`."},
		})
	}
	return out
}

// storeFieldItems lists a store's fields, marking handlers with a call.
func storeFieldItems(st *syntax.DataStore) []completionResult {
	if st == nil {
		return nil
	}
	out := make([]completionResult, 0, len(st.Fields))
	for _, f := range st.Fields {
		label, kind, note := f.Name, kindProperty, "Set it from Go with `window.Store(\""+st.Name+"\").SetData(\""+f.Name+"\", …)`."
		if f.Type.Kind == syntax.TypeFunc {
			label = f.Name + "()"
			kind = kindFunction
			note = "A handler; call it in an event such as `onClick: store." + st.Name + "." + f.Name + "(…)`. Register the body with `window.Store(\"" + st.Name + "\").SetHandler(\"" + f.Name + "\", …)`."
		}
		out = append(out, completionResult{
			Label:  label,
			Kind:   kind,
			Detail: "store." + st.Name + "." + f.Name + " · " + f.Type.String(),
			Documentation: &doc{Kind: "markdown", Value: "**store." + st.Name + "." + f.Name + "**\n\n" +
				"Type: `" + f.Type.String() + "`\n\n" + note},
		})
	}
	return out
}

// fieldItems lists declarations as completion items, with their type and the
// one line that explains where the value comes from.
func fieldItems(fields []syntax.Field, prefix, source string) []completionResult {
	out := make([]completionResult, 0, len(fields))
	for _, f := range fields {
		typ := f.Type.String()
		kind := kindVariable
		if f.Type.Kind == syntax.TypeFunc {
			kind = kindFunction
		}
		out = append(out, completionResult{
			Label:  f.Name,
			Kind:   kind,
			Detail: prefix + "." + f.Name + " · " + typ,
			Documentation: &doc{Kind: "markdown", Value: "**" + prefix + "." + f.Name + "**\n\n" +
				declDoc(f, prefix) + "\n\n" + source},
		})
	}
	return out
}

// declDoc is the hover text of one declaration: its Go type and what it holds.
// storeDoc describes a store declaration for hover.
func storeDoc(st *syntax.DataStore) string {
	if st == nil {
		return ""
	}
	where := "local to " + st.Src
	if st.Global {
		where = "global"
	}
	return "A " + where + " store with " + fmt.Sprint(len(st.Fields)) + " field(s). Set a field from Go with `window.Store(\"" + st.Name + "\").SetData(…)`; register a handler with `SetHandler`."
}

func declDoc(f syntax.Field, prefix string) string {
	var b strings.Builder
	b.WriteString("Type: `" + f.Type.String() + "`")
	switch f.Type.Kind {
	case syntax.TypeSlice:
		b.WriteString("\n\nA list. Walk it with `for i, row := range " + prefix + "." + f.Name + "`; " +
			"`_` ignores the index.")
	case syntax.TypeMap:
		b.WriteString("\n\nA map. Walk it with `for key, value := range " + prefix + "." + f.Name + "`.")
	case syntax.TypeFunc:
		b.WriteString("\n\nHandler: `" + f.Type.String() + "`")
		switch prefix {
		case "props":
			b.WriteString("\n\nA handler prop. The instance passes it without parentheses: `" + f.Name +
				": store.App.handler`, a setup function, or an inline `" + f.Type.String() +
				" { … }`. Inside the fragment, call it as `props." + f.Name + "(…)`.")
		case "store field":
			b.WriteString("\n\nA handler the app registers with `window.Store(…).SetHandler(…)`. " +
				"An event takes it without parentheses: `onClick: store.App." + f.Name + "`.")
		default:
			b.WriteString("\n\nA function value: an event takes it without parentheses.")
		}
	case syntax.TypeScalar:
		if f.Type.Name == "color" {
			b.WriteString("\n\nA colour: a theme role, a name the app defines with `ui.SetCustomColor`, or a `#rrggbb` literal.")
		} else if isNumericName(f.Type.Name) {
			b.WriteString("\n\nA number: arithmetic, comparisons and `formatf` verbs all apply.")
		} else if f.Type.Name == "bool" {
			b.WriteString("\n\nA bool: use it as an `if` condition, directly or in a comparison.")
		} else {
			b.WriteString("\n\nA string: `+` joins it with any value, and `formatf` formats it.")
		}
	}
	return b.String()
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

// idMemberItems completes `abc.width`, where `abc` is an id declared in the
// file. It offers the element's properties (the schema already merges the
// common ones into Attrs), so an id reference reads like the node it names.
func idMemberItems(file *syntax.File, ref string) []completionResult {
	id, ok := idElementAt(file, ref)
	if !ok {
		return nil
	}
	return elementMemberItems(id.kind, ref, idCanScroll(id))
}

// parentItems completes `parent.` and `parent.parent.`: the properties of the
// element that many steps above the one holding the cursor.
func parentItems(file *syntax.File, off, steps int) []completionResult {
	chain := elementChain(file, off)
	i := len(chain) - 1 - steps
	if i < 0 {
		return nil
	}
	return elementMemberItems(chain[i].Name, "parent", scrollsKind(chain[i].Name))
}

// elementMemberItems lists what `prefix.` offers for an element of this kind.
func elementMemberItems(kind, ref string, canScroll bool) []completionResult {
	el, ok := schema.Lookup(kind)
	if !ok {
		return nil
	}
	out := make([]completionResult, 0, len(el.Attrs)+3)
	for _, p := range el.Attrs {
		out = append(out, completionResult{
			Label:         p.Name,
			Kind:          kindProperty,
			Detail:        ref + "." + p.Name + " · " + p.Type.String(),
			Documentation: &doc{Kind: "markdown", Value: propDoc(el.Name, p)},
		})
	}
	if animatedKind(el.Name) || canScroll {
		for _, m := range schema.NodeMethods {
			if !kindHasNodeMethod(el.Name, m) && !(canScroll && schema.ScrollMethod(m)) {
				continue
			}
			detail := ref + "." + m + "() · playback"
			if schema.ScrollMethod(m) {
				detail = ref + "." + m + "() · scroll"
			}
			out = append(out, completionResult{
				Label:         m + "(…)",
				InsertText:    m + "(",
				Kind:          kindFunction,
				Detail:        detail,
				Documentation: &doc{Kind: "markdown", Value: nodeMethodDoc(m)},
			})
		}
	}
	out = append(out, completionResult{
		Label:         "state",
		Kind:          kindProperty,
		Detail:        ref + ".state.hover · bool",
		Documentation: &doc{Kind: "markdown", Value: stateNamespaceDoc},
	})
	return out
}

// stateValueItems lists the state keys a value can read, without `default`,
// which is a modifier fallback rather than a state.
func stateValueItems() []completionResult {
	out := make([]completionResult, 0, len(schema.StateNames))
	for _, name := range schema.StateValueNames() {
		out = append(out, completionResult{
			Label:         name,
			Kind:          kindEnumMember,
			Detail:        "state." + name + " · bool",
			Documentation: &doc{Kind: "markdown", Value: stateKeyDoc(name)},
		})
	}
	return out
}

// animatedKind reports whether an element plays an animation, so an id of that
// kind offers the playback methods.
func animatedKind(kind string) bool {
	switch kind {
	case "Image", "SVG", "Audio", "Video":
		return true
	}
	return false
}

// kindHasNodeMethod reports whether a kind accepts a node method: the playback
// transport on an animation or a player, and expand on a component with an
// expanded state.
func kindHasNodeMethod(kind, method string) bool {
	if method == "clear" {
		switch kind {
		case "TextField", "SearchBar", "TextArea":
			return true
		}
		return false
	}
	if method == "expand" || method == "setObscureText" {
		el, ok := schema.Lookup(kind)
		if !ok {
			return false
		}
		if method == "expand" {
			return el.Prop("expanded") != nil
		}
		return el.Prop("obscureText") != nil
	}
	return animatedKind(kind)
}

// nodeMethodDoc explains one playback method, for completion and hover.
// idCanScroll reports whether an id names an element that scrolls: one that
// does so by kind, or one whose design says `scroll: true`.
func idCanScroll(id idElement) bool {
	if id.scrollSet {
		return id.scroll
	}
	return scrollsKind(id.kind)
}

// scrollsKind reports whether a kind scrolls without the `scroll` property:
// the containers that do so by default and the components that always do.
func scrollsKind(kind string) bool {
	switch kind {
	case "Column", "Row", "Flex", "Carousel", "NavigationRail",
		"List", "Menu", "NavigationDrawer", "Dialog", "DatePicker", "Table":
		return true
	}
	return false
}

func nodeMethodDoc(name string) string {
	switch name {
	case "play":
		return "**play()**\n\nResumes the animation, or replays it after `stop()` or a finished one-shot."
	case "pause":
		return "**pause()**\n\nHolds the current frame; `play()` carries on from it."
	case "stop":
		return "**stop()**\n\nRewinds to the first frame and pauses there; `play()` starts it again."
	case "toggle":
		return "**toggle()**\n\nStarts a paused player and pauses a playing one."
	case "seek":
		return "**seek(seconds)**\n\nJumps to a position in seconds; the decoder restarts there."
	case "volume":
		return "**volume(0..1)**\n\nSets the player's volume."
	case "fullscreen":
		return "**fullscreen()**\n\nFills the window with a video and puts the window in fullscreen; Escape leaves."
	case "windowed":
		return "**windowed()**\n\nLeaves fullscreen and puts the video back in its box."
	case "audioTrack":
		return "**audioTrack(0)**\n\nPicks the audio stream, 0 being the first."
	case "expand":
		return "**expand(on?)**\n\nSets the component's `expanded` state; with no argument it toggles. `split.expand(true)` opens, `split.expand()` flips it, and a design reads the result as `split.expanded`."
	case "clear":
		return "**clear()**\n\nEmpties the field, drops the selection and returns the caret to the start."
	case "setObscureText":
		return "**setObscureText(true|false)**\n\nHides or shows a text field's value; a hidden field paints one dot per character. The value is unchanged, so `onEdit` keeps reporting the real string."
	case "toggleFullscreen":
		return "**toggleFullscreen()**\n\nFlips between fullscreen and windowed."
	case "scrollTo":
		return "**scrollTo(offset)**\n\nJumps to an offset along the area's scrolling axis, clamped to the content."
	case "scrollToSmooth":
		return "**scrollToSmooth(offset, duration)**\n\nEases to an offset over a duration such as `300ms`; the default curve starts fast and lands soft."
	case "scrollToNthChild":
		return "**scrollToNthChild(n, align?)**\n\nScrolls the nth visible direct child, counting from one, into view. The optional alignment is `start` (the default), `center` or `end`."
	case "scrollToNthChildSmooth":
		return "**scrollToNthChildSmooth(n, align?, duration)**\n\nEases the nth visible direct child into view over a duration; the optional `start`, `center` or `end` comes before the duration."
	case "scrollToChild":
		return "**scrollToChild(id, align?)**\n\nScrolls an element anywhere inside the area into view. The optional alignment is `start` (the default), `center` or `end`."
	case "scrollToChildSmooth":
		return "**scrollToChildSmooth(id, align?, duration)**\n\nEases an element anywhere inside the area into view over a duration; the optional `start`, `center` or `end` comes before the duration."
	}
	return ""
}

// loopShapeAt resolves a loop variable at off: the innermost loop whose body
// contains the cursor and whose value name is ref. A loop over a slice of a
// declared type completes that type's fields.
func loopShapeAt(file *syntax.File, src []byte, off int, ref string) *syntax.DataShape {
	if file == nil || file.Root == nil {
		return nil
	}
	var found *syntax.DataShape
	var walk func(blk *syntax.Block)
	walk = func(blk *syntax.Block) {
		if off <= int(blk.At) || off > int(blk.Close) {
			return
		}
		if blk.Kind == syntax.BlockFor && blk.LoopVal() == ref {
			found = rangeElemShape(file, blk)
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
	return found
}

// rangeElemShape resolves the declared shape a loop's value holds.
func rangeElemShape(file *syntax.File, blk *syntax.Block) *syntax.DataShape {
	if id, ok := blk.Range.(*syntax.Ident); ok {
		for i := range file.Setups {
			if file.Setups[i].Src == blk.Src {
				return setupValueShape(&file.Setups[i], id.Val)
			}
		}
		return nil
	}
	ref, ok := blk.Range.(*syntax.Ref)
	if !ok {
		return nil
	}
	var t *syntax.Type
	path := ref.Path
	switch ref.ID {
	case "store":
		st := file.Store(ref.Prop)
		if st == nil || (!st.Global && st.Src != file.Src) || len(ref.Path) == 0 {
			return nil
		}
		f := st.Field(ref.Path[0])
		if f == nil {
			return nil
		}
		t = &f.Type
		path = ref.Path[1:]
	case "props":
		if pr := file.Prop(ref.Prop); pr != nil {
			t = &pr.Type
		}
	}
	t = typeAtFieldPath(file, t, path)
	if t == nil || t.Kind != syntax.TypeSlice {
		return nil
	}
	return shapeOf(file, t.Elem)
}

// typeAtFieldPath walks the fields a reference names after its first one, so a
// loop over `store.Auth.device.Users` holds a User.
func typeAtFieldPath(file *syntax.File, t *syntax.Type, path []string) *syntax.Type {
	for _, name := range path {
		sh := shapeOf(file, t)
		if sh == nil {
			return nil
		}
		var next *syntax.Type
		for i := range sh.Fields {
			if fieldMatchesName(sh.Fields[i].Name, name) {
				next = &sh.Fields[i].Type
				break
			}
		}
		if next == nil {
			return nil
		}
		t = next
	}
	return t
}

// switchHeaderAt reports whether off sits in a switch body before its first
// arm, where only case and default are legal. Inside an arm the body takes
// elements, so completion must offer those instead.
func switchHeaderAt(file *syntax.File, src []byte, off int) bool {
	if braceWord(src, off) != "switch" {
		return false
	}
	if file == nil || file.Root == nil {
		return true
	}
	var best *syntax.Block
	syntax.WalkElements(file.Root, func(e *syntax.Element) {
		for _, m := range e.Members {
			if b, ok := m.(*syntax.Block); ok {
				walkBlocks(b, func(x *syntax.Block) {
					if x.Kind != syntax.BlockSwitch || off <= int(x.At) || off > int(x.Close) {
						return
					}
					if best == nil || int(x.At) > int(best.At) {
						best = x
					}
				})
			}
		}
	})
	if best == nil {
		return true
	}
	for _, br := range best.Branches {
		if int(br.At) < off {
			return false
		}
	}
	return true
}

// shapeOf resolves a type to the declared shape it names.
func shapeOf(file *syntax.File, t *syntax.Type) *syntax.DataShape {
	if t == nil || t.Kind != syntax.TypeScalar {
		return nil
	}
	return file.Shape(t.Name)
}

// walkElementsIn visits the blocks directly inside an element.
func walkElementsIn(e *syntax.Element, fn func(*syntax.Block)) {
	for _, m := range e.Members {
		if blk, ok := m.(*syntax.Block); ok {
			fn(blk)
		}
	}
}

// valueItems offers the values a property accepts. The bool reports that the
// list was cut short, so the client asks again as the user types.
// setupAt reports the setup block containing off.
func setupAt(file *syntax.File, off int) (syntax.Setup, bool) {
	if file == nil {
		return syntax.Setup{}, false
	}
	for _, st := range file.Setups {
		if off >= int(st.Body) && off <= int(st.Body)+len(st.Code) {
			return st, true
		}
	}
	return syntax.Setup{}, false
}

// visibleStoresFor lists the stores a file may read.
func visibleStoresFor(file *syntax.File, src string) []syntax.DataStore {
	if file == nil {
		return nil
	}
	out := make([]syntax.DataStore, 0, len(file.Stores))
	for _, st := range file.Stores {
		if st.Global || st.Src == src {
			out = append(out, st)
		}
	}
	return out
}

// inlineAt returns the inline function whose body contains off.
func inlineAt(file *syntax.File, off int) (*syntax.FuncLit, *syntax.Setup, bool) {
	if file == nil {
		return nil, nil, false
	}
	for _, lit := range syntax.FuncLits(file) {
		if lit == nil || off < int(lit.BodyAt) || off > int(lit.BodyAt)+len(lit.Body) {
			continue
		}
		for i := range file.Setups {
			if file.Setups[i].Src == lit.Src {
				return lit, &file.Setups[i], true
			}
		}
		// An inline handler can live in a page with no setup block at all; give
		// the Go analysis an empty setup so the handler still completes.
		return lit, &syntax.Setup{Src: lit.Src, Props: lit.Props}, true
	}
	return nil, nil, false
}

// inlineCompletionItems lists Go names inside an inline handler, with the
// captures and parameters in scope.
func inlineCompletionItems(st *syntax.Setup, lit *syntax.FuncLit, off int, file *syntax.File) []completionResult {
	if len(lit.Captures) == 0 {
		// Completion parses the document without validating it. The capture
		// list is what puts loop rows in the wrapper's scope.
		_, _ = schema.Validate(file)
	}
	if q := inlineQualifier(lit, off); q != "" {
		for _, c := range append(append([]syntax.Field(nil), lit.Captures...), lit.Params...) {
			if c.Name != q || c.Type.Kind != syntax.TypeScalar {
				continue
			}
			if sh := setupTypeShape(st, c.Type.Name); sh != nil {
				return fieldItems(sh.Fields, q, "Field of "+sh.Name+".")
			}
		}
	}
	a, bodyStart := inlineAnalysis(st, lit, file)
	items := a.Complete(bodyStart + off - int(lit.BodyAt))
	isRouter := routerQualifierAt(lit.Body, off-int(lit.BodyAt))
	out := make([]completionResult, 0, len(items))
	for _, item := range items {
		out = append(out, completionResult{
			Label:         item.Label,
			Kind:          setupKind(item.Kind),
			Detail:        item.Detail,
			Documentation: &doc{Kind: "markdown", Value: "**" + item.Label + "**\n\n" + setupKindName(item.Kind) + " in this inline handler's scope."},
		})
	}
	routerFixItems(out, isRouter)
	return out
}

// inlineQualifier is the name before the dot at off inside an inline body.
func inlineQualifier(lit *syntax.FuncLit, off int) string {
	if lit == nil {
		return ""
	}
	body := lit.Body
	i := off - int(lit.BodyAt)
	if i <= 0 || i > len(body) || body[i-1] != '.' {
		return ""
	}
	j := i - 1
	for j > 0 {
		c := body[j-1]
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			break
		}
		j--
	}
	if j == i-1 {
		return ""
	}
	return body[j : i-1]
}

// inlineAnalysis type-checks an inline body with its captures as parameters.
func inlineAnalysis(st *syntax.Setup, lit *syntax.FuncLit, file *syntax.File) (*gosetup.Analysis, int) {
	var params []string
	used := map[string]bool{}
	add := func(name string, t syntax.Type) {
		if name == "" || name == "_" || used[name] {
			return
		}
		used[name] = true
		params = append(params, name+" "+t.String())
	}
	for _, c := range lit.Captures {
		add(c.Name, c.Type)
	}
	for _, p := range lit.Params {
		add(p.Name, p.Type)
	}
	prefix := "\nfunc goiInline(" + strings.Join(params, ", ") + ")"
	if lit.Result != nil {
		prefix += " " + lit.Result.String()
	}
	prefix += " {\n"
	code := st.Code + prefix + lit.Body + "\n}"
	a := gosetup.AnalyzeWithStores(code, visibleStoresFor(file, st.Src), file.Shapes, st.Props)
	return a, len(st.Code) + len(prefix)
}

// setupValueShape resolves a setup variable holding a slice of a struct
// declared in the same setup block, so a loop over it offers the row fields.
func setupValueShape(st *syntax.Setup, name string) *syntax.DataShape {
	f, _ := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+st.Code, 0)
	if f == nil {
		return nil
	}
	var elem string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, n := range vs.Names {
					if n.Name != name {
						continue
					}
					var typ ast.Expr = vs.Type
					if typ == nil && i < len(vs.Values) {
						if c, ok := vs.Values[i].(*ast.CompositeLit); ok {
							typ = c.Type
						}
					}
					if arr, ok := typ.(*ast.ArrayType); ok {
						if id, ok := arr.Elt.(*ast.Ident); ok {
							elem = id.Name
						}
					}
				}
			}
		}
	}
	if elem == "" {
		return nil
	}
	return setupTypeShape(st, elem)
}

// setupTypeShape resolves a struct declared in the setup block.
func setupTypeShape(st *syntax.Setup, name string) *syntax.DataShape {
	f, _ := parser.ParseFile(token.NewFileSet(), "_.go", "package setup\n"+st.Code, 0)
	if f == nil {
		return nil
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != name {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			sh := &syntax.DataShape{Name: name}
			for _, field := range st.Fields.List {
				typ, ok := goInlineType(field.Type)
				if !ok {
					continue
				}
				for _, n := range field.Names {
					sh.Fields = append(sh.Fields, syntax.Field{Name: n.Name, Type: typ})
				}
			}
			return sh
		}
	}
	return nil
}

func goInlineType(e ast.Expr) (syntax.Type, bool) {
	switch x := e.(type) {
	case *ast.Ident:
		return syntax.Type{Kind: syntax.TypeScalar, Name: x.Name}, true
	case *ast.ArrayType:
		el, ok := goInlineType(x.Elt)
		if !ok {
			return syntax.Type{}, false
		}
		return syntax.Type{Kind: syntax.TypeSlice, Elem: &el}, true
	case *ast.MapType:
		key, ok := x.Key.(*ast.Ident)
		if !ok {
			return syntax.Type{}, false
		}
		el, ok := goInlineType(x.Value)
		if !ok {
			return syntax.Type{}, false
		}
		return syntax.Type{Kind: syntax.TypeMap, Name: key.Name, Elem: &el}, true
	case *ast.StarExpr:
		return goInlineType(x.X)
	}
	return syntax.Type{}, false
}

// setupCompletionItems lists Go names at a position inside a setup body.
func setupCompletionItems(st syntax.Setup, off int, file *syntax.File) []completionResult {
	a := gosetup.AnalyzeWithStores(st.Code, visibleStoresFor(file, st.Src), file.Shapes, st.Props)
	items := a.Complete(off - int(st.Body))
	isRouter := routerQualifierAt(st.Code, off-int(st.Body))
	out := make([]completionResult, 0, len(items))
	for _, item := range items {
		out = append(out, completionResult{
			Label:         item.Label,
			Kind:          setupKind(item.Kind),
			Detail:        item.Detail,
			Documentation: &doc{Kind: "markdown", Value: "**" + item.Label + "**\n\n" + setupKindName(item.Kind) + " declared in this file's `setup` block."},
		})
	}
	routerFixItems(out, isRouter)
	return out
}

// setupValueItems lists the declarations of the setup block that owns off.
// A fragment's elements see only the fragment's setup; an entry page sees its
// own.
func setupValueItems(file *syntax.File, off int) []completionResult {
	if file == nil {
		return nil
	}
	src := ""
	if el := elementAt(file, off); el != nil {
		src = el.Src
	}
	var out []completionResult
	for _, st := range file.Setups {
		if src != "" && st.Src != src {
			continue
		}
		a := gosetup.Analyze(st.Code)
		for _, sym := range a.Symbols() {
			if sym.Name == "router" {
				out = append(out, completionResult{
					Label: "router", Kind: kindClass,
					Detail:        "router · the window's navigation handle",
					Documentation: &doc{Kind: "markdown", Value: routerNamespaceDoc()},
				})
				continue
			}
			item := completionResult{
				Label:         sym.Name,
				Kind:          setupKind(sym.Kind),
				Detail:        "setup · " + sym.Detail,
				Documentation: &doc{Kind: "markdown", Value: "**" + sym.Name + "**\n\nA " + setupKindName(sym.Kind) + " declared in this file's setup block."},
			}
			if sym.Kind == "function" {
				item.Label += "(…)"
				item.InsertText = sym.Name + "("
			}
			out = append(out, item)
		}
	}
	return out
}

func setupKind(kind string) int {
	switch kind {
	case "function":
		return kindFunction
	case "variable":
		return kindVariable
	case "constant":
		return kindConstant
	case "type":
		return kindClass
	case "package":
		return kindFolder
	default:
		return kindKeyword
	}
}

func setupKindName(kind string) string {
	switch kind {
	case "function":
		return "function"
	case "type":
		return "type"
	case "constant":
		return "constant"
	case "package":
		return "package"
	default:
		return "variable"
	}
}
