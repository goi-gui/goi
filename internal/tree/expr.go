package tree

import (
	"fmt"
	"math"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/csscolor"
	"github.com/goi-gui/goi/internal/i18n"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/syntax"
)

// exprSpec is one expression-valued property. The value stays a syntax
// expression so it can be re-read whenever a frame runs: a reference may point
// at a Go-set property or at the current theme.
type exprSpec struct {
	name  string
	value syntax.Value
	// src and scope are where the expression was written: a fragment call's
	// override may name the caller's setup, not the fragment's.
	src   string
	scope string
	// parentRead marks an expression that reads `parent`, so layout re-runs it
	// after the parent's own size is known.
	parentRead bool
}

// isExpression reports whether a value needs resolving rather than a plain
// literal write.
func isExpression(v syntax.Value) bool {
	switch x := v.(type) {
	case *syntax.Percent, *syntax.Ref, *syntax.Index, *syntax.Binary, *syntax.Unary, *syntax.Ternary:
		return true
	case *syntax.Nil:
		// `nil` clears an inherited property through the same write path.
		return true
	case *syntax.Call:
		// A builtin, setup call, store handler or props handler returns a
		// value; an event call is bound separately and never reaches here.
		return true
	case *syntax.List:
		// A list is dynamic only when an item is: a literal item, and a
		// `theme.` role, are what the list cell takes directly.
		for _, it := range x.Items {
			if isExpression(it) && !isColorRef(it) {
				return true
			}
		}
	}
	return false
}

// isLoopVar reports whether v is a bare name bound by an enclosing {#each}
// block. Such a name looks like an enum literal, but at runtime it is the row's
// value, so it has to be stored as an expression rather than written once.
func (b *NodeBase) isLoopVar(v syntax.Value) bool {
	id, ok := v.(*syntax.Ident)
	if !ok {
		return false
	}
	for s := b.scope; s != nil; s = s.parent {
		if s.name == id.Val {
			return true
		}
	}
	return false
}

// listUsesVariable reports whether a list literal holds a setup value or loop
// variable, so it has to be evaluated every frame instead of written once.
func (b *NodeBase) listUsesVariable(v syntax.Value, src, scope string) bool {
	list, ok := v.(*syntax.List)
	if !ok {
		return false
	}
	for _, item := range list.Items {
		if id, ok := item.(*syntax.Ident); ok {
			if b.tree != nil {
				if _, ok := b.tree.setupValue(src, scope, id.Val); ok {
					return true
				}
			}
			if b.isLoopVar(id) {
				return true
			}
			continue
		}
		if b.listUsesVariable(item, src, scope) {
			return true
		}
	}
	return false
}

// isColorRef reports whether a value names a colour role, which a list item
// keeps as a role rather than evaluating to a value.
func isColorRef(v syntax.Value) bool {
	r, ok := v.(*syntax.Ref)
	return ok && (r.ID == "theme" || r.ID == "customColor")
}

// applyValue writes a property value from the .goi file, which may be an
// expression. Expressions are recorded for the frame loop instead of stored in
// the property cell directly.
func (b *NodeBase) applyValue(name string, v syntax.Value) bool {
	return b.applyValueFrom(name, v, nodeSource(b), nodeScope(b))
}

// applyValueFrom is applyValue for a value written in src and instance scope.
func (b *NodeBase) applyValueFrom(name string, v syntax.Value, src, scope string) bool {
	// A bare name that a setup block declared is a value, not an enum or a
	// string literal, so it has to be re-read with the other expressions. A
	// list with such an item follows the same rule.
	if id, ok := v.(*syntax.Ident); ok && b.tree != nil {
		if _, ok := b.tree.setupValue(src, scope, id.Val); ok {
			return b.setExprFrom(name, v, src, scope)
		}
	}
	if b.listUsesVariable(v, src, scope) {
		return b.setExprFrom(name, v, src, scope)
	}
	// A colour reference is a literal for the cell, though it reads like a
	// reference: the resolver keeps it as a role and rewrites it per theme.
	if r, ok := v.(*syntax.Ref); ok && (r.ID == "theme" || r.ID == "customColor") {
		b.clearExpr(name)
		if b.SetPropLiteral(name, v) {
			b.mark(b.PropDirty(name))
			return true
		}
	}
	if !isExpression(v) && !b.isLoopVar(v) && b.applyTransitionLiteral(name, v) {
		return true
	}
	if isExpression(v) || b.isLoopVar(v) {
		return b.setExprFrom(name, v, src, scope)
	}
	b.clearExpr(name)
	return b.SetPropLiteral(name, v)
}

func (b *NodeBase) setExprFrom(name string, v syntax.Value, src, scope string) bool {
	b.properties()
	if _, ok := b.byName[name]; !ok {
		return false
	}
	for j := range b.exprs {
		if b.exprs[j].name == name {
			b.exprs[j].value = v
			b.exprs[j].src = src
			b.exprs[j].scope = scope
			b.exprs[j].parentRead = usesParent(v)
			return true
		}
	}
	b.exprs = append(b.exprs, exprSpec{name: name, value: v, src: src, scope: scope, parentRead: usesParent(v)})
	if b.tree != nil && !b.exprListed {
		b.exprListed = true
		b.tree.exprNodes = append(b.tree.exprNodes, b)
	}
	return true
}

func (b *NodeBase) clearExpr(name string) {
	for i := range b.exprs {
		if b.exprs[i].name == name {
			b.exprs = append(b.exprs[:i], b.exprs[i+1:]...)
			return
		}
	}
}

func (b *NodeBase) exprSpecFor(name string) (exprSpec, bool) {
	for i := range b.exprs {
		if b.exprs[i].name == name {
			return b.exprs[i], true
		}
	}
	return exprSpec{}, false
}

// PercentWidth reports a declared percentage width as a fraction: `width: 10%`
// is 0.1. ResolveSize only runs for nodes the generic flow places, so a node
// that reads a child's width itself (a TableColumn) asks here instead.
func (b *NodeBase) PercentWidth() (float64, bool) {
	spec, ok := b.exprSpecFor("width")
	if !ok {
		return 0, false
	}
	p, ok := spec.value.(*syntax.Percent)
	if !ok {
		return 0, false
	}
	return p.Val / 100, true
}

// PercentHeight reports a declared percentage height as a fraction.
func (b *NodeBase) PercentHeight() (float64, bool) {
	spec, ok := b.exprSpecFor("height")
	if !ok {
		return 0, false
	}
	p, ok := spec.value.(*syntax.Percent)
	if !ok {
		return 0, false
	}
	return p.Val / 100, true
}

