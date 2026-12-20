// Package text shapes, measures and rasterizes text. It owns the glyph atlas
// and the font faces, and is the only place that knows about HarfBuzz-quality
// shaping (through go-text/typesetting).
//
// Rasterization is a small scanline fill of the glyph outline with 4x vertical
// supersampling, cached in an 8-bit coverage atlas. That is enough for UI text
// at 1x and 2x; SDF would only help for heavy scaling.
package text

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"sync"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// Face is a font at one pixel size, ready to shape and rasterize.
type Face struct {
	font   *font.Face
	tag    uint16 // font identity, so atlas keys never collide across fonts
	size   float64
	upem   float32
	italic bool
	// shaper is per-Face so the harfbuzz buffer is reused; shaping is not
	// goroutine-safe, and all text work happens on the UI goroutine.
	shaper shaping.HarfbuzzShaper
	// adv caches the advance of a run. Layout wraps text by measuring growing
	// prefixes, so without this every frame re-shapes the same strings and a
	// full relayout costs milliseconds.
	adv      map[string]float64
	advOrder []string
	advNext  int
	// runs caches ShapeRuns, which is what layout, repaint and the renderer all
	// ask for every text op. Without it every frame re-shapes every visible line.
	runs      map[string][]ShapedRun
	runsOrder []string
	runsNext  int
	// carets caches shaped cluster maps per line string.
	carets      map[string]*ShapedCaretMap
	caretsOrder []string
	caretsNext  int
	// emoji marks a colour-emoji face, whose glyphs are bitmaps rather than
	// outlines; lib is the library that owns the fallback chain.
	emoji bool
	lib   *Library
}

// maxShapedRuns bounds a cache. A page has far fewer distinct runs than this;
// past the bound the oldest entry goes so the working set stays cached instead
// of the whole map being dropped.
const maxShapedRuns = 512

// maxAdvEntries bounds the advance cache, which holds only a string and a
// float, so it can be larger than the shaping cache.
const maxAdvEntries = 2048

// maxFaces bounds the per-size faces one library keeps. A zoom or a font-size
// animation can visit many sizes; the oldest face (with its shaping caches) is
// evicted instead of growing without limit.
const maxFaces = 128

// cachePut inserts key in m and evicts the oldest key once the map is full, so
// a working set larger than the cache keeps its recent entries.
func cachePut[V any](m map[string]V, order *[]string, next *int, key string, val V, max int) map[string]V {
	if m == nil {
		m = make(map[string]V)
		*order = (*order)[:0]
		*next = 0
	}
	if len(m) >= max {
		if len(*order) < max {
			*order = append(*order, key)
		} else {
			delete(m, (*order)[*next])
			(*order)[*next] = key
			*next = (*next + 1) % max
		}
	} else if len(*order) < max {
		*order = append(*order, key)
	}
	m[key] = val
	return m
}

// Library holds the registered fonts and the glyph atlas. Create one per app.
type Library struct {
	mu    sync.Mutex
	fonts map[Weight]*font.Face
	// families holds the app's own fonts, keyed by the name a design writes in
	// `fontFamily`. One file serves every weight; familyTag is the atlas tag it
	// was given, so its glyphs cannot collide with Roboto's.
	families  map[string]familyFace
	familyTag uint16
	icon      *font.Face
	// iconFilled is the same family with the FILL axis at 1, the face
	// `filledIcon: true` draws with.
	iconFilled *font.Face
	// emoji is Noto Color Emoji, the face a rune Roboto has no glyph for falls
	// back to; emojiCache holds its decoded bitmaps per size and glyph.
	emoji      *font.Face
	emojiCache map[emojiKey]*emojiGlyph
	emojiOnce  sync.Once
	emojiErr   error
	faces      map[faceKey]*Face
	faceOrder  []faceKey
	faceNext   int
	atlas      *Atlas
	// front is a small direct-mapped cache in front of faces. A page uses a
	// handful of sizes and asks for each of them hundreds of times per pass, and
	// it alternates between them (12, 14, 16, 22), so remembering only the last
	// one missed most of the time. Four slots keyed by the size absorb that
	// pattern without a map lookup or a hash.
	front [4]faceSlot

	// resolveMu guards the fallback lookup for a family that is not registered:
	// the callback may read files and register faces, so it runs outside the
	// library lock. attempted remembers names the callback could not find, so a
	// miss is not retried on every run.
	resolveMu sync.Mutex
	resolve   func(string)
	attempted map[string]bool
}

