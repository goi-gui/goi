//go:build !nogpu

package render

import (
	"fmt"
	"math"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/paint"
)

// imageRenderer packs bitmaps into one RGBA texture and draws them as quads
// (kind 5), the same way glyphs use the coverage atlas. One texture and one
// draw call keep paint order intact; the alternative, a bind group per image,
// would split the frame into a draw call per image.
//
// The atlas starts at 2048x2048 and grows on demand (up to 4096), so a screen
// full of photos does not silently lose one. Only at the cap does an image get
// downscaled, and the last resort is skipping the op. A real photo wall wants
// per-image textures with a mip chain.
//
// Each image is packed at its drawn device size, with the crop the op shows, so
// the sampler runs at 1:1. A 512px logo drawn at 30dp would otherwise be
// minified: at exactly 2:1 a bilinear sampler reads every other texel and looks
// blocky, and at 17:1 it barely filters at all. The Go box filter does the
// reduction instead.
type imageRenderer struct {
	texture *wgpu.Texture
	view    *wgpu.TextureView
	sampler *wgpu.Sampler

	w, h  int
	pix   []byte
	gpu   *GPU
	shelf img.Shelf
	// regions maps one packed size of an image to its rect in the atlas. The
	// same picture drawn small and large holds two entries, each filtered for
	// its own size.
	regions map[imageKey]imageSlot
	// dirty is set when pix changed since the last upload, and dirtyY0..dirtyY1
	// is the band of rows that changed (Y1 exclusive). A video frame touches one
	// rect, so its upload is that rect's rows instead of the whole texture.
	dirty            bool
	dirtyY0, dirtyY1 int
	// scaled is the scratch a smaller-than-source pack scales into, reused so a
	// video frame does not allocate a whole image every time.
	scaled *img.Data
	// resized is set when the atlas grew, so the texture must be rebuilt.
	resized bool
	// packed counts the regions created since the last reset, and packedPix is
	// their pixel area. Regions are never freed from the texture, so once a map
	// has visited several zooms, or a page has re-rendered diagrams for several
	// themes, the atlas fills with dead tiles and new images are downscaled
	// (blurry) and bleed at their edges. A reset repacks only the current
	// frame's images.
	packed    int
	packedPix int
	// downscaled is set when a pack could not place an image at its requested
	// size. prepare then starts the atlas over and repacks the current frame,
	// which is what keeps a fragmented atlas from permanently blurring a
	// diagram.
	downscaled bool
	// seen is the per-frame key set prepare counts with, reused so a frame with
	// many ops does not allocate a map every time.
	seen map[imageKey]struct{}
	// forceReset asks the next prepare to empty and shrink the atlas to what
	// the current frame needs; a hidden page's regions must not keep their
	// bitmaps and texture memory alive.
	forceReset bool
}

// imageAtlasSoftCap is how many regions may accumulate before a frame with a
// new image starts the atlas over. A map shows a few dozen tiles; a page of
// pictures needs more, and the cap sits below the 256 tiles a 4096 atlas holds.
const imageAtlasSoftCap = 128

// Image atlases are capped so a pathological set cannot allocate without bound.
const maxImageAtlasDim = 4096

// initImageAtlasDim is where the atlas starts. A minimal app used to pay for a
// 2048x2048 RGBA texture (16 MB of pixels plus the GPU copy) before it showed a
// single picture; 512 is 1 MB and grows when a frame needs more.
const initImageAtlasDim = 512

// imageKey identifies one packed copy of an image: the source, and the size it
// was scaled to.
type imageKey struct {
	src *img.Data
	w   int
	h   int
}

// imageSlot is a packed rect together with the animation generation it holds,
// so a frame that swapped Pix in place is uploaded again instead of packed a
// second time.
type imageSlot struct {
	r   img.Region
	gen int
}