// DeclaredSize reports which axes have a size layout can place before reading
// content: a positive literal or a percentage (`size: 50%` counts for both).
// An axis whose size comes from the content stays false.
func (b *NodeBase) DeclaredSize() (width, height bool) {
	width, height = b.width.Get() > 0, b.height.Get() > 0
	if _, ok := b.PercentWidth(); ok {
		width = true
	}
	if _, ok := b.PercentHeight(); ok {
		height = true
	}
	if spec, ok := b.exprSpecFor("size"); ok {
		if _, ok := spec.value.(*syntax.Percent); ok {
			width, height = true, true
		}
	}
	return width, height
}

// colorRef is a theme or custom colour a design wrote inside an expression:
// the role name, not the value. It stays a name so a change of theme keeps the
// property following the scheme, exactly like the literal `background:
// theme.primary` does.
type colorRef struct {
	ns   string // "theme" or "custom"
	role string
}

// nilValue is what `nil` evaluates to: it does not write a property, it clears
// the override so the property follows what it started at.
type nilValue struct{}

// writeExpr stores a resolved value without going through Go's Prop.Set, then
// marks the node for the work the property needs. A value that did not change
// costs nothing, which is what keeps a per-frame re-evaluation cheap.
func (b *NodeBase) writeExpr(name string, v any) {
	if _, ok := v.(nilValue); ok {
		b.clearProp(name)
		return
	}
	if r, ok := v.(colorRef); ok {
		b.writeRole(name, r.ns+":"+r.role)
		return
	}
	if b.writeTransitionExpr(name, v) {
		return
	}
	// A number written into a string property is formatted, so `text: data.count`
	// reads naturally instead of silently doing nothing.
	if f, ok := v.(float64); ok && b.propIsString(name) {
		v = strconv.FormatFloat(f, 'f', -1, 64)
	}
	// The unchanged case is the common one on a repaint, and building the
	// literal would allocate, so check first.
	if b.sameExprValue(name, v) {
		return
	}
	lit, ok := exprLiteral(v)
	if !ok {
		return
	}
	if b.SetPropLiteral(name, lit) {
		b.mark(b.PropDirty(name))
	}
}

// writeNumber is writeExpr for a resolved number, without boxing it into an
// interface or building a syntax literal. ResolveSize runs it for every percent
// width and height during layout, so the common case stays allocation-free.
func (b *NodeBase) writeNumber(name string, f float64) {
	b.properties()
	i, ok := b.byName[name]
	if !ok {
		return
	}
	p := &b.props[i]
	if p.kind != propNumber {
		b.writeExpr(name, f)
		return
	}
	// A declared transition owns the write, exactly as it does in writeExpr.
	if st, ok := b.transitionStateFor(name); ok {
		b.startNumber(name, st, f)
		return
	}
	c := p.cell.(*Prop[float64])
	if c.val == f {
		return
	}
	c.val = f
	c.written = true
	b.mark(p.Dirty)
}

// exprLiteral turns a resolved value back into the literal the property writer
// reads: a number, a string, a bool, a colour, a colour role, or a list of them.
func exprLiteral(v any) (syntax.Value, bool) {
	// A store list or a fixed coordinate array is a list value for a list
	// property, which is how a design walks API coordinates into a Geom.
	if items, ok := sliceItems(v); ok {
		out := make([]syntax.Value, len(items))
		for i, it := range items {
			lit, ok := exprLiteral(it)
			if !ok {
				return nil, false
			}
			out[i] = lit
		}
		return &syntax.List{Items: out}, true
	}
	switch x := v.(type) {
	case float64:
		return &syntax.Number{Val: x}, true
	case string:
		// A gradient or a CSS colour keyword has to stay a string: the colour
		// writer reads those from the string form, and an Ident would turn
		// "linear-gradient(...)" into a role name.
		if csscolor.IsGradient(x) {
			return &syntax.String{Val: x}, true
		}
		if _, ok := csscolor.Parse(x); ok {
			return &syntax.String{Val: x}, true
		}
		// Ident, not String: a string expression can feed an enum, a text
		// property or a color role, and all three accept an identifier.
		return &syntax.Ident{Val: x}, true
	case bool:
		return &syntax.Bool{Val: x}, true
	case uint32:
		return &syntax.Color{RGBA: x}, true
	case colorRef:
		id := "theme"
		if x.ns == "custom" {
			id = "customColor"
		}
		return &syntax.Ref{ID: id, Prop: x.role}, true
	}
	return nil, false
}

func (b *NodeBase) sameExprValue(name string, v any) bool {
	// An empty string means "no colour", which must reach the writer so it can
	// clear whatever the other arm set.
	if s, ok := v.(string); ok && s != "" && b.colorRoleFor(name) == s {
		return true
	}
	b.properties()
	i, ok := b.byName[name]
	if !ok {
		return false
	}
	return b.props[i].Same(v)
}

// ApplyExpressions resolves every expression that does not need the parent's
// size. The frame loop calls it before checking whether a frame is needed, so a
// Go property change that an expression reads also reaches the screen.
func (t *Tree) ApplyExpressions() {
	// The cycle detector is a tree-owned stack, so it has to start empty and
	// not keep whatever depth the previous pass reached.
	t.evalSeen = t.evalSeen[:0]
	for _, b := range t.exprNodes {
		b.applyExpressions()
	}
	// A chart's data is a copy of its series cells, so a cell that just changed
	// has to reach the copy before the frame is laid out.
	for _, c := range t.dynamicCharts {
		c.syncData()
	}
	// A palette's command list is a copy of its design Command cells, so a
	// cell that just changed has to reach the list before it is read.
	for _, p := range t.dynamicPalettes {
		p.syncCommands()
	}
	// Block conditions may read the same properties; both passes use the
	// values as they are now, so they run together.
	t.applyConds()
	t.syncScopeVisibility()
	// A modifier's condition reads the values this pass just wrote, so the
	// resolved property stays in the same frame.
	t.applyModifiers()
}

// ApplyExpressions is the layout entry point; it delegates to the owning tree.
func (b *NodeBase) ApplyExpressions() {
	if b.tree != nil {
		b.tree.ApplyExpressions()
	}
}

// Viewport returns the logical client size of the last layout pass. A popover
// uses it to keep its panel on screen.
func (t *Tree) Viewport() (w, h float64) {
	if t == nil {
		return 0, 0
	}
	return t.viewW, t.viewH
}

// SetViewport records the logical window size for `window.width` and
// `window.height` in expressions.
func (t *Tree) SetViewport(w, h float64) {
	t.viewW, t.viewH = w, h
}

// Mode is a light or dark scheme, the value a design reads as `app.mode` and an
// app reads from Window.Mode.
type Mode uint8

// Mode values. ModeUnknown is only reported for the desktop's preference when
// the platform does not say what it is.
const (
	ModeLight Mode = iota
	ModeDark
	ModeUnknown
)