type faceKey struct {
	weight Weight
	size   int // 1/4 pixels, so 12.5 and 12.75 do not collide
	icon   bool
	filled bool // the filled Material Symbols instance
	italic bool
	emoji  bool
	// family is the registered name, so two families at one size get their own
	// face and atlas tag.
	family string
}

// familyFace is one registered family. face is the fallback for a family with
// one file; variants holds the per-weight and per-style files that a
// fontFamily plus fontWeight/fontStyle selects.
type familyFace struct {
	face     *font.Face
	tag      uint16
	variants map[familyVariant]familyVariantFace
}

type familyVariant struct {
	weight Weight
	italic bool
}

type familyVariantFace struct {
	face   *font.Face
	tag    uint16
	italic bool // the file itself is italic, so it is not slanted again
}

// pick chooses the exact variant, then the nearest weight in the requested
// style, then the nearest upright face. The caller adds the synthetic slant
// when an upright file answers an italic request.
func (f familyFace) pick(weight Weight, italic bool) (familyVariantFace, bool) {
	if v, ok := f.variants[familyVariant{weight: weight, italic: italic}]; ok {
		return v, true
	}
	best := familyVariantFace{}
	bestDiff := Weight(1 << 30)
	for v, face := range f.variants {
		if v.italic != italic {
			continue
		}
		diff := v.weight - weight
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			best, bestDiff = face, diff
		}
	}
	if best.face != nil {
		return best, true
	}
	if italic {
		// No italic file: use the upright one at the nearest weight and let the
		// rasterizer slant it.
		if v, ok := f.variants[familyVariant{weight: weight}]; ok {
			return v, true
		}
		for v, face := range f.variants {
			if v.italic {
				continue
			}
			diff := v.weight - weight
			if diff < 0 {
				diff = -diff
			}
			if diff < bestDiff {
				best, bestDiff = face, diff
			}
		}
		if best.face != nil {
			return best, true
		}
	}
	if f.face != nil {
		return familyVariantFace{face: f.face, tag: f.tag}, true
	}
	return familyVariantFace{}, false
}

// faceSlot is one entry of the direct-mapped face cache.
type faceSlot struct {
	key faceKey
	f   *Face
}

// NewLibrary returns a library whose embedded fonts are parsed on first use.
// Parsing all of them up front cost ~54ms and ~85k allocations before the first
// frame; a design usually touches only a few weights and never the terminal
// face unless it draws one.
func NewLibrary() *Library {
	return &Library{
		fonts:     map[Weight]*font.Face{},
		families:  map[string]familyFace{},
		familyTag: 16, // 0..15 are the built-in weights and the icon font
		faces:     map[faceKey]*Face{},
		// A small window fits in 1024² with room to spare, and the atlas grows
		// when a page needs more. Starting at the maximum spent 4MB on every
		// app, most of it never touched.
		atlas: NewAtlas(1024, 1024),
	}
}

// weightLocked parses an embedded Roboto weight on first use. The caller holds
// l.mu.
func (l *Library) weightLocked(w Weight) *font.Face {
	if f := l.fonts[w]; f != nil {
		return f
	}
	var data []byte
	switch w {
	case WeightLight:
		data = robotoLight
	case WeightRegular:
		data = robotoRegular
	case WeightMedium:
		data = robotoMedium
	case WeightBold:
		data = robotoBold
	case WeightBlack:
		data = robotoBlack
	default:
		return nil
	}
	if len(data) == 0 {
		return nil
	}
	f, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	l.fonts[w] = f
	return f
}

