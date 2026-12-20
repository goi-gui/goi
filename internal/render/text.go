//go:build !nogpu

package render

import (
	"fmt"
	"image"
	"math"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/text"
)

// textRenderer owns the glyph atlas. Glyph quads go into the same instance
// buffer as shapes (kind 4), so paint order is exactly the display-list order
// and the window stays one draw call.
//
// A frame runs in two passes. `prepare` shapes every text op and resolves its
// glyph slots, which is what lets the atlas compact safely: only glyphs the
// frame has already asked for survive, so a rebuild can never pull the texture
// out from under an instance that is about to be emitted.
type textRenderer struct {
	texture *wgpu.Texture
	view    *wgpu.TextureView
	sampler *wgpu.Sampler

	atlasW, atlasH int
	// dirtyY0..dirtyY1 is the row band added since the last upload; the band
	// is uploaded instead of the whole atlas, which can be 16 MB at 4096².
	dirtyY0, dirtyY1 int

	// quads holds this frame's glyphs, and spans maps a text op index to its
	// slice of them. Both are reused between frames. emoji holds the colour
	// glyphs of an op, which draw from the image atlas instead of the coverage
	// one, and emojiData caches their decoded bitmaps by size and glyph.
	quads     []glyphQuad
	quadKeys  []glyphQuadKey
	spans     []glyphSpan
	placed    []placedGlyph
	emoji     []emojiQuad
	emojiSpan []glyphSpan
	emojiData map[uint32]emojiBitmap

	gpu *GPU // back-reference for buffers and the atlas library
}

// glyphQuadKey identifies the atlas entry of one glyph quad, so its slot can
// be re-read once every op in the frame has finished packing and moving the
// atlas.
type glyphQuadKey struct {
	face *text.Face
	gid  uint16
	blur int
}

// glyphQuad is one rasterized glyph, ready to become an instance. The atlas
// rect stays in pixels so the UVs can be computed after any growth.
type glyphQuad struct {
	rect    [4]float32
	slot    image.Rectangle
	color   [4]float32
	clip    [4]float32
	clipBox [4]float32
	clipR   float32
	rot     [4]float32
	scale   [4]float32
}

// placedGlyph is one glyph's quad and atlas slot, before the shadow copies are
// derived from it. pen is the position the glyph was advanced to, so a shadow
// can resolve its own (blurred) atlas slot at the same spot.
type placedGlyph struct {
	face *text.Face
	gid  uint16
	pen  float64
	xoff float64
	yoff float64
}

// glyphSpan is a text op's range inside textRenderer.quads.
type glyphSpan struct{ start, n int }

// emojiBitmap is one decoded colour glyph and its offset from the pen.
type emojiBitmap struct {
	data *img.Data
	off  image.Point
}

// emojiQuad is one colour glyph, drawn from the image atlas like a picture.
type emojiQuad struct {
	rect    [4]float32
	data    *img.Data
	clip    [4]float32
	clipBox [4]float32
	clipR   float32
	rot     [4]float32
	scale   [4]float32
}

func (g *GPU) initText(lib *text.Library) error {
	if lib == nil || lib.Atlas() == nil {
		return nil // no font: text is skipped, the app still runs
	}
	atlas := lib.Atlas()
	t := &textRenderer{atlasW: atlas.W, atlasH: atlas.H, dirtyY0: 0, dirtyY1: atlas.H, gpu: g}

	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "glyph-atlas",
		Size:          wgpu.Extent3D{Width: uint32(atlas.W), Height: uint32(atlas.H), DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatR8Unorm,
		Usage:         gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return fmt.Errorf("atlas texture: %w", err)
	}
	t.texture = tex
	t.view, err = g.device.CreateTextureView(tex, nil)
	if err != nil {
		return fmt.Errorf("atlas view: %w", err)
	}
	t.sampler, err = g.device.CreateSampler(&wgpu.SamplerDescriptor{
		Label:        "atlas-sampler",
		AddressModeU: gputypes.AddressModeClampToEdge,
		AddressModeV: gputypes.AddressModeClampToEdge,
		AddressModeW: gputypes.AddressModeClampToEdge,
		MagFilter:    gputypes.FilterModeLinear,
		MinFilter:    gputypes.FilterModeLinear,
	})
	if err != nil {
		return fmt.Errorf("atlas sampler: %w", err)
	}

	g.text = t
	g.textLib = lib
	return nil
}