// String returns the design-side name: light, dark, or unknown.
func (m Mode) String() string {
	switch m {
	case ModeDark:
		return "dark"
	case ModeUnknown:
		return "unknown"
	}
	return "light"
}

// Dark reports whether the mode is dark, which is what `app.dark` exposes.
func (m Mode) Dark() bool { return m == ModeDark }

// Mode reports the mood of the resolved scheme, which is what `app.mode`
// exposes to a design. Until the driver resolves a registered scheme, the tree
// falls back to the convention that a theme called "dark" is dark.
func (t *Tree) Mode() Mode {
	if t.modeSet {
		return t.mode
	}
	if t.Root != nil && t.Root.Theme.Get() == "dark" {
		return ModeDark
	}
	return ModeLight
}

// SetMode records the mood of the resolved scheme. The driver sets it whenever
// it picks a theme, so a custom dark theme still reads as dark.
func (t *Tree) SetMode(m Mode) {
	t.mode, t.modeSet = m, true
}

// Dark reports whether the resolved scheme is dark.
func (t *Tree) Dark() bool { return t.Mode().Dark() }

// SetDark is SetMode as a bool, for callers that only know the polarity.
func (t *Tree) SetDark(dark bool) {
	if dark {
		t.SetMode(ModeDark)
		return
	}
	t.SetMode(ModeLight)
}

// SystemMode reports the desktop's light/dark preference, or ModeUnknown when
// the platform does not report one.
func (t *Tree) SystemMode() Mode { return t.systemMode }

// SetSystemMode records the desktop preference, so a design can follow it with
// `theme: app.systemMode`.
func (t *Tree) SetSystemMode(m Mode) { t.systemMode = m }

// TextScale returns the phone's font-size setting, 1 when the platform reports
// none. A design reads it as `app.textScale`.
func (t *Tree) TextScale() float64 {
	if t == nil || t.textScale <= 0 {
		return 1
	}
	return t.textScale
}

// ReducedMotion reports whether the app asked for reduced motion. The frame
// loop, the effect steps and the decorative painters read it.
func (t *Tree) ReducedMotion() bool { return t != nil && t.reducedMotion }

// SetReducedMotion records the app or platform preference and, when it turns
// on, is what makes the next animation step land on its end state.
func (t *Tree) SetReducedMotion(on bool) {
	if t != nil {
		t.reducedMotion = on
	}
}

// SetTextScale records the system font-size setting.
func (t *Tree) SetTextScale(v float64) {
	if v > 0 {
		t.textScale = v
	}
}

// SystemLanguage returns the desktop's preferred language code ("tr", "en"), or
// "" when the platform does not report one. A design reads it as
// `app.systemLanguage`.
func (t *Tree) SystemLanguage() string { return t.systemLanguage }

// SetSystemLanguage records the desktop's preferred language.
func (t *Tree) SetSystemLanguage(lang string) { t.systemLanguage = lang }

// SetI18n installs the design's translation catalog. A nil bundle is the
// optional case: `t("key")` then renders the key itself.
func (t *Tree) SetI18n(b *i18n.Bundle) { t.i18n = b }

// SetLanguage chooses the language `t(...)` reads first. An empty code follows
// the desktop again, which is the default.
func (t *Tree) SetLanguage(code string) { t.language = code }

// Language reports the active language: the code SetLanguage chose, or the
// desktop's when none was set. `app.language` exposes it to a design.
func (t *Tree) Language() string {
	if t.language != "" {
		return t.language
	}
	return t.systemLanguage
}

// SetFallbackLanguage chooses the language a missing translation falls back to.
// An empty code follows the desktop, which is the default.
func (t *Tree) SetFallbackLanguage(code string) { t.fallbackLanguage = code }

// FallbackLanguage reports the fallback code, defaulting to the desktop's.
func (t *Tree) FallbackLanguage() string {
	if t.fallbackLanguage != "" {
		return t.fallbackLanguage
	}
	return t.systemLanguage
}

// Translate resolves a `t(...)` call: the active language, then the fallback,
// then the key itself. A design without an i18n folder therefore still shows
// the keys it wrote, which is what a developer wants before translating.
func (t *Tree) Translate(key string, args ...any) string {
	if t.i18n == nil {
		return key
	}
	return t.i18n.Translate(t.Language(), t.FallbackLanguage(), key, args...)
}

// TranslatePlural resolves a plural entry for n in the active language, then
// the fallback, then the key itself.
func (t *Tree) TranslatePlural(key string, n float64, args ...any) string {
	if t.i18n == nil {
		return key
	}
	return t.i18n.TranslatePlural(t.Language(), t.FallbackLanguage(), key, n, args...)
}

// TranslateGender resolves a gender-specific entry in the active language,
// then the fallback, then the bare key.
func (t *Tree) TranslateGender(key, gender string, args ...any) string {
	if t.i18n == nil {
		return key
	}
	return t.i18n.TranslateGender(t.Language(), t.FallbackLanguage(), key, gender, args...)
}

// FormatNumber writes v with the active language's separators.
func (t *Tree) FormatNumber(v float64, maxFrac int) string {
	return i18n.FormatNumber(t.Language(), v, maxFrac)
}

// FormatPercent writes a fraction in the active language.
func (t *Tree) FormatPercent(v float64, maxFrac int) string {
	return i18n.FormatPercent(t.Language(), v, maxFrac)
}

// FormatCurrency writes v in code with the active language's separators.
func (t *Tree) FormatCurrency(v float64, code string) string {
	return i18n.FormatCurrency(t.Language(), v, code)
}

// FormatDate writes t in the active language's date style.
func (t *Tree) FormatDate(tm time.Time, style string) string {
	return i18n.FormatDate(t.Language(), tm, style)
}

// OS returns the operating system the app runs on, which is what `app.os`
// exposes to a design: linux, darwin, windows, freebsd.
func (t *Tree) OS() string { return runtime.GOOS }

// SetViewport is the layout entry point; it delegates to the owning tree.
func (b *NodeBase) SetViewport(w, h float64) {
	if b.tree != nil {
		b.tree.SetViewport(w, h)
	}
}

func (b *NodeBase) applyExpressions() {
	for i := range b.exprs {
		spec := &b.exprs[i]
		if b.GoSet(spec.name) {
			// Go wrote this property, so the design no longer owns it: a theme
			// switch or a typed-in text must not be reverted every frame. Hot
			// reload keeps the same rule, and a changed .goi literal reclaims it.
			continue
		}
		if hasPercent(spec.value) {
			continue // ResolveSize needs the parent's content size
		}
		// A colour reference names a scheme role or an app-defined colour, which
		// the colour resolver owns; evaluating it as a value would write zero.
		if r, ok := spec.value.(*syntax.Ref); ok && (r.ID == "theme" || r.ID == "customColor") {
			continue
		}
		src, scope := spec.src, spec.scope
		if src == "" {
			src = nodeSource(b)
		}
		c := evalCtx{tree: b.tree, sc: b.scope, src: src, scopeID: scope}
		if v, ok := c.evalSpec(b, spec, 0); ok {
			b.writeExpr(spec.name, v)
		}
	}
}