func (g *GPU) initImages() error {
	const size = initImageAtlasDim
	t := &imageRenderer{
		gpu: g,
		w:   size, h: size,
		pix:     make([]byte, size*size*4),
		shelf:   img.Shelf{W: size, H: size},
		regions: map[imageKey]imageSlot{},
		dirty:   true,
	}
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "image-atlas",
		Size:          wgpu.Extent3D{Width: size, Height: size, DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA8Unorm,
		Usage:         gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return fmt.Errorf("image atlas texture: %w", err)
	}
	t.texture = tex
	if t.view, err = g.device.CreateTextureView(tex, nil); err != nil {
		return fmt.Errorf("image atlas view: %w", err)
	}
	t.sampler, err = g.device.CreateSampler(&wgpu.SamplerDescriptor{
		Label:        "image-sampler",
		AddressModeU: gputypes.AddressModeClampToEdge,
		AddressModeV: gputypes.AddressModeClampToEdge,
		AddressModeW: gputypes.AddressModeClampToEdge,
		MagFilter:    gputypes.FilterModeLinear,
		MinFilter:    gputypes.FilterModeLinear,
	})
	if err != nil {
		return fmt.Errorf("image sampler: %w", err)
	}
	g.images = t
	return nil
}

// prepare packs every image the frame needs before any quad is emitted, so a
// growth during packing cannot leave earlier instances pointing at stale UVs.
func (t *imageRenderer) prepare(list *paint.List) { t.prepareExtra(list, nil) }

func (t *imageRenderer) prepareExtra(list *paint.List, emoji []emojiQuad) {
	// Count the keys this frame needs but the atlas does not hold. Starting the
	// atlas over when the accumulated regions pass the cap is what keeps map
	// tiles at full resolution; otherwise the shelf fills with tiles from old
	// zoom levels and later ones are shrunk.
	if t.seen == nil {
		t.seen = make(map[imageKey]struct{}, 16)
	} else {
		clear(t.seen)
	}
	seen := t.seen
	missing, missingPix, seenPix := 0, 0, 0
	eachKey := func(fn func(d *img.Data, key imageKey)) {
		for _, op := range list.Ops {
			if op.Kind == paint.Bitmap && op.Src != nil {
				fn(op.Src, t.keyFor(op))
			}
		}
		for _, q := range emoji {
			if q.data != nil {
				fn(q.data, t.keyForSize(q.data, float64(q.rect[2]), float64(q.rect[3])))
			}
		}
	}
	eachKey(func(d *img.Data, key imageKey) {
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		seenPix += key.w * key.h * 4
		if _, ok := t.regions[key]; !ok {
			missing++
			missingPix += key.w * key.h * 4
		}
	})
	// Large images fill a 4096 atlas long before 128 regions do. Counting bytes
	// as well is what keeps a page of re-rendered diagrams from pushing later
	// ones into the downscale path.
	const atlasPix = maxImageAtlasDim * maxImageAtlasDim * 4
	if t.forceReset {
		t.forceReset = false
		side := initImageAtlasDim
		for side < maxImageAtlasDim && side*side*4 < seenPix*2 {
			side *= 2
		}
		t.resetSized(side)
		missing, missingPix = len(seen), seenPix
	} else if missing > 0 && (t.packed+missing > imageAtlasSoftCap || t.packedPix+missingPix > atlasPix*3/4) {
		// A page of small pictures after a 4K one does not need the 4096²
		// atlas the big one grew; start over at the size this frame needs.
		side := initImageAtlasDim
		for side < t.w && side*side*4 < seenPix*2 {
			side *= 2
		}
		t.resetSized(side)
	}
	// A fragmented shelf can be full long before its byte budget is: many
	// diagrams at different sizes leave holes a new image cannot use. Packing
	// it smaller is what a reader sees as a blurred diagram. Start over and
	// repack this frame instead, where only the current images compete for
	// space.
	for pass := 0; pass < 2; pass++ {
		t.downscaled = false
		eachKey(func(d *img.Data, key imageKey) {
			if slot, ok := t.regions[key]; ok {
				// An animation swaps Pix in place and bumps Gen; the region stays,
				// only its pixels are refreshed.
				if slot.gen != d.Gen {
					t.writeRegion(d, slot.r)
					slot.gen = d.Gen
					t.regions[key] = slot
				}
				return
			}
			t.pack(d, key)
		})
		if !t.downscaled || pass == 1 {
			break
		}
		t.reset()
	}
}