// prepare shapes every text op in the list and resolves its glyph slots. It
// fills quads/spans for emit and, at the end, notices an atlas that grew.
func (t *textRenderer) prepare(list *paint.List) {
	lib := t.gpu.textLib
	if lib == nil || lib.Atlas() == nil {
		return
	}
	atlas := lib.Atlas()
	atlas.BeginFrame()

	t.quads = t.quads[:0]
	t.quadKeys = t.quadKeys[:0]
	t.spans = t.spans[:0]
	t.emoji = t.emoji[:0]
	t.emojiSpan = t.emojiSpan[:0]
	for _, op := range list.Ops {
		start, n := len(t.quads), 0
		estart, en := len(t.emoji), 0
		if op.Kind == paint.Text {
			n, en = t.shapeOp(op, atlas)
		}
		t.spans = append(t.spans, glyphSpan{start: start, n: n})
		t.emojiSpan = append(t.emojiSpan, glyphSpan{start: estart, n: en})
	}
	// All ops are shaped and every atlas move is done; point each quad at its
	// final slot before the UVs are built.
	for i := range t.quadKeys {
		key := t.quadKeys[i]
		var slot text.GlyphSlot
		var ok bool
		if key.blur > 0 {
			slot, ok = atlas.ShadowSlot(key.face, key.gid, key.blur)
		} else {
			slot, ok = atlas.Slot(key.face, key.gid)
		}
		if ok {
			t.quads[i].slot = slot.Rect
		}
	}

	// Any compaction or growth during the pass is finished, so the pixel size
	// the UVs are measured against is final for this frame.
	t.atlasW, t.atlasH = atlas.W, atlas.H
	if !atlas.Dirty.Empty() {
		y0, y1 := atlas.Dirty.Min.Y, atlas.Dirty.Max.Y
		if y1 > atlas.H {
			y1 = atlas.H
		}
		if y0 < 0 {
			y0 = 0
		}
		if y1 > y0 {
			if t.dirtyY1 <= t.dirtyY0 {
				t.dirtyY0, t.dirtyY1 = y0, y1
			} else {
				t.dirtyY0 = min(t.dirtyY0, y0)
				t.dirtyY1 = max(t.dirtyY1, y1)
			}
		}
		atlas.ClearDirty()
	}
}