// ResolveSize resolves a percentage width or height against the space the
// parent offers. Layout calls it for each child before reading its size; a
// zero axis (auto measurement) leaves the previous value alone.
func (b *NodeBase) ResolveSize(availW, availH float64) {
	for i := range b.exprs {
		spec := &b.exprs[i]
		if !hasPercent(spec.value) {
			if !spec.parentRead {
				continue
			}
			// The parent resolved its own size before placing this node, so
			// re-reading it here keeps a resize in the same pass instead of
			// leaving the child one frame behind.
			c := evalCtx{tree: b.tree, sc: b.scope, src: nodeSource(b), scopeID: nodeScope(b)}
			if v, ok := c.evalSpec(b, spec, 0); ok {
				if f, ok := v.(float64); ok {
					b.writeNumber(spec.name, f)
				} else {
					b.writeExpr(spec.name, v)
				}
			}
			continue
		}
		if spec.name == "size" {
			// `size` writes both axes; a percentage follows the parent's width on
			// one axis and its height on the other.
			axes := [2]struct {
				name  string
				avail float64
			}{{"width", availW}, {"height", availH}}
			if p, ok := spec.value.(*syntax.Percent); ok {
				for _, ax := range axes {
					if ax.avail > 0 {
						b.writeNumber(ax.name, p.Val/100*ax.avail)
					}
				}
				continue
			}
			for _, ax := range axes {
				if ax.avail <= 0 {
					continue
				}
				c := evalCtx{tree: b.tree, sc: b.scope, src: nodeSource(b), scopeID: nodeScope(b)}
				if v, ok := c.evalSpec(b, spec, ax.avail); ok {
					if f, ok := v.(float64); ok {
						b.writeNumber(ax.name, f)
					}
				}
			}
			continue
		}
		var scale float64
		switch spec.name {
		case "width":
			scale = availW
		case "height":
			scale = availH
		case "opacity":
			// A percentage of the 0..1 range, so 50% is 0.5.
			scale = 1
		default:
			continue
		}
		if scale <= 0 {
			continue
		}
		// The common `width: 50%` needs no evaluator or boxed result: resolve
		// it directly and write the number without a syntax literal.
		if p, ok := spec.value.(*syntax.Percent); ok {
			b.writeNumber(spec.name, p.Val/100*scale)
			continue
		}
		c := evalCtx{tree: b.tree, sc: b.scope, src: nodeSource(b), scopeID: nodeScope(b)}
		if v, ok := c.evalSpec(b, spec, scale); ok {
			if f, ok := v.(float64); ok {
				b.writeNumber(spec.name, f)
			}
		}
	}
}

func hasPercent(v syntax.Value) bool {
	switch x := v.(type) {
	case *syntax.Percent:
		return true
	case *syntax.Binary:
		return hasPercent(x.Left) || hasPercent(x.Right)
	case *syntax.Unary:
		return hasPercent(x.X)
	case *syntax.Ternary:
		return hasPercent(x.Cond) || hasPercent(x.Then) || hasPercent(x.Else)
	}
	return false
}

// usesParent reports whether a value reads `parent`, so its result is only
// final once the parent has its own size.
func usesParent(v syntax.Value) bool {
	switch x := v.(type) {
	case *syntax.Ref:
		return x.ID == "parent"
	case *syntax.Binary:
		return usesParent(x.Left) || usesParent(x.Right)
	case *syntax.Unary:
		return usesParent(x.X)
	case *syntax.Ternary:
		return usesParent(x.Cond) || usesParent(x.Then) || usesParent(x.Else)
	case *syntax.Index:
		return usesParent(x.Base) || usesParent(x.Key)
	case *syntax.Call:
		for _, a := range x.Args {
			if usesParent(a) {
				return true
			}
		}
	}
	return false
}

// refKey identifies one expression being evaluated, so a reference cycle stops
// instead of recursing forever.
type refKey struct {
	node *NodeBase
	prop string
}

type evalCtx struct {
	tree *Tree
	// node is the element whose expression is being evaluated, which is where
	// `parent` starts; evalSpec sets it for the duration of one property.
	node *NodeBase
	// sc is the loop scope of the node being evaluated, so `row.title` reads
	// the {#each} item. src and scopeID locate the setup block of the file and
	// fragment instance the expression was written in.
	sc      *scope
	src     string
	scopeID string
	// seen is the chain of references being evaluated, which is what stops a
	// cycle. The chain is shallow, so a slice scan beats a map and the tree
	// lends its scratch buffer: an expression pass allocates nothing.
	seen []refKey
}

func (c *evalCtx) evalSpec(b *NodeBase, spec *exprSpec, percent float64) (any, bool) {
	key := refKey{node: b, prop: spec.name}
	seen := &c.seen
	if c.tree != nil {
		seen = &c.tree.evalSeen
	}
	for _, s := range *seen {
		if s == key {
			return nil, false
		}
	}
	*seen = append(*seen, key)
	prev := c.node
	c.node = b
	v, ok := c.eval(spec.value, percent)
	c.node = prev
	*seen = (*seen)[:len(*seen)-1]
	return v, ok
}