// iconLocked parses Material Symbols (outlined or filled) on first use.
func (l *Library) iconLocked(filled bool) *font.Face {
	if filled {
		if l.iconFilled != nil {
			return l.iconFilled
		}
		if f, err := font.ParseTTF(bytes.NewReader(materialSymbolsFilled)); err == nil {
			l.iconFilled = f
		}
		return l.iconFilled
	}
	if l.icon != nil {
		return l.icon
	}
	if f, err := font.ParseTTF(bytes.NewReader(materialSymbols)); err == nil {
		l.icon = f
	}
	return l.icon
}

// ensureRobotoMonoLocked adds the built-in monospace family on first use.
func (l *Library) ensureRobotoMonoLocked() {
	if _, ok := l.families["Roboto Mono"]; ok || len(robotoMono) == 0 {
		return
	}
	if f, err := font.ParseTTF(bytes.NewReader(robotoMono)); err == nil {
		l.families["Roboto Mono"] = familyFace{face: f, tag: l.familyTag}
		l.familyTag += 2
	}
}

// ensureEmoji parses the embedded colour font once. A failure is not fatal:
// text falls back to the monochrome glyphs of the regular face.
func (l *Library) ensureEmoji() {
	l.emojiOnce.Do(func() {
		if err := l.loadEmoji(notoEmoji); err != nil {
			l.emojiErr = err
		}
	})
}

// HasFont reports whether Roboto can be parsed.
func (l *Library) HasFont() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.weightLocked(WeightRegular) != nil
}

// HasIcons reports whether Material Symbols can be parsed.
func (l *Library) HasIcons() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.iconLocked(false) != nil
}

// RegisterFont adds a font at a weight, replacing the embedded one.
func (l *Library) RegisterFont(weight Weight, data []byte) error {
	f, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("text: parse font: %w", err)
	}
	l.mu.Lock()
	l.fonts[weight] = f
	for k, face := range l.faces {
		if k.family == "" && k.weight == weight && !k.icon && !k.filled && !k.italic && !k.emoji {
			l.atlas.InvalidateFont(face.Tag())
			delete(l.faces, k)
		}
	}
	l.front = [4]faceSlot{}
	l.mu.Unlock()
	return nil
}

// RegisterFamily adds an app font under name, which is what a design's
// `fontFamily` writes. The file serves every weight: a single face cannot vary
// its weight, and a heavier one falls back to the same outlines.
func (l *Library) RegisterFamily(name string, data []byte) error {
	if name == "" {
		return errors.New("text: a family needs a name")
	}
	f, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("text: parse font %q: %w", name, err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fam := l.families[name]
	if fam.tag == 0 {
		if l.familyTag >= 254 {
			return errors.New("text: too many font families")
		}
		fam.tag = l.familyTag
		l.familyTag += 2 // the odd tag is the slanted copy
	}
	// A single face replaces the per-weight files: LoadFont called after
	// LoadFontFamily (or after a system family was picked up) is the app's
	// final word, not a face that the old variants shadow.
	fam.variants = nil
	fam.face = f
	l.families[name] = fam
	l.dropFamilyLocked(name)
	return nil
}

// RegisterFamilyFace adds one weight/style file to a family. A family can hold
// several files; a design still names only the family and picks the file with
// fontWeight and fontStyle.
func (l *Library) RegisterFamilyFace(name string, weight Weight, italic bool, data []byte) error {
	f, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("text: parse font %q: %w", name, err)
	}
	return l.registerFamilyFace(name, weight, italic, f)
}

// RegisterFamilyFaceAt is RegisterFamilyFace for one face of a font collection.
// index selects the face; a single-font file has one face at index 0.
func (l *Library) RegisterFamilyFaceAt(name string, weight Weight, italic bool, data []byte, index int) error {
	faces, err := font.ParseTTC(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("text: parse font %q: %w", name, err)
	}
	if index < 0 || index >= len(faces) {
		return fmt.Errorf("text: font %q has no face %d", name, index)
	}
	return l.registerFamilyFace(name, weight, italic, faces[index])
}