// reset empties the atlas and repacks nothing itself; prepare runs again with
// the current display list. Old image pointers are dropped here, so a map that
// visited many zooms does not keep them alive through the regions map.
func (t *imageRenderer) reset() { t.resetSized(t.w) }

// resetSized empties the atlas and, when side differs from the current size,
// shrinks (or grows) the cell so a large page does not pin its texture forever.
func (t *imageRenderer) resetSized(side int) {
	if side != t.w {
		t.pix = make([]byte, side*side*4)
		t.w, t.h = side, side
		t.resized = true
	} else {
		clear(t.pix)
	}
	t.regions = map[imageKey]imageSlot{}
	t.shelf = img.Shelf{W: t.w, H: t.h}
	t.packed = 0
	t.packedPix = 0
	t.dirty = true
	t.dirtyY0, t.dirtyY1 = 0, t.h
}

// uv is a region's sampled bounds, half a texel in from each edge. Without the
// inset a linear sample at the quad's edge reaches the neighbouring atlas entry
// (a different tile, or empty space), which is the dark line a tiled map shows
// on every tile boundary.
func (t *imageRenderer) uv(r img.Region) (u0, v0, u1, v1 float32) {
	u0 = (float32(r.X) + 0.5) / float32(t.w)
	v0 = (float32(r.Y) + 0.5) / float32(t.h)
	u1 = (float32(r.X+r.W) - 0.5) / float32(t.w)
	v1 = (float32(r.Y+r.H) - 0.5) / float32(t.h)
	if u1 < u0 {
		u1 = u0
	}
	if v1 < v0 {
		v1 = v0
	}
	return
}

// keyFor is the atlas key one op asks for: the image, packed so its crop lands
// on the drawn device size.
func (t *imageRenderer) keyFor(op paint.Op) imageKey {
	return t.keyForCrop(op.Src, float64(op.Rect[2]), float64(op.Rect[3]), op.UV)
}

// keyForSize is keyFor for a picture drawn at dw by dh logical pixels with no
// crop, which is what a colour emoji quad has.
func (t *imageRenderer) keyForSize(d *img.Data, dw, dh float64) imageKey {
	return t.keyForCrop(d, dw, dh, [4]float32{0, 0, 1, 1})
}

// keyForCrop packs the part of d the op shows so that its crop lands on the
// drawn device size instead of letting the sampler minify a larger copy. A
// 2:1 bilinear minification reads every other texel and looks blocky; packing
// at 1:1 makes the Go box filter do the reduction, which is smooth.
func (t *imageRenderer) keyForCrop(d *img.Data, dw, dh float64, uv [4]float32) imageKey {
	scale := float64(t.gpu.scale)
	if scale <= 0 {
		scale = 1
	}
	dw *= scale
	dh *= scale
	cw, ch := float64(uv[2]-uv[0]), float64(uv[3]-uv[1])
	if cw <= 0 || ch <= 0 {
		cw, ch = 1, 1
	}
	w := int(math.Round(dw / cw))
	h := int(math.Round(dh / ch))
	if w >= d.W {
		w = d.W
	}
	if h >= d.H {
		h = d.H
	}
	w, h = max(1, w), max(1, h)
	return imageKey{src: d, w: w, h: h}
}

// addOp appends the quad for one bitmap op. prepare has already packed it.
func (t *imageRenderer) addOp(op paint.Op) {
	d := op.Src
	if d == nil {
		return
	}
	key := t.keyFor(op)
	slot, ok := t.regions[key]
	if !ok {
		var r img.Region
		if r, ok = t.pack(d, key); !ok {
			return
		}
		slot = imageSlot{r: r, gen: d.Gen}
	}
	r := slot.r
	u0, v0, u1, v1 := t.uv(r)
	// The op's UV is a crop of the whole image; map it into the packed rect.
	// params.zw holds the near corner and misc.xy the far one, the same layout
	// a glyph quad uses, so the vertex shader needs no change.
	cu0, cv0 := u0, v0
	cu1, cv1 := u1, v1
	uv := op.UV
	alpha := float32(1)
	if op.Color != 0 {
		alpha = float32(op.Color&0xFF) / 255
	}
	t.gpu.instances = append(t.gpu.instances, gpuInstance{
		Rect:    op.Rect,
		Color:   [4]float32{alpha, alpha, alpha, alpha},
		Clip:    clipVec(op.Clip),
		ClipBox: clipVec(op.ClipBox),
		// params.y rounds the bitmap's own crop, which is the op's radius, not
		// its clip radius: map tiles share one rounded clip and must not round
		// each tile, or the four cut corners meeting at a grid point would leave
		// a star-shaped hole. misc.xy is the UV far corner and misc.z the clip.
		Params: [4]float32{5, op.Radius[0], cu0 + uv[0]*(cu1-cu0), cv0 + uv[1]*(cv1-cv0)},
		Misc:   [4]float32{cu0 + uv[2]*(cu1-cu0), cv0 + uv[3]*(cv1-cv0), op.ClipRadius, invertFlag(op.Invert)},
		Rot:    [4]float32{op.Rotate, op.PivotX, op.PivotY, 0},
		Scale:  opScale(op),
	})
}