func (c *evalCtx) eval(v syntax.Value, percent float64) (any, bool) {
	switch x := v.(type) {
	case *syntax.Number:
		return x.Val, true
	case *syntax.String:
		return x.Val, true
	case *syntax.Bool:
		return x.Val, true
	case *syntax.Color:
		return x.RGBA, true
	case *syntax.Duration:
		return x.Val, true
	case *syntax.Ident:
		// A bare name is a loop variable when one is in scope, then a setup
		// variable from the same file; otherwise it is the literal word an enum
		// or a string property reads.
		if v, ok := scopeVar(c.sc, x.Val); ok {
			return v, true
		}
		if v, ok := c.tree.setupValue(c.src, c.scopeID, x.Val); ok {
			return v, true
		}
		return x.Val, true
	case *syntax.Percent:
		if percent <= 0 {
			return nil, false
		}
		return x.Val / 100 * percent, true
	case *syntax.Nil:
		return nilValue{}, true
	case *syntax.Unary:
		val, ok := c.eval(x.X, percent)
		if !ok {
			return nil, false
		}
		switch x.Op {
		case "!":
			b, ok := val.(bool)
			return !b, ok
		case "-":
			f, ok := val.(float64)
			return -f, ok
		}
		return nil, false
	case *syntax.Ternary:
		cond, ok := c.eval(x.Cond, percent)
		if !ok {
			return nil, false
		}
		b, ok := cond.(bool)
		if !ok {
			return nil, false
		}
		if b {
			return c.eval(x.Then, percent)
		}
		return c.eval(x.Else, percent)
	case *syntax.Binary:
		return c.evalBinary(x, percent)
	case *syntax.Ref:
		return c.evalRef(x)
	case *syntax.Index:
		return c.evalIndex(x, percent)
	case *syntax.Call:
		if x.Callee != nil {
			if x.Callee.ID == "setup" {
				src, scope := x.CallerSrc, x.CallerScope
				if src == "" {
					src, scope = c.src, c.scopeID
				} else if c.node != nil {
					scope = c.tree.callScope(c.node, scope)
				}
				args := make([]any, len(x.Args))
				for i, a := range x.Args {
					v, ok := c.eval(a, percent)
					if !ok {
						return nil, false
					}
					args[i] = v
				}
				v, found := c.tree.setupCall(src, scope, x.Callee.Prop, args)
				if !found {
					return nil, false
				}
				return v, true
			}
			if x.Callee.ID == "store" && len(x.Callee.Path) == 1 {
				args := make([]any, len(x.Args))
				for i, a := range x.Args {
					v, ok := c.eval(a, percent)
					if !ok {
						return nil, false
					}
					args[i] = v
				}
				v, err := c.tree.CallStoreHandler(x.Callee.Prop+"."+x.Callee.Path[0], args)
				if err != nil {
					c.tree.storeErr(err)
					return nil, false
				}
				if n, ok := normalizeData(v); ok {
					return n, true
				}
				return v, true
			}
			if x.Callee.ID == "router" && schema.RouterStringMethod(x.Callee.Prop) {
				args := make([]any, len(x.Args))
				for i, a := range x.Args {
					v, ok := c.eval(a, percent)
					if !ok {
						return nil, false
					}
					args[i] = v
				}
				return c.tree.CallRouterMethod(x.Callee.Prop, args), true
			}
			return nil, false
		}
		if v, ok := c.evalSetupCall(x, percent); ok {
			return v, true
		}
		return c.evalBuiltin(x, percent)
	case *syntax.List:
		// Each item is an ordinary value, so a list can mix a store field
		// with a literal and a colour role.
		out := make([]any, len(x.Items))
		for i, it := range x.Items {
			v, ok := c.eval(it, percent)
			if !ok {
				return nil, false
			}
			out[i] = v
		}
		return out, true
	}
	return nil, false
}

// evalIndex reads one entry of a list or a string-keyed map. The base is read
// raw, so a map field of a shape keeps its Go type instead of being turned into
// a value the expression engine has no shape for.
func (c *evalCtx) evalIndex(x *syntax.Index, percent float64) (any, bool) {
	base, ok := c.rawValue(x.Base)
	if !ok {
		return nil, false
	}
	key, ok := c.eval(x.Key, percent)
	if !ok {
		return nil, false
	}
	return indexValue(base, key)
}

// indexValue reads key from base. A map key is a string, a list index is a
// number, and a missing entry or an out-of-range index leaves the property at
// its previous value.
func indexValue(base, key any) (any, bool) {
	if base == nil || key == nil {
		return nil, false
	}
	rv := reflect.ValueOf(base)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		s, ok := key.(string)
		if !ok {
			return nil, false
		}
		kv := reflect.New(rv.Type().Key()).Elem()
		kv.SetString(s)
		v := rv.MapIndex(kv)
		if !v.IsValid() {
			return nil, false
		}
		return indexResult(v.Interface())
	case reflect.Slice, reflect.Array:
		f, ok := key.(float64)
		if !ok {
			return nil, false
		}
		i := int(f)
		if i < 0 || i >= rv.Len() {
			return nil, false
		}
		return indexResult(rv.Index(i).Interface())
	}
	return nil, false
}