func (l *Library) registerFamilyFace(name string, weight Weight, italic bool, f *font.Face) error {
	if name == "" {
		return errors.New("text: a family needs a name")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fam := l.families[name]
	if fam.variants == nil {
		fam.variants = map[familyVariant]familyVariantFace{}
	}
	key := familyVariant{weight: weight, italic: italic}
	if vf, ok := fam.variants[key]; ok {
		vf.face = f
		fam.variants[key] = vf
	} else {
		if l.familyTag >= 254 {
			return errors.New("text: too many font faces")
		}
		fam.variants[key] = familyVariantFace{face: f, tag: l.familyTag, italic: italic}
		l.familyTag += 2
	}
	l.families[name] = fam
	l.dropFamilyLocked(name)
	return nil
}

// RegisterVariableFamily registers one variable font under a family and builds a
// face for every 100-step weight. The design still uses fontWeight to pick the
// weight; wght is supplied here, while axes pins the other axes (for example
// wdth or opsz). Italic requests slant the upright face, since the ital/slnt
// axis is not driven separately.
func (l *Library) RegisterVariableFamily(name string, data []byte, axes map[string]float64) error {
	parsed, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("text: variable font %q: parse: %w", name, err)
	}
	vars, err := variableSetupFace(parsed, axes)
	if err != nil {
		return fmt.Errorf("text: variable font %q: %w", name, err)
	}
	return l.registerVariableFamily(name, parsed, vars)
}

// RegisterVariableFamilyAt is RegisterVariableFamily for one face of a font
// collection.
func (l *Library) RegisterVariableFamilyAt(name string, data []byte, index int, axes map[string]float64) error {
	faces, err := font.ParseTTC(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("text: variable font %q: parse: %w", name, err)
	}
	if index < 0 || index >= len(faces) {
		return fmt.Errorf("text: font %q has no face %d", name, index)
	}
	parsed := faces[index]
	vars, err := variableSetupFace(parsed, axes)
	if err != nil {
		return fmt.Errorf("text: variable font %q: %w", name, err)
	}
	return l.registerVariableFamily(name, parsed, vars)
}

func (l *Library) registerVariableFamily(name string, parsed *font.Face, vars []font.Variation) error {
	if name == "" {
		return errors.New("text: a family needs a name")
	}
	// The file's own style decides which slot it fills: the italic file of a
	// family registers the italic variants, so fontStyle: italic uses its
	// outlines instead of slanting the upright file a second time.
	italic := parsed.Describe().Aspect.Style == font.StyleItalic
	l.mu.Lock()
	defer l.mu.Unlock()
	fam := l.families[name]
	if fam.variants == nil {
		fam.variants = map[familyVariant]familyVariantFace{}
	}
	for weight := 100; weight <= 900; weight += 100 {
		face := font.NewFace(parsed.Font)
		face.SetVariations(append(vars, font.Variation{Tag: weightTag, Value: float32(weight)}))
		key := familyVariant{weight: Weight(weight), italic: italic}
		if vf, ok := fam.variants[key]; ok {
			vf.face = face
			fam.variants[key] = vf
			continue
		}
		if l.familyTag >= 254 {
			return errors.New("text: too many font faces")
		}
		fam.variants[key] = familyVariantFace{face: face, tag: l.familyTag, italic: italic}
		l.familyTag += 2
	}
	l.families[name] = fam
	l.dropFamilyLocked(name)
	return nil
}

// ValidateVariableFont parses data and checks that it is a variable font whose
// outlines can be read. An app can call it before a window exists, so a bad
// file is reported by LoadVariableFont rather than at the first frame.
func ValidateVariableFont(data []byte, axes map[string]float64) error {
	_, _, err := variableSetup(data, axes)
	return err
}

// variableSetup parses a variable font, pins the extra axes and checks that at
// least the default face has usable outlines.
func variableSetup(data []byte, axes map[string]float64) (*font.Face, []font.Variation, error) {
	parsed, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("parse: %w", err)
	}
	vars, err := variableSetupFace(parsed, axes)
	if err != nil {
		return nil, nil, err
	}
	return parsed, vars, nil
}