// invertFlag is the shader's invert switch, in the one free float of a bitmap
// instance.
func invertFlag(on bool) float32 {
	if on {
		return 1
	}
	return 0
}

// pack places d in the atlas at key's size, shrinking further only when the
// space left is smaller. The region is filed under key, which is what the caller
// looked up, and under the size it actually got when that differs.
func (t *imageRenderer) pack(d *img.Data, key imageKey) (img.Region, bool) {
	w, h := key.w, key.h
	origW, origH := w, h
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	x, y, ok := t.shelf.Place(w, h)
	// Grow before downscaling: a sharper image is worth the texture memory.
	for !ok {
		if !t.grow() {
			break
		}
		x, y, ok = t.shelf.Place(w, h)
	}
	if !ok {
		// Still no room: halve the image until it fits, then give up.
		for tries := 0; tries < 4 && !ok; tries++ {
			w, h = max(1, w/2), max(1, h/2)
			x, y, ok = t.shelf.Place(w, h)
		}
		if !ok {
			t.downscaled = true
			return img.Region{}, false
		}
	}
	if w < origW || h < origH {
		t.downscaled = true
	}
	src := d
	if w != d.W || h != d.H {
		src = img.Scale(d, w, h)
	}
	r := img.Region{X: x, Y: y, W: w, H: h}
	t.writeRegion(src, r)
	slot := imageSlot{r: r, gen: d.Gen}
	t.regions[key] = slot
	t.packed++
	t.packedPix += r.W * r.H * 4
	if key.w != w || key.h != h {
		// The atlas was too full for the requested size: the same shrunken copy
		// answers that key too, so nothing repacks it every frame.
		t.regions[imageKey{src: d, w: w, h: h}] = slot
	}
	return r, true
}

// writeRegion copies an image's pixels into an existing atlas rect, scaling when
// the packed rect is smaller than the source.
func (t *imageRenderer) writeRegion(d *img.Data, r img.Region) {
	src := d
	if r.W != d.W || r.H != d.H {
		if t.scaled == nil || t.scaled.W != r.W || t.scaled.H != r.H {
			t.scaled = &img.Data{W: r.W, H: r.H, Pix: make([]byte, r.W*r.H*4)}
		}
		img.ScaleInto(d, t.scaled)
		src = t.scaled
	}
	for row := 0; row < r.H; row++ {
		copy(t.pix[((r.Y+row)*t.w+r.X)*4:], src.Pix[row*src.W*4:(row*src.W+src.W)*4])
	}
	t.markDirty(r.Y, r.Y+r.H)
}

// markDirty records that the rows y0..y1 (exclusive) changed. Any row outside
// the current band widens it to cover both; the atlas is uploaded as one band,
// which is exact for the single-rect case a video frame is and still cheaper
// than the whole texture otherwise.
func (t *imageRenderer) markDirty(y0, y1 int) {
	if !t.dirty {
		t.dirty = true
		t.dirtyY0, t.dirtyY1 = y0, y1
		return
	}
	t.dirtyY0 = min(t.dirtyY0, y0)
	t.dirtyY1 = max(t.dirtyY1, y1)
}