// indexResult turns one entry into an expression value. A nested map or struct
// stays raw so a second index or a field can read it.
func indexResult(v any) (any, bool) {
	if n, ok := normalizeData(v); ok {
		return n, true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.IsValid() && (rv.Kind() == reflect.Map || rv.Kind() == reflect.Struct) {
		return v, true
	}
	return nil, false
}

func (c *evalCtx) evalBinary(x *syntax.Binary, percent float64) (any, bool) {
	left, ok := c.eval(x.Left, percent)
	if !ok {
		return nil, false
	}
	if x.Op == "&&" || x.Op == "||" {
		lb, ok := left.(bool)
		if !ok {
			return nil, false
		}
		// Short-circuit: the right side may divide by zero or read a prop that
		// only makes sense when the guard holds.
		if x.Op == "&&" && !lb {
			return false, true
		}
		if x.Op == "||" && lb {
			return true, true
		}
		right, ok := c.eval(x.Right, percent)
		if !ok {
			return nil, false
		}
		rb, ok := right.(bool)
		return rb, ok
	}
	right, ok := c.eval(x.Right, percent)
	if !ok {
		return nil, false
	}
	switch x.Op {
	case "==":
		return valuesEqual(left, right), true
	case "!=":
		return !valuesEqual(left, right), true
	case "<", "<=", ">", ">=":
		return compareValues(x.Op, left, right)
	case "+":
		// Two numbers add; anything else concatenates, so `"n: " + 3` and
		// `1 + 2` both mean what a reader expects.
		if _, ok := left.(float64); ok {
			if _, ok := right.(float64); ok {
				return arith(x.Op, left, right)
			}
		}
		a, aok := formatValue(left)
		b, bok := formatValue(right)
		if !aok || !bok {
			return nil, false
		}
		return a + b, true
	case "-", "*", "/", "%":
		return arith(x.Op, left, right)
	}
	return nil, false
}

// evalBuiltin runs a Go builtin call. The pure ones are available in a design;
// the ones that allocate, mutate or touch the process (append, make, new, copy,
// delete, clear, close, panic, print, println, recover, complex, real, imag)
// have no meaning in a value that is re-read every frame.
// evalSetupCall resolves a bare function name against the file's setup scope.
// found is false for a builtin, which the caller then tries.
func (c *evalCtx) evalSetupCall(call *syntax.Call, percent float64) (any, bool) {
	if c.tree == nil || c.src == "" {
		return nil, false
	}
	if !c.tree.setupHasFunc(c.src, c.scopeID, call.Name) {
		return nil, false
	}
	args := make([]any, len(call.Args))
	for i, a := range call.Args {
		v, ok := c.eval(a, percent)
		if !ok {
			return nil, true
		}
		args[i] = v
	}
	return c.tree.setupCall(c.src, c.scopeID, call.Name, args)
}

func (c *evalCtx) evalBuiltin(call *syntax.Call, percent float64) (any, bool) {
	switch call.Name {
	case "formatf":
		return c.evalFormatf(call, percent)
	case "t":
		return c.evalTranslate(call, percent)
	case "tn":
		return c.evalTranslatePlural(call, percent)
	case "tg":
		return c.evalTranslateGender(call, percent)
	case "formatNumber":
		return c.evalFormatNumber(call, percent, false)
	case "formatPercent":
		return c.evalFormatNumber(call, percent, true)
	case "formatCurrency":
		return c.evalFormatCurrency(call, percent)
	case "formatDate":
		return c.evalFormatDate(call, percent)
	case "len", "cap":
		return c.evalLenCall(call)
	case "min", "max":
		return c.evalMinMax(call, percent)
	}
	return nil, false
}

// evalFormatf formats its arguments with Go's fmt verbs.
func (c *evalCtx) evalFormatf(call *syntax.Call, percent float64) (any, bool) {
	if len(call.Args) == 0 {
		return "", true
	}
	format, ok := c.eval(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	pattern, ok := format.(string)
	if !ok {
		return nil, false
	}
	verbs := integerVerbs(pattern)
	args := make([]any, 0, len(call.Args)-1)
	for i, a := range call.Args[1:] {
		v, ok := c.eval(a, percent)
		if !ok {
			return nil, false
		}
		// A design number is a float64; `%d` expects an integer, so the verb
		// decides the Go type it is handed.
		if i < len(verbs) && verbs[i] {
			if f, ok := v.(float64); ok {
				v = int64(f)
			}
		}
		args = append(args, formatArg(v))
	}
	return fmt.Sprintf(pattern, args...), true
}

// evalTranslate runs `t("key", args…)`: the first argument is the dotted key,
// the rest fill the entry's format verbs the way formatf fills its own.
func (c *evalCtx) evalTranslate(call *syntax.Call, percent float64) (any, bool) {
	if len(call.Args) == 0 || c.tree == nil {
		return "", true
	}
	key, ok := c.eval(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	name, ok := key.(string)
	if !ok {
		return nil, false
	}
	if len(call.Args) == 1 {
		return c.tree.Translate(name), true
	}
	pattern := name
	if s, ok := c.tree.i18n.Lookup(c.tree.Language(), c.tree.FallbackLanguage(), name); ok {
		pattern = s
	}
	verbs := integerVerbs(pattern)
	args := make([]any, 0, len(call.Args)-1)
	for i, a := range call.Args[1:] {
		v, ok := c.eval(a, percent)
		if !ok {
			return nil, false
		}
		if i < len(verbs) && verbs[i] {
			if f, ok := v.(float64); ok {
				v = int64(f)
			}
		}
		args = append(args, formatArg(v))
	}
	return c.tree.Translate(name, args...), true
}

// evalTranslatePlural runs `tn("key", count, args…)`: the count chooses the
// plural category, and the remaining arguments fill the chosen pattern.
func (c *evalCtx) evalTranslatePlural(call *syntax.Call, percent float64) (any, bool) {
	if len(call.Args) < 2 || c.tree == nil {
		return "", true
	}
	name, ok := c.evalString(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	n, ok := c.evalNumber(call.Args[1], percent)
	if !ok {
		return nil, false
	}
	pattern := name
	if s, ok := c.tree.i18n.LookupPlural(c.tree.Language(), c.tree.FallbackLanguage(), name, n); ok {
		pattern = s
	}
	args, ok := c.evalFormatArgs(call, 2, pattern, percent)
	if !ok {
		return nil, false
	}
	return c.tree.TranslatePlural(name, n, args...), true
}

// evalTranslateGender runs `tg("key", gender, args…)`.
func (c *evalCtx) evalTranslateGender(call *syntax.Call, percent float64) (any, bool) {
	if len(call.Args) < 2 || c.tree == nil {
		return "", true
	}
	name, ok := c.evalString(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	gender, ok := c.evalString(call.Args[1], percent)
	if !ok {
		return nil, false
	}
	pattern := name
	if s, ok := c.tree.i18n.LookupGender(c.tree.Language(), c.tree.FallbackLanguage(), name, gender); ok {
		pattern = s
	}
	args, ok := c.evalFormatArgs(call, 2, pattern, percent)
	if !ok {
		return nil, false
	}
	return c.tree.TranslateGender(name, gender, args...), true
}

// evalFormatArgs evaluates the arguments from start and turns a design float
// into an integer where the resolved pattern asks for one.
func (c *evalCtx) evalFormatArgs(call *syntax.Call, start int, pattern string, percent float64) ([]any, bool) {
	verbs := integerVerbs(pattern)
	args := make([]any, 0, len(call.Args)-start)
	for i, a := range call.Args[start:] {
		v, ok := c.eval(a, percent)
		if !ok {
			return nil, false
		}
		if i < len(verbs) && verbs[i] {
			if f, ok := v.(float64); ok {
				v = int64(f)
			}
		}
		args = append(args, formatArg(v))
	}
	return args, true
}

// evalFormatNumber runs formatNumber or formatPercent with an optional
// maximum fraction digits argument. -1 keeps the value's own precision.
func (c *evalCtx) evalFormatNumber(call *syntax.Call, percent float64, asPercent bool) (any, bool) {
	if len(call.Args) < 1 || c.tree == nil {
		return "", true
	}
	v, ok := c.evalNumber(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	max := -1
	if len(call.Args) > 1 {
		n, ok := c.evalNumber(call.Args[1], percent)
		if !ok {
			return nil, false
		}
		max = int(n)
	}
	if asPercent {
		return c.tree.FormatPercent(v, max), true
	}
	return c.tree.FormatNumber(v, max), true
}

func (c *evalCtx) evalFormatCurrency(call *syntax.Call, percent float64) (any, bool) {
	if len(call.Args) < 2 || c.tree == nil {
		return "", true
	}
	v, ok := c.evalNumber(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	code, ok := c.evalString(call.Args[1], percent)
	if !ok {
		return nil, false
	}
	return c.tree.FormatCurrency(v, code), true
}

func (c *evalCtx) evalFormatDate(call *syntax.Call, percent float64) (any, bool) {
	if len(call.Args) < 1 || c.tree == nil {
		return "", true
	}
	v, ok := c.eval(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	tm, ok := dateValue(v)
	if !ok {
		// A string the parser does not recognise stays visible instead of
		// blanking the property.
		if s, isString := v.(string); isString {
			return s, true
		}
		return "", false
	}
	style := "medium"
	if len(call.Args) > 1 {
		s, ok := c.evalString(call.Args[1], percent)
		if !ok {
			return nil, false
		}
		style = s
	}
	return c.tree.FormatDate(tm, style), true
}

func (c *evalCtx) evalString(v syntax.Value, percent float64) (string, bool) {
	x, ok := c.eval(v, percent)
	if !ok {
		return "", false
	}
	s, ok := x.(string)
	return s, ok
}

func (c *evalCtx) evalNumber(v syntax.Value, percent float64) (float64, bool) {
	x, ok := c.eval(v, percent)
	if !ok {
		return 0, false
	}
	return numericValue(x)
}

// numericValue accepts every number a store or expression can hold.
func numericValue(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	}
	return 0, false
}

// dateValue reads a date from an ISO/RFC string or a Unix timestamp.
func dateValue(v any) (time.Time, bool) {
	if s, ok := v.(string); ok {
		return i18n.ParseDate(s)
	}
	if n, ok := numericValue(v); ok {
		return i18n.DateFromUnix(n), true
	}
	return time.Time{}, false
}

// evalLenCall is len and cap. A design list is not a value anywhere else, so the
// argument is read raw: a store field, a props value or a loop variable.
func (c *evalCtx) evalLenCall(call *syntax.Call) (any, bool) {
	if len(call.Args) != 1 {
		return nil, false
	}
	v, ok := c.rawValue(call.Args[0])
	if !ok {
		return nil, false
	}
	switch x := v.(type) {
	case string:
		return float64(len([]rune(x))), true
	case []any:
		return float64(len(x)), true
	case map[string]any:
		return float64(len(x)), true
	}
	// Anything else is a single value: a scalar has no length, but a design
	// asking for one is more likely to mean its text.
	if items, isList := sliceItems(v); isList {
		return float64(len(items)), true
	}
	if m, isMap := mapItems(v); isMap {
		return float64(len(m)), true
	}
	if s, ok := formatValue(v); ok {
		return float64(len([]rune(s))), true
	}
	return nil, false
}

// evalMinMax is min and max, over numbers or strings as in Go.
func (c *evalCtx) evalMinMax(call *syntax.Call, percent float64) (any, bool) {
	if len(call.Args) == 0 {
		return nil, false
	}
	best, ok := c.eval(call.Args[0], percent)
	if !ok {
		return nil, false
	}
	for _, a := range call.Args[1:] {
		v, ok := c.eval(a, percent)
		if !ok {
			return nil, false
		}
		less, ok := lessValue(v, best)
		if !ok {
			return nil, false
		}
		if (call.Name == "min") == less {
			best = v
		}
	}
	switch best.(type) {
	case float64, string:
		return best, true
	}
	return nil, false
}

// lessValue reports whether a sorts before b: numbers compare numerically,
// strings lexically.
func lessValue(a, b any) (bool, bool) {
	if x, ok := a.(float64); ok {
		y, ok := b.(float64)
		return x < y, ok
	}
	if x, ok := a.(string); ok {
		y, ok := b.(string)
		return x < y, ok
	}
	return false, false
}

// rawValue evaluates a value without turning a list into "not a value", so len
// and cap can count one.
func (c *evalCtx) rawValue(v syntax.Value) (any, bool) {
	ref, ok := v.(*syntax.Ref)
	if !ok {
		return c.eval(v, 0)
	}
	switch ref.ID {
	case "store":
		if c.tree == nil || len(ref.Path) == 0 {
			return nil, false
		}
		src := ref.Src
		if src == "" {
			src = c.src
		}
		if c.tree.storeFor(ref.Prop, src) == nil {
			return nil, false
		}
		if got, ok := c.tree.vars[ref.Prop+"."+ref.Path[0]]; ok {
			return rawPath(got, ref.Path[1:])
		}
		return nil, false
	case "props":
		return nil, false // props are substituted before the tree is built
	}
	if c.sc != nil {
		if got, ok := scopeValueAll(c.sc, ref.ID, ref.Prop); ok {
			return rawPath(got, ref.Path)
		}
	}
	return c.eval(v, 0)
}

// integerVerbs reports, for each verb in a format string, whether it expects an
// integer, so a design number can be converted before it reaches fmt.
func integerVerbs(pattern string) []bool {
	var out []bool
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '%' {
			continue
		}
		i++
		for i < len(pattern) && strings.ContainsRune("+-# 0.123456789", rune(pattern[i])) {
			i++
		}
		if i >= len(pattern) {
			break
		}
		switch pattern[i] {
		case '%':
			continue
		case 'd', 'b', 'o', 'O', 'x', 'X', 'c', 'U':
			out = append(out, true)
		default:
			out = append(out, false)
		}
	}
	return out
}

// formatArg turns a design value into something fmt can print: a color becomes
// #rrggbb, everything else keeps its own type.
func formatArg(v any) any {
	if c, ok := v.(uint32); ok {
		return fmt.Sprintf("#%06x", c>>8)
	}
	return v
}

// formatValue renders one value as text: what a string property and a `+`
// concatenation both show.
func formatValue(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	case uint32:
		return fmt.Sprintf("#%06x", x>>8), true
	}
	return "", false
}

func valuesEqual(a, b any) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case uint32:
		y, ok := b.(uint32)
		return ok && x == y
	}
	return false
}

func compareValues(op string, a, b any) (any, bool) {
	if x, ok := a.(string); ok {
		y, ok := b.(string)
		if !ok {
			return nil, false
		}
		switch op {
		case "<":
			return x < y, true
		case "<=":
			return x <= y, true
		case ">":
			return x > y, true
		default:
			return x >= y, true
		}
	}
	x, ok := a.(float64)
	if !ok {
		return nil, false
	}
	y, ok := b.(float64)
	if !ok {
		return nil, false
	}
	switch op {
	case "<":
		return x < y, true
	case "<=":
		return x <= y, true
	case ">":
		return x > y, true
	default:
		return x >= y, true
	}
}

func arith(op string, a, b any) (any, bool) {
	x, ok := a.(float64)
	if !ok {
		return nil, false
	}
	y, ok := b.(float64)
	if !ok {
		return nil, false
	}
	switch op {
	case "+":
		return x + y, true
	case "-":
		return x - y, true
	case "*":
		return x * y, true
	case "/":
		if y == 0 {
			return nil, false
		}
		return x / y, true
	case "%":
		if y == 0 {
			return nil, false
		}
		return math.Mod(x, y), true
	}
	return nil, false
}

func (c *evalCtx) evalRef(r *syntax.Ref) (any, bool) {
	if c.tree == nil {
		return nil, false
	}
	// Two reserved namespaces: the app's theme and the window's size.
	switch r.ID {
	case "theme":
		// A role name, resolved by the theme pass, so a conditional that picks
		// `theme.primary` keeps following the scheme.
		return colorRef{ns: "theme", role: r.Prop}, true
	case "customColor":
		return colorRef{ns: "custom", role: r.Prop}, true
	case "app":
		switch r.Prop {
		case "theme":
			return c.tree.Root.Theme.Get(), true
		case "mode":
			// The name, not the type: an enum or a color role can read it, the
			// same way `app.theme` feeds a string property.
			return c.tree.Mode().String(), true
		case "systemMode":
			return c.tree.SystemMode().String(), true
		case "systemLanguage":
			return c.tree.SystemLanguage(), true
		case "language":
			return c.tree.Language(), true
		case "dark":
			return c.tree.Dark(), true
		case "os":
			return c.tree.OS(), true
		case "statusBarHeight":
			_, top, _, _ := c.tree.Root.Insets()
			return top, true
		case "navigationBarHeight":
			_, _, _, bottom := c.tree.Root.Insets()
			return bottom, true
		case "safeAreaLeft":
			left, _, _, _ := c.tree.Root.Insets()
			return left, true
		case "safeAreaRight":
			_, _, right, _ := c.tree.Root.Insets()
			return right, true
		case "keyboardHeight":
			return c.tree.Root.Keyboard(), true
		case "textScale":
			return c.tree.TextScale(), true
		case "reduceMotion":
			return c.tree.ReducedMotion(), true
		}
		return nil, false
	case "window":
		root := c.tree.Root
		if root == nil {
			return nil, false
		}
		switch r.Prop {
		case "width":
			return c.tree.viewW, true
		case "height":
			return c.tree.viewH, true
		case "minimized":
			if min, _, _, known := root.PlatformState(); known {
				return min, true
			}
			return root.Minimized.Get(), true
		case "minimizable":
			return root.Minimizable.Get(), true
		case "maximized":
			if _, max, _, known := root.PlatformState(); known {
				return max, true
			}
			return root.Maximized.Get(), true
		case "maximizable":
			return root.Maximizable.Get(), true
		case "resizable":
			// Either spelling can turn resizing off.
			return root.Resizable.Get() && !root.DisableResize.Get(), true
		case "fullscreen":
			if _, _, full, known := root.PlatformState(); known {
				return full, true
			}
			return root.Fullscreen.Get(), true
		}
		return nil, false
	}
	// A loop variable and the `data` block are values, not nodes.
	if c.sc != nil {
		if v, ok := scopeValue(c.sc, r.ID, r.Prop); ok {
			return dataPath(v, r.Path)
		}
	}
	if r.ID == "store" {
		src := r.Src
		if src == "" {
			src = c.src
		}
		if len(r.Path) == 0 || c.tree.storeFor(r.Prop, src) == nil {
			return nil, false
		}
		v, ok := c.tree.vars[r.Prop+"."+r.Path[0]]
		if !ok {
			return nil, false
		}
		if len(r.Path) > 1 {
			return dataPath(v, r.Path[1:])
		}
		if _, ok := sliceItems(v); ok {
			return v, true
		}
		if _, ok := mapItems(v); ok {
			return v, true
		}
		return normalizeData(v)
	}
	if v, ok := c.tree.setupValue(c.src, c.scopeID, r.ID); ok {
		if v, ok := dataValue(v, r.Prop); ok {
			return dataPath(v, r.Path)
		}
	}
	// A node reference reads one property after any `parent` steps:
	// `card.width`, `parent.width`, `parent.parent.width`, `card.parent.width`.
	if v, ok := c.stateRef(r); ok {
		return v, true
	}
	b, prop, ok := c.nodeRef(r)
	if !ok {
		return nil, false
	}
	// An inherited property that nobody wrote has no value: reading it yields
	// nil, so `marginRight: parent.marginRight` clears the child's side too.
	if schema.InheritedProp(prop) && !b.PropWritten(prop) {
		return nilValue{}, true
	}
	if spec, ok := b.exprSpecFor(prop); ok {
		if hasPercent(spec.value) {
			if r.ID != "parent" {
				// A percentage of another parent is not resolved yet, which the
				// validator rejects; be defensive if a stale tree slips through.
				return nil, false
			}
			// The parent resolved its percentage when it was laid out, so its
			// written value is what a child reads.
			return b.PropValue(prop)
		}
		return c.evalSpec(b, &spec, 0)
	}
	return b.PropValue(prop)
}

// stateRef resolves `parent.state.hover` or `card.state.focus`: the value of a
// state modifier key on the element the base names.
func (c *evalCtx) stateRef(r *syntax.Ref) (bool, bool) {
	steps := make([]string, 0, len(r.Path)+2)
	steps = append(steps, r.ID, r.Prop)
	steps = append(steps, r.Path...)
	if len(steps) < 3 || steps[len(steps)-2] != "state" {
		return false, false
	}
	key := steps[len(steps)-1]
	if !schema.StateValueName(key) {
		return false, false
	}
	base := steps[:len(steps)-2]
	var b *NodeBase
	if r.ID == "parent" {
		if c.node == nil {
			return false, false
		}
		b = c.node.parent
	} else {
		n, ok := c.tree.ByID(r.ID)
		if !ok {
			return false, false
		}
		b = n.Base()
	}
	for _, step := range base[1:] {
		if step != "parent" || b == nil {
			return false, false
		}
		b = b.parent
	}
	if b == nil {
		return false, false
	}
	return b.stateOn(key), true
}

// nodeRef resolves a reference that reads a node property and follows the
// `parent` steps written before it. An id starts at the element it names; the
// reserved `parent` starts at the element whose expression this is, so a child
// can read the box it lives in.
func (c *evalCtx) nodeRef(r *syntax.Ref) (*NodeBase, string, bool) {
	if c.tree == nil {
		return nil, "", false
	}
	if r.ID == "parent" {
		if c.node == nil || c.node.parent == nil {
			return nil, "", false
		}
		b := c.node.parent
		if len(r.Path) == 0 {
			return b, r.Prop, true
		}
		// The property is the last name; everything before it is a step up.
		if r.Prop != "parent" {
			return nil, "", false
		}
		b = b.parent
		if b == nil {
			return nil, "", false
		}
		for _, step := range r.Path[:len(r.Path)-1] {
			if step != "parent" {
				return nil, "", false
			}
			b = b.parent
			if b == nil {
				return nil, "", false
			}
		}
		return b, r.Path[len(r.Path)-1], true
	}
	n, ok := c.tree.ByID(r.ID)
	if !ok {
		return nil, "", false
	}
	b := n.Base()
	if len(r.Path) == 0 {
		return b, r.Prop, true
	}
	for i := range r.Path {
		step := r.Prop
		if i > 0 {
			step = r.Path[i-1]
		}
		if step != "parent" {
			return nil, "", false
		}
		b = b.parent
		if b == nil {
			return nil, "", false
		}
	}
	return b, r.Path[len(r.Path)-1], true
}