// variableSetupFace pins the extra axes and checks that the default face has
// usable outlines.
func variableSetupFace(parsed *font.Face, axes map[string]float64) ([]font.Variation, error) {
	vars := make([]font.Variation, 0, len(axes)+1)
	for axis, value := range axes {
		if axis == "wght" {
			continue
		}
		tag, ok := variationTag(axis)
		if !ok {
			return nil, fmt.Errorf("variation axis %q must be four characters", axis)
		}
		vars = append(vars, font.Variation{Tag: tag, Value: float32(value)})
	}
	probe := font.NewFace(parsed.Font)
	probe.SetVariations(append(vars, font.Variation{Tag: weightTag, Value: float32(WeightRegular)}))
	if len(probe.Coords()) == 0 {
		return nil, errors.New("not a variable font")
	}
	if !hasOutlines(probe) {
		// Some CFF2 variable fonts parse but produce no outline; without this
		// check the app would draw blank text and report nothing.
		return nil, errors.New("no readable outlines (some CFF2 variable fonts are unsupported)")
	}
	return vars, nil
}

var weightTag = font.Tag(uint32('w')<<24 | uint32('g')<<16 | uint32('h')<<8 | uint32('t'))

// hasOutlines reports whether the Latin glyphs that the font maps have readable
// outlines. A font with no Latin coverage passes, since another script may be
// its only content.
func hasOutlines(f *font.Face) bool {
	mapped := false
	for _, r := range "Aa0" {
		gid, ok := f.NominalGlyph(r)
		if !ok {
			continue
		}
		mapped = true
		if out, ok := f.GlyphData(gid).(font.GlyphOutline); ok && len(out.Segments) > 0 {
			return true
		}
	}
	return !mapped
}

// variationTag turns a four-character axis name into an OpenType tag.
func variationTag(name string) (font.Tag, bool) {
	if len(name) != 4 {
		return 0, false
	}
	return font.Tag(uint32(name[0])<<24 | uint32(name[1])<<16 | uint32(name[2])<<8 | uint32(name[3])), true
}

// dropFamilyLocked clears built faces after a family file changes, so the next
// frame reshapes instead of using stale outlines.
func (l *Library) dropFamilyLocked(name string) {
	for k, face := range l.faces {
		if k.family == name {
			l.atlas.InvalidateFont(face.Tag())
			delete(l.faces, k)
		}
	}
	l.front = [4]faceSlot{}
}

// HasFamily reports whether name was registered.
func (l *Library) HasFamily(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.families[name]
	return ok
}

// Atlas returns the glyph atlas, for the renderer to upload.
func (l *Library) Atlas() *Atlas { return l.atlas }

// Face returns the face for a size and weight, creating it once.
func (l *Library) Face(size float64, weight Weight) *Face {
	return l.face(size, weight, false, false, false, "")
}

// SetFamilyResolver installs a callback for a family that is not registered.
// It runs on the UI goroutine, outside the library lock, and may register the
// family before returning; the face is looked up again afterwards. A name the
// callback does not register is not asked for again.
func (l *Library) SetFamilyResolver(fn func(string)) {
	l.resolveMu.Lock()
	l.resolve = fn
	l.attempted = map[string]bool{}
	l.resolveMu.Unlock()
}

// ensureFamily gives the resolver a chance to register family before a face is
// built. Roboto and Roboto Mono are built in, so they never need a lookup.
func (l *Library) ensureFamily(family string) {
	if family == "" || family == "Roboto" || family == "Roboto Mono" || family == TerminalFamily() {
		return
	}
	l.mu.Lock()
	_, ok := l.families[family]
	l.mu.Unlock()
	if ok {
		return
	}
	l.resolveMu.Lock()
	defer l.resolveMu.Unlock()
	l.mu.Lock()
	_, ok = l.families[family]
	l.mu.Unlock()
	if ok || l.resolve == nil || l.attempted[family] {
		return
	}
	if l.attempted == nil {
		l.attempted = map[string]bool{}
	}
	l.attempted[family] = true
	l.resolve(family)
}