// grow doubles the shorter side of the atlas, moving the packed images across.
// It reports whether the atlas changed.
func (t *imageRenderer) grow() bool {
	if t.w >= maxImageAtlasDim && t.h >= maxImageAtlasDim {
		return false
	}
	nw, nh := t.w, t.h
	switch {
	case nw == nh, nw < nh:
		nw *= 2
	default:
		nh *= 2
	}
	if nw > maxImageAtlasDim {
		nw = maxImageAtlasDim
	}
	if nh > maxImageAtlasDim {
		nh = maxImageAtlasDim
	}
	if nw == t.w && nh == t.h {
		return false
	}

	oldPix, ow := t.pix, t.w
	t.pix = make([]byte, nw*nh*4)
	t.shelf = img.Shelf{W: nw, H: nh}
	t.w, t.h = nw, nh

	regions := make(map[imageKey]imageSlot, len(t.regions))
	for k, slot := range t.regions {
		r := slot.r
		x, y, ok := t.shelf.Place(r.W, r.H)
		if !ok {
			continue // repacked on the next request
		}
		for row := 0; row < r.H; row++ {
			copy(t.pix[((y+row)*nw+x)*4:],
				oldPix[((r.Y+row)*ow+r.X)*4:((r.Y+row)*ow+r.X+r.W)*4])
		}
		slot.r = img.Region{X: x, Y: y, W: r.W, H: r.H}
		regions[k] = slot
	}
	t.regions = regions
	t.resized = true
	t.markDirty(0, nh)
	return true
}

// upload pushes the rows that changed since the last upload. A video frame is
// one rect, so a 640x360 picture moves 0.9 MiB instead of the 16 MiB the whole
// 2048 atlas costs, and the staging copy shrinks with it.
func (t *imageRenderer) upload(g *GPU) error {
	if t.resized {
		if err := t.recreate(g); err != nil {
			return err
		}
		// A fresh texture holds nothing, so the whole atlas has to go.
		t.dirtyY0, t.dirtyY1 = 0, t.h
	}
	if !t.dirty {
		return nil
	}
	t.dirty = false
	y0, y1 := t.dirtyY0, min(t.dirtyY1, t.h)
	if y1 <= y0 {
		return nil
	}
	t.dirtyY0, t.dirtyY1 = 0, 0
	return g.queue.WriteTexture(
		&wgpu.ImageCopyTexture{Texture: t.texture, Origin: wgpu.Origin3D{Y: uint32(y0)}},
		t.pix[y0*t.w*4:y1*t.w*4],
		&wgpu.ImageDataLayout{BytesPerRow: uint32(t.w * 4), RowsPerImage: uint32(y1 - y0)},
		&wgpu.Extent3D{Width: uint32(t.w), Height: uint32(y1 - y0), DepthOrArrayLayers: 1},
	)
}

// recreate rebuilds the image texture at the atlas' current size.
func (t *imageRenderer) recreate(g *GPU) error {
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "image-atlas",
		Size:          wgpu.Extent3D{Width: uint32(t.w), Height: uint32(t.h), DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        gputypes.TextureFormatRGBA8Unorm,
		Usage:         gputypes.TextureUsageTextureBinding | gputypes.TextureUsageCopyDst,
	})
	if err != nil {
		return fmt.Errorf("image atlas texture: %w", err)
	}
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		tex.Release()
		return fmt.Errorf("image atlas view: %w", err)
	}
	if t.view != nil {
		t.view.Release()
	}
	if t.texture != nil {
		t.texture.Release()
	}
	t.texture, t.view = tex, view
	t.resized = false
	return g.rebind()
}

func (t *imageRenderer) release() {
	if t == nil {
		return
	}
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

// ResetImageAtlas asks the next frame to empty and shrink the bitmap atlas to
// the images it draws. The UI calls it when a page's pictures leave the tree.
func (g *GPU) ResetImageAtlas() {
	if g == nil || g.images == nil {
		return
	}
	g.images.forceReset = true
}

// ImageAtlasStats reports the bitmap atlas size, live region count and packed
// pixel count for long-running animation memory monitoring.
func (g *GPU) ImageAtlasStats() (width, height, regions, packedPixels int) {
	if g == nil || g.images == nil {
		return 0, 0, 0, 0
	}
	t := g.images
	return t.w, t.h, len(t.regions), t.packedPix
}