// shapeOp appends the glyph quads for one text op and returns how many of each
// kind: outline glyphs, then colour emoji.
func (t *textRenderer) shapeOp(op paint.Op, atlas *text.Atlas) (int, int) {
	if op.Text == "" {
		return 0, 0
	}
	lib := t.gpu.textLib

	// Rasterize at the resolution the op is drawn at, then snap each glyph
	// quad to the physical pixel grid. Without the snap, a centred run lands on
	// a half pixel and the linear sampler smears every stem across two columns.
	scale := glyphDensity(op, float64(t.gpu.scale))
	var face *text.Face
	switch {
	case op.Icon && op.FilledIcon:
		face = lib.FilledIconFace(float64(op.FontSize) * scale)
		if !face.HasIcon(op.Text) {
			// The filled instance is a newer cut of the family; an icon it no
			// longer carries stays legible in the outlined one.
			face = lib.IconFace(float64(op.FontSize) * scale)
		}
	case op.Icon:
		face = lib.IconFace(float64(op.FontSize) * scale)
	case op.FontFamily != "" && op.Italic:
		face = lib.FamilyItalicFace(float64(op.FontSize)*scale, text.Weight(op.Weight), op.FontFamily)
	case op.FontFamily != "":
		face = lib.FamilyFace(float64(op.FontSize)*scale, text.Weight(op.Weight), op.FontFamily)
	case op.Italic:
		face = lib.ItalicFace(float64(op.FontSize)*scale, text.Weight(op.Weight))
	default:
		face = lib.Face(float64(op.FontSize)*scale, text.Weight(op.Weight))
	}
	if face == nil {
		return 0, 0
	}
	runs := face.ShapeRuns(op.Text)
	advance := 0.0
	for _, r := range runs {
		advance += float64(r.Output.Advance) / 64
	}
	penX := float64(op.TextX)
	runW := advance / scale
	boxW := float64(op.BoxW)
	switch op.Align {
	case paint.AlignCenter:
		penX += (boxW - runW) / 2
	case paint.AlignEnd:
		penX += boxW - runW
	}
	penY := float64(op.TextY)
	col := rgba(op.Color)
	clip := clipVec(op.Clip)
	clipBox := clipVec(op.ClipBox)

	placed := t.placed[:0]
	before := len(t.emoji)
	for _, run := range runs {
		if run.Face.IsEmoji() {
			penX = t.placeEmoji(run, penX, penY, scale, float64(t.gpu.scale), op, clip, clipBox)
			continue
		}
		for _, gl := range run.Output.Glyphs {
			gid := uint16(gl.GlyphID)
			if _, ok := atlas.Slot(run.Face, gid); ok {
				placed = append(placed, placedGlyph{
					face: run.Face,
					gid:  gid,
					pen:  penX,
					xoff: float64(gl.XOffset) / 64 / scale,
					yoff: -float64(gl.YOffset) / 64 / scale,
				})
			}
			penX += float64(gl.Advance) / 64 / scale
		}
	}
	t.placed = placed

	// Reserve every shadow slot before reading any final rectangle: a later
	// slot request can compact or grow the atlas, moving entries already placed.
	for _, sh := range op.TextShadows {
		blur := int(math.Round(sh.Blur * scale))
		if blur <= 0 {
			continue
		}
		for _, p := range placed {
			atlas.ShadowSlot(p.face, p.gid, blur)
		}
	}

	// A text shadow is the run offset and painted before the glyphs, so the
	// glyphs sit on top, exactly as CSS paints text-shadow. Its blur comes from
	// a blurred copy of the glyph in the atlas: a second, padded slot instead of
	// a fragment-shader blur, because the atlas packs glyphs edge to edge and a
	// shader tap would sample the neighbour.
	n := 0
	for _, sh := range op.TextShadows {
		blur := int(math.Round(sh.Blur * scale))
		scol := rgba(sh.Color)
		for _, p := range placed {
			var slot text.GlyphSlot
			var ok bool
			if blur > 0 {
				slot, ok = atlas.ShadowSlot(p.face, p.gid, blur)
			} else {
				slot, ok = atlas.Slot(p.face, p.gid)
			}
			if !ok {
				continue
			}
			rect := glyphRect(p.pen+p.xoff, penY+p.yoff, scale, float64(t.gpu.scale), slot)
			rect[0] += float32(sh.X)
			rect[1] += float32(sh.Y)
			t.quadKeys = append(t.quadKeys, glyphQuadKey{face: p.face, gid: p.gid, blur: blur})
			t.quads = append(t.quads, glyphQuad{
				rect:    rect,
				slot:    slot.Rect,
				color:   scol,
				clip:    clip,
				clipBox: clipBox,
				clipR:   op.ClipRadius,
				rot:     glyphRot(op),
				scale:   opScale(op),
			})
			n++
		}
	}
	for _, p := range placed {
		slot, ok := atlas.Slot(p.face, p.gid)
		if !ok {
			continue
		}
		t.quadKeys = append(t.quadKeys, glyphQuadKey{face: p.face, gid: p.gid})
		t.quads = append(t.quads, glyphQuad{
			rect:    glyphRect(p.pen+p.xoff, penY+p.yoff, scale, float64(t.gpu.scale), slot),
			slot:    slot.Rect,
			color:   col,
			clip:    clip,
			clipBox: clipBox,
			clipR:   op.ClipRadius,
			rot:     glyphRot(op),
			scale:   opScale(op),
		})
	}
	return n + len(placed), len(t.emoji) - before
}