// FamilyFace returns the face of a registered family, falling back to Roboto
// when the name is unknown or empty, so a design that names a font the app never
// loaded still draws.
func (l *Library) FamilyFace(size float64, weight Weight, family string) *Face {
	l.ensureFamily(family)
	return l.face(size, weight, false, false, false, family)
}

// FamilyItalicFace is FamilyFace slanted for `fontStyle: italic`.
func (l *Library) FamilyItalicFace(size float64, weight Weight, family string) *Face {
	l.ensureFamily(family)
	return l.face(size, weight, false, false, true, family)
}

// ItalicFace returns the same face slanted for `fontStyle: italic`. Roboto has
// no italic file embedded, so the slant is synthesized at raster time.
func (l *Library) ItalicFace(size float64, weight Weight) *Face {
	return l.face(size, weight, false, false, true, "")
}

// IconFace returns the face for Material Symbols at a size.
func (l *Library) IconFace(size float64) *Face {
	return l.face(size, WeightRegular, true, false, false, "")
}

// FilledIconFace is IconFace with the FILL axis at 1, the glyph `filledIcon:
// true` asks for.
func (l *Library) FilledIconFace(size float64) *Face {
	return l.face(size, WeightRegular, true, true, false, "")
}

// HasIcon reports whether the face resolves name to one ligature glyph. A name
// the font does not carry shapes to the letters it is spelled with, which is
// what tells the filled instance (a newer icon set) to fall back to the
// outlined one.
func (f *Face) HasIcon(name string) bool {
	if f == nil || name == "" {
		return false
	}
	n := 0
	for _, r := range f.ShapeRuns(name) {
		n += len(r.Output.Glyphs)
		if n > 1 {
			return false
		}
	}
	return n == 1
}