// placeEmoji appends the colour quads for one emoji run and returns the pen
// position after it. A glyph with no colour bitmap is skipped rather than
// drawn as a box.
func (t *textRenderer) placeEmoji(run text.ShapedRun, penX, penY, scale, device float64, op paint.Op, clip, clipBox [4]float32) float64 {
	for _, gl := range run.Output.Glyphs {
		gid := uint16(gl.GlyphID)
		if e, ok := t.colorGlyph(run.Face, gid); ok {
			x := deviceRound(penX+float64(gl.XOffset)/64/scale+float64(e.off.X)/scale, device)
			y := deviceRound(penY-float64(gl.YOffset)/64/scale+float64(e.off.Y)/scale, device)
			t.emoji = append(t.emoji, emojiQuad{
				rect: [4]float32{
					float32(x), float32(y),
					float32(e.data.W) / float32(scale), float32(e.data.H) / float32(scale),
				},
				data:    e.data,
				clip:    clip,
				clipBox: clipBox,
				clipR:   op.ClipRadius,
				rot:     glyphRot(op),
				scale:   opScale(op),
			})
		}
		penX += float64(gl.Advance) / 64 / scale
	}
	return penX
}

// colorGlyph returns the decoded colour glyph for a face and glyph. Two sizes of
// the same emoji are two entries, because the bitmap is rasterized at the size
// it is drawn.
func (t *textRenderer) colorGlyph(face *text.Face, gid uint16) (emojiBitmap, bool) {
	key := uint32(int(face.Size()*4))<<16 | uint32(gid)
	if e, ok := t.emojiData[key]; ok {
		return e, true
	}
	pix, off, ok := face.ColorGlyph(gid)
	if !ok {
		return emojiBitmap{}, false
	}
	e := emojiBitmap{data: img.FromImage(pix), off: off}
	if t.emojiData == nil {
		t.emojiData = map[uint32]emojiBitmap{}
	} else if len(t.emojiData) >= 256 {
		clear(t.emojiData)
	}
	t.emojiData[key] = e
	return e, true
}

// glyphRot carries a text op's rotation onto every glyph quad.
func glyphRot(op paint.Op) [4]float32 {
	return [4]float32{op.Rotate, op.PivotX, op.PivotY, 0}
}

// glyphRect is the quad a slot covers, given the run's pen position. The slot is
// in raster pixels, so its offset and size are divided by the density and the
// position is snapped to the device grid: a centred run must not smear a stem
// across two columns, and a glyph rasterized at another density must still land
// on the same pixels.
func glyphRect(penX, penY, raster, device float64, slot text.GlyphSlot) [4]float32 {
	x := deviceRound(penX+float64(slot.Offset.X)/raster, device)
	y := deviceRound(penY+float64(slot.Offset.Y)/raster, device)
	w := float64(slot.Rect.Dx()) / raster
	h := float64(slot.Rect.Dy()) / raster
	return [4]float32{float32(x), float32(y), float32(w), float32(h)}
}

// deviceRound snaps a logical position to the device pixel grid.
func deviceRound(v, device float64) float64 {
	if device <= 0 {
		return v
	}
	return math.Round(v*device) / device
}

// glyphDensity is the resolution a text op rasterizes its glyphs at: the device
// scale times the op's own scale, so a scaled element is not a magnified bitmap,
// and extra samples for a turn, whose quad samples the atlas off its pixel grid.
// A quarter turn needs none: the vertex shader snaps its pivot, so a grid-aligned
// glyph lands on the grid again.
func glyphDensity(op paint.Op, device float64) float64 {
	if device <= 0 {
		device = 1
	}
	d := device
	if op.Scale[2] != 0 {
		if s := math.Max(math.Abs(float64(op.Scale[0])), math.Abs(float64(op.Scale[1]))); s > 1 {
			d *= s
		}
	}
	if op.Rotate != 0 && !quarterTurn(op.Rotate) {
		d *= 2
	}
	if cap := device * 4; d > cap {
		d = cap
	}
	if d < device {
		d = device
	}
	return d
}

// quarterTurn reports a rotation that maps the pixel grid onto itself.
func quarterTurn(angle float32) bool {
	q := float64(angle) * 2 / math.Pi
	return math.Abs(q-math.Round(q)) < 1e-3
}