func (l *Library) face(size float64, weight Weight, icon, filled, italic bool, family string) *Face {
	if size <= 0 {
		size = 16
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if family == "Roboto Mono" {
		l.ensureRobotoMonoLocked()
	}
	if family == TerminalFamily() {
		ensureTerminalFontLocked(l)
	}
	if icon {
		italic = false
		family = ""
	} else {
		filled = false
		if _, ok := l.families[family]; !ok {
			// A custom family keeps the declared weight so 600 can choose a
			// SemiBold file; Roboto snaps to the five faces it ships.
			weight = NearestWeight(weight)
		}
	}
	key := faceKey{weight: weight, size: int(size * 4), icon: icon, filled: filled, italic: italic, family: family}
	slot := &l.front[(key.size^int(weight)*7^boolInt(italic)*5^boolInt(filled)*11)&3]
	if slot.f != nil && slot.key == key {
		return slot.f
	}

	var src *font.Face
	var tag uint16
	syntheticItalic := italic
	if fam, ok := l.families[family]; ok && !icon {
		if vf, ok := fam.pick(weight, italic); ok {
			src, tag = vf.face, vf.tag
			if vf.italic {
				// The file already has the italic outlines.
				syntheticItalic = false
			} else if italic {
				// Keep slanted glyphs in their own atlas entries.
				tag++
			}
		}
	} else if icon && filled {
		src = l.iconLocked(true)
		tag = 6
		if src == nil {
			// A build without the filled instance still draws the icon.
			src, tag = l.iconLocked(false), 3
		}
	} else if icon {
		src = l.iconLocked(false)
		tag = 3
	} else {
		src = l.weightLocked(weight)
		tag = 0
		switch weight {
		case WeightLight:
			tag = 4
		case WeightMedium:
			tag = 1
		case WeightBold:
			tag = 2
		case WeightBlack:
			tag = 5
		}
		if src == nil {
			src = l.weightLocked(WeightRegular)
			tag = 0
		}
		if italic {
			// Keep italic glyphs in their own atlas entries.
			tag += 8
		}
	}
	if src == nil {
		return nil
	}
	if f, ok := l.faces[key]; ok {
		*slot = faceSlot{key: key, f: f}
		return f
	}
	f := &Face{font: src, tag: tag, size: size, upem: float32(src.Upem()), italic: syntheticItalic, lib: l}
	l.putFaceLocked(key, f)
	*slot = faceSlot{key: key, f: f}
	return f
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// putFaceLocked stores f in the face cache, evicting the oldest face once the
// cache is full. The caller holds l.mu.
func (l *Library) putFaceLocked(key faceKey, f *Face) {
	if _, ok := l.faces[key]; !ok {
		if len(l.faceOrder) < maxFaces {
			l.faceOrder = append(l.faceOrder, key)
		} else {
			old := l.faceOrder[l.faceNext]
			delete(l.faces, old)
			l.faceOrder[l.faceNext] = key
			l.faceNext = (l.faceNext + 1) % maxFaces
			l.front = [4]faceSlot{}
		}
	}
	l.faces[key] = f
}

// Tag returns the font identity used in atlas keys.
func (f *Face) Tag() uint16 { return f.tag }

// Size returns the pixel size of the face.
func (f *Face) Size() float64 { return f.size }

// Shape returns the laid-out glyphs for one line of text, in visual order.
//
// The line is split into bidirectional runs, each shaped with its own direction
// and script, then the runs are ordered for display. A right-to-left line is
// shaped as one run, which is the common case (Arabic, Hebrew) and fully
// correct; a mixed line keeps each run in the right internal order and places
// them with the paragraph's base direction. Caret and selection geometry for
// the same runs lives in bidi_caret.go so paint and input share one mapping.
func (f *Face) Shape(s string) shaping.Output {
	runs := f.ShapeRuns(s)
	if len(runs) == 0 {
		return shaping.Output{Size: fixed.Int26_6(f.size * 64)}
	}
	if len(runs) == 1 {
		return runs[0].Output
	}
	out := shaping.Output{Size: fixed.Int26_6(f.size * 64)}
	for _, r := range runs {
		out.Advance += r.Output.Advance
		out.Glyphs = append(out.Glyphs, r.Output.Glyphs...)
	}
	return out
}

// ShapedRun is one stretch of a line with the face that shaped it. A run is
// split at a font boundary, so a line with an emoji in it yields a Roboto run
// and an emoji run, and a renderer knows which glyphs to draw as bitmaps.
type ShapedRun struct {
	Face   *Face
	Output shaping.Output
	// Text is the substring this run shaped and Start is its byte offset in
	// the line, so shaped glyph clusters can map back to carets.
	Text  string
	Start int
}

// ShapeRuns shapes s and reports which face drew each run: emoji that Roboto
// has no glyph for fall back to the colour font. Widths are the same as Shape
// measures, so layout and paint always agree.
func (f *Face) ShapeRuns(s string) []ShapedRun {
	if out, ok := f.runs[s]; ok {
		return out
	}
	runs := splitBidi(s)
	if len(runs) == 0 {
		return nil
	}
	order := make([]int, len(runs))
	if len(runs) == 1 {
		order[0] = 0
	} else {
		for i := range order {
			order[i] = i
		}
	}
	if len(runs) > 1 && baseDirection(s) {
		for i, j := 0, len(order)-1; i < j; i, j = i+1, j-1 {
			order[i], order[j] = order[j], order[i]
		}
	}
	var out []ShapedRun
	for _, ri := range order {
		r := runs[ri]
		face := f
		segs := f.splitFont(r.text)
		if len(segs) == 1 && segs[0].text == r.text && r.rtl && f.emoji {
			// Emoji faces shape their runs without further fallback.
		}
		offset := 0
		dir := di.DirectionLTR
		if r.rtl {
			dir = di.DirectionRTL
		}
		for _, seg := range segs {
			runFace := face
			if seg.emoji {
				runFace = f.lib.EmojiFace(f.size)
				if runFace == nil {
					runFace = f
				}
			}
			sub := runFace.shapeRun(seg.text, dir, r.script)
			out = append(out, ShapedRun{
				Face: runFace, Output: sub, Text: seg.text, Start: r.start + offset,
			})
			offset += len(seg.text)
		}
	}
	f.runs = cachePut(f.runs, &f.runsOrder, &f.runsNext, s, out, maxShapedRuns)
	return out
}

// splitFont cuts a line where the face changes: ordinary text stays with this
// face, and a rune it does not cover goes to the emoji face.
func (f *Face) splitFont(s string) []fontSeg {
	if f.lib == nil || f.emoji {
		return []fontSeg{{text: s}}
	}
	// The first emoji a process draws is what loads the font; asking only
	// whether it is already parsed would miss that line.
	f.lib.ensureEmoji()
	if f.lib.emoji == nil {
		return []fontSeg{{text: s}}
	}
	var out []fontSeg
	start := 0
	emoji := false
	for i, r := range s {
		e := emojiRune(f, r)
		if i == 0 {
			emoji = e
			continue
		}
		if e == emoji {
			continue
		}
		out = append(out, fontSeg{text: s[start:i], emoji: emoji})
		start, emoji = i, e
	}
	out = append(out, fontSeg{text: s[start:], emoji: emoji})
	return out
}

// fontSeg is one stretch of a line with one face.
type fontSeg struct {
	text  string
	emoji bool
}

// bidiRun is one stretch of text with a single direction and script.
type bidiRun struct {
	text   string
	rtl    bool
	script language.Script
	// start and end are byte offsets in the original string.
	start, end int
}

func (f *Face) shapeRun(text string, dir di.Direction, script language.Script) shaping.Output {
	runes := []rune(text)
	return f.shaper.Shape(shaping.Input{
		Text:      runes,
		RunStart:  0,
		RunEnd:    len(runes),
		Direction: dir,
		Face:      f.font,
		Size:      fixed.Int26_6(f.size * 64),
		Script:    script,
		Language:  language.NewLanguage("en"),
	})
}

// Measure returns the size of s at this face's size, wrapping at maxWidth when
// it is positive. The wrapped size is the widest line and the stack of line
// boxes, so it matches what paint draws for the same text.
func (f *Face) Measure(s string, maxWidth float64) (w, h float64) {
	if s == "" {
		return 0, f.LineHeight()
	}
	advance := f.advance
	if maxWidth <= 0 {
		return advance(s), f.LineHeight()
	}
	lines := WrapLines(s, maxWidth, advance)
	widest := 0.0
	for _, line := range lines {
		if a := advance(line); a > widest {
			widest = a
		}
	}
	return widest, float64(len(lines)) * f.LineHeight()
}

// advance returns the width of a run, shaping it only the first time.
func (f *Face) advance(s string) float64 {
	if w, ok := f.adv[s]; ok {
		return w
	}
	w := float64(f.Shape(s).Advance) / 64
	f.adv = cachePut(f.adv, &f.advOrder, &f.advNext, s, w, maxAdvEntries)
	return w
}

// LineHeight returns the distance between baselines.
func (f *Face) LineHeight() float64 { return f.size * 1.2 }

// Ascent returns the distance from the baseline to the top of the line.
func (f *Face) Ascent() float64 { return f.size * 0.95 }

// GlyphID returns the nominal glyph for a rune.
func (f *Face) GlyphID(r rune) (uint16, bool) {
	g, ok := f.font.NominalGlyph(r)
	return uint16(g), ok
}

// Raster returns the coverage bitmap for one glyph at this size, plus its
// placement relative to the pen.
func (f *Face) Raster(gid uint16) (image.Gray, image.Point, bool) {
	if f == nil {
		return image.Gray{}, image.Point{}, false
	}
	data := f.font.GlyphData(font.GID(gid))
	outline, ok := data.(font.GlyphOutline)
	if !ok || len(outline.Segments) == 0 {
		return image.Gray{}, image.Point{}, false
	}
	scale := f.size / float64(f.upem)
	return rasterOutline(outline.Segments, scale, f.italic)
}