// emit appends the quads prepared for op i, in display-list order.
func (t *textRenderer) emit(i int) {
	if i < 0 || i >= len(t.spans) {
		return
	}
	sp := t.spans[i]
	g := t.gpu
	for _, q := range t.quads[sp.start : sp.start+sp.n] {
		g.instances = append(g.instances, gpuInstance{
			Rect:    q.rect,
			Color:   q.color,
			Clip:    q.clip,
			ClipBox: q.clipBox,
			// kind 4 is a glyph quad: params.zw is the UV origin, misc.xy is
			// the UV far corner and misc.z the rounded clip.
			Params: [4]float32{
				4, 0,
				float32(q.slot.Min.X) / float32(t.atlasW),
				float32(q.slot.Min.Y) / float32(t.atlasH),
			},
			Misc: [4]float32{
				float32(q.slot.Max.X) / float32(t.atlasW),
				float32(q.slot.Max.Y) / float32(t.atlasH), q.clipR, 0,
			},
			Rot:   q.rot,
			Scale: q.scale,
		})
	}
	// Colour emoji come after the run's outline glyphs and sample the image
	// atlas, so they are bitmap instances (kind 5) like any other picture.
	if i < len(t.emojiSpan) && g.images != nil {
		es := t.emojiSpan[i]
		for _, q := range t.emoji[es.start : es.start+es.n] {
			key := g.images.keyForSize(q.data, float64(q.rect[2]), float64(q.rect[3]))
			slot, ok := g.images.regions[key]
			if !ok {
				var packed img.Region
				if packed, ok = g.images.pack(q.data, key); !ok {
					continue
				}
				slot = imageSlot{r: packed, gen: q.data.Gen}
			}
			u0, v0, u1, v1 := g.images.uv(slot.r)
			g.instances = append(g.instances, gpuInstance{
				Rect:    q.rect,
				Color:   [4]float32{1, 1, 1, 1},
				Clip:    q.clip,
				ClipBox: q.clipBox,
				Params:  [4]float32{5, q.clipR, u0, v0},
				Misc:    [4]float32{u1, v1, q.clipR, 0},
				Rot:     q.rot,
				Scale:   q.scale,
			})
		}
	}
}

// upload pushes the atlas if it changed since the last frame. A compaction or
// growth replaces the bitmap, so the texture is rebuilt at the new size first.
func (t *textRenderer) upload(g *GPU) error {
	atlas := g.textLib.Atlas()
	if atlas.Resized || atlas.W != t.atlasW || atlas.H != t.atlasH {
		if err := t.recreate(atlas); err != nil {
			return err
		}
	}
	if t.dirtyY1 <= t.dirtyY0 {
		return nil
	}
	y0, y1 := t.dirtyY0, min(t.dirtyY1, t.atlasH)
	t.dirtyY0, t.dirtyY1 = 0, 0
	if y1 <= y0 {
		return nil
	}
	return g.queue.WriteTexture(
		&wgpu.ImageCopyTexture{Texture: t.texture, Origin: wgpu.Origin3D{Y: uint32(y0)}},
		atlas.Img.Pix[y0*atlas.Img.Stride:y1*atlas.Img.Stride],
		&wgpu.ImageDataLayout{Offset: 0, BytesPerRow: uint32(atlas.Img.Stride), RowsPerImage: uint32(y1 - y0)},
		&wgpu.Extent3D{Width: uint32(t.atlasW), Height: uint32(y1 - y0), DepthOrArrayLayers: 1},
	)
}

// recreate swaps the glyph texture for one matching the atlas' current size.
func (t *textRenderer) recreate(atlas *text.Atlas) error {
	tex, err := t.gpu.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "glyph-atlas",
		Size:          wgpu.Extent3D{Width: uint32(atlas.W), Height: uint32(atlas.H), DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatR8Unorm,
		Usage:         gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return fmt.Errorf("atlas texture: %w", err)
	}
	view, err := t.gpu.device.CreateTextureView(tex, nil)
	if err != nil {
		tex.Release()
		return fmt.Errorf("atlas view: %w", err)
	}
	if t.view != nil {
		t.view.Release()
	}
	if t.texture != nil {
		t.texture.Release()
	}
	t.texture, t.view = tex, view
	t.atlasW, t.atlasH = atlas.W, atlas.H
	atlas.Resized = false
	// A fresh texture holds nothing, so the whole atlas has to go.
	t.dirtyY0, t.dirtyY1 = 0, t.atlasH
	return t.gpu.rebind()
}

func (t *textRenderer) release() {
	if t.sampler != nil {
		t.sampler.Release()
	}
	if t.view != nil {
		t.view.Release()
	}
	if t.texture != nil {
		t.texture.Release()
	}
}
