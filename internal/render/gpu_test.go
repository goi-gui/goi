//go:build !nogpu

package render

import (
	"testing"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/paint"
)

// TestClearColorFollowsTheme guards dark mode: the page behind the components is
// the theme surface, so a light-mode clear would leave a white sheet under a dark
// UI.
func TestClearColorFollowsTheme(t *testing.T) {
	light := &paint.List{Theme: m3.Light()}
	dark := &paint.List{Theme: m3.Dark()}
	if got := clearColor(light); got.R < 0.9 || got.G < 0.9 {
		t.Fatalf("light clear = %+v, want the light surface", got)
	}
	got := clearColor(dark)
	if got.R > 0.2 || got.G > 0.2 || got.B > 0.2 {
		t.Fatalf("dark clear = %+v, want a dark surface", got)
	}
	if got := clearColor(nil); got.A != 1 {
		t.Fatalf("nil list clear = %+v", got)
	}
}

func TestSnapRect(t *testing.T) {
	// A 1dp border on a fractional box used to straddle two rows; snapped, both
	// edges land on whole device pixels.
	got := snapRect([4]float32{196.23438, 113.2, 100.390625, 40}, 1)
	want := [4]float32{196, 113, 101, 40}
	if got != want {
		t.Fatalf("scale 1: got %v want %v", got, want)
	}

	// Edges snap from their absolute position, so neighbouring boxes stay flush.
	a := snapRect([4]float32{10.4, 0, 20, 10}, 1)
	b := snapRect([4]float32{30.4, 0, 20, 10}, 1)
	if a[0]+a[2] != b[0] {
		t.Fatalf("seam: %v then %v", a, b)
	}

	// At 2x the grid is half a logical pixel.
	got = snapRect([4]float32{10.1, 10.3, 5.6, 5}, 2)
	want = [4]float32{10, 10.5, 5.5, 5}
	if got != want {
		t.Fatalf("scale 2: got %v want %v", got, want)
	}
}

// TestImageAtlasUpdatesInPlace is the regression test for an animation that
// filled the atlas: a frame whose generation changed must reuse its region, not
// pack a new one.
func TestImageAtlasUpdatesInPlace(t *testing.T) {
	const size = 64
	at := newTestImageRenderer(size)
	d := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	list := &paint.List{Ops: []paint.Op{{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 8, 8}}}}
	at.prepare(list)
	if len(at.regions) != 1 {
		t.Fatalf("regions after the first frame = %d", len(at.regions))
	}
	for i := 0; i < 50; i++ {
		d.Pix[0] = byte(i)
		d.Gen++
		at.prepare(list)
	}
	if len(at.regions) != 1 {
		t.Fatalf("regions after 50 frames = %d, want the one the image already owns", len(at.regions))
	}
	if !at.dirty {
		t.Fatal("the new frame was not marked for upload")
	}
}

// newTestImageRenderer is an atlas with no GPU, at 1x, for the packing logic.
func newTestImageRenderer(size int) *imageRenderer {
	return &imageRenderer{
		w: size, h: size,
		pix:     make([]byte, size*size*4),
		shelf:   img.Shelf{W: size, H: size},
		regions: map[imageKey]imageSlot{},
		gpu:     &GPU{scale: 1},
	}
}

// TestSmallImageIsPackedAtItsDrawnSize is the graininess guard: a 512px picture
// drawn at 30dp must not be minified by a bilinear sampler, which reads every
// other texel at 2:1 and looks blocky. It is box-filtered down to the drawn
// device size instead, so the sampler runs at 1:1.
func TestSmallImageIsPackedAtItsDrawnSize(t *testing.T) {
	at := newTestImageRenderer(1024)
	d := &img.Data{W: 512, H: 512, Pix: make([]byte, 512*512*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 30, 30}}
	list := &paint.List{Ops: []paint.Op{op}}
	at.prepare(list)

	key := at.keyFor(op)
	if key.w != 30 || key.h != 30 {
		t.Fatalf("packed at %dx%d, want 30x30 (the drawn 30dp)", key.w, key.h)
	}
	slot, ok := at.regions[key]
	if !ok || slot.r.W != 30 {
		t.Fatalf("region = %+v, ok = %v", slot.r, ok)
	}

	// A bigger copy of the same picture keeps its own, sharper entry instead of
	// reusing the small one.
	big := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 256, 256}}
	at.prepare(&paint.List{Ops: []paint.Op{big}})
	if got := at.keyFor(big).w; got != 256 {
		t.Fatalf("large entry packed at %d, want the drawn 256", got)
	}
	if len(at.regions) != 2 {
		t.Fatalf("regions = %d, want one per drawn size", len(at.regions))
	}

	// The pack follows device pixels, so a 30dp picture at 2x is 60px.
	at.gpu.scale = 2
	if got := at.keyFor(op).w; got != 60 {
		t.Fatalf("at 2x packed at %d, want 60", got)
	}

	// A picture smaller than its quad is never upscaled: the sampler does that.
	small := &img.Data{W: 16, H: 16, Pix: make([]byte, 16*16*4)}
	at.gpu.scale = 1
	if got := at.keyForSize(small, 100, 100).w; got != 16 {
		t.Fatalf("small source packed at %d, want its own 16", got)
	}
}

// TestPackedImageReusesItsEntry guards a repack every frame: an image that did
// not fit at its requested size is filed under that request too, so the next
// frame finds it instead of scaling and copying it again.
func TestPackedImageReusesItsEntry(t *testing.T) {
	at := newTestImageRenderer(64)
	d := &img.Data{W: 200, H: 200, Pix: make([]byte, 200*200*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 100, 100}}
	// Ask for a size the tiny atlas cannot hold, so pack shrinks it.
	key := at.keyFor(op)
	if _, ok := at.pack(d, key); !ok {
		t.Fatal("pack failed")
	}
	before := len(at.regions)
	at.prepare(&paint.List{Ops: []paint.Op{op}})
	if len(at.regions) != before {
		t.Fatalf("regions grew from %d to %d: the shrunken copy was not reused", before, len(at.regions))
	}
}

// TestAtlasUploadsOnlyTheChangedBand is the video path's cost guard: a frame
// that touches one rect must mark that band, not the whole 2048-row atlas.
func TestAtlasUploadsOnlyTheChangedBand(t *testing.T) {
	at := newTestImageRenderer(256)
	d := &img.Data{W: 64, H: 64, Pix: make([]byte, 64*64*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 64, 64}}
	at.prepare(&paint.List{Ops: []paint.Op{op}})
	slot := at.regions[at.keyFor(op)]
	if !at.dirty {
		t.Fatal("the first pack did not mark the atlas dirty")
	}
	if at.dirtyY0 != slot.r.Y || at.dirtyY1 != slot.r.Y+slot.r.H {
		t.Fatalf("dirty band = %d..%d, want the packed rect %d..%d",
			at.dirtyY0, at.dirtyY1, slot.r.Y, slot.r.Y+slot.r.H)
	}
	if at.dirtyY1-at.dirtyY0 >= at.h {
		t.Fatal("a single 64px image marked the whole atlas")
	}

	// A later frame reuses the rect and marks the same band again, never more.
	at.dirtyY0, at.dirtyY1 = 0, 0
	at.dirty = false
	for i := 0; i < 5; i++ {
		d.Pix[0] = byte(i)
		d.Gen++
		at.prepare(&paint.List{Ops: []paint.Op{op}})
	}
	if at.dirtyY0 != slot.r.Y || at.dirtyY1 != slot.r.Y+slot.r.H {
		t.Fatalf("after 5 frames the band = %d..%d, want %d..%d",
			at.dirtyY0, at.dirtyY1, slot.r.Y, slot.r.Y+slot.r.H)
	}
}

// TestAtlasScratchIsReused guards the per-frame allocation: a frame that has to
// be scaled down must scale into the same buffer every time.
func TestAtlasScratchIsReused(t *testing.T) {
	// A picture far larger than the atlas cap is packed down, which is the path
	// a big video frame takes when the atlas is small.
	at := newTestImageRenderer(128)
	d := &img.Data{W: 400, H: 400, Pix: make([]byte, 400*400*4)}
	// Drawn small, so the atlas key shrinks the copy and every later frame is
	// written through the scaled path — exactly what a video does.
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 20, 20}}
	list := &paint.List{Ops: []paint.Op{op}}
	at.prepare(list)
	// The first pack scales into a fresh copy; every frame after it goes through
	// writeRegion, which is the path a video takes.
	d.Gen++
	at.prepare(list)
	first := at.scaled
	if first == nil {
		t.Skip("the atlas kept the source size, nothing to scale")
	}
	for i := 0; i < 5; i++ {
		d.Gen++
		at.prepare(list)
	}
	if at.scaled != first {
		t.Fatal("the scale scratch was reallocated on a later frame")
	}
}

// BenchmarkVideoFrameWrite is the per-frame cost of one decoded video frame
// landing in the atlas: the scale into the scratch and the row copy.
func BenchmarkVideoFrameWrite(b *testing.B) {
	at := newTestImageRenderer(2048)
	src := &img.Data{W: 1280, H: 720, Pix: make([]byte, 1280*720*4)}
	// Drawn at 550dp, which is where the atlas key halves the copy twice.
	op := paint.Op{Kind: paint.Bitmap, Src: src, Rect: [4]float32{0, 0, 550, 310}}
	list := &paint.List{Ops: []paint.Op{op}}
	at.prepare(list)
	slot := at.regions[at.keyFor(op)]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		src.Gen++
		at.writeRegion(src, slot.r)
	}
}

// TestSamplesFallBackInOrder pins the fallback chain: a device that refuses the
// requested count still draws at four, and one that refuses that draws without
// multisampling rather than failing the frame.
func TestSamplesFallBackInOrder(t *testing.T) {
	cases := map[int][]int{
		8: {8, 4, 1},
		4: {4, 1},
		2: {2, 1},
		1: {1},
	}
	for want, order := range cases {
		got := samplesTryOrder(want)
		if len(got) != len(order) {
			t.Fatalf("%d: %v, want %v", want, got, order)
		}
		for i := range order {
			if got[i] != order[i] {
				t.Fatalf("%d: %v, want %v", want, got, order)
			}
		}
	}
}

// TestTurnedFillIsNotSnapped is the spline fix: a chart draws a curve as small
// turned quads, and snapping each one to the pixel grid turned its joins into a
// staircase. An upright box still snaps, so borders stay crisp.
func TestTurnedFillIsNotSnapped(t *testing.T) {
	op := paint.Op{Rect: [4]float32{10.4, 20.6, 30.5, 2.4}}
	if got := instanceRect(op, 1); got != [4]float32{10, 21, 31, 2} {
		t.Fatalf("upright rect = %v, want the snapped box", got)
	}
	op.Rotate = 0.5
	if got := instanceRect(op, 1); got != op.Rect {
		t.Fatalf("turned rect = %v, want the exact box", got)
	}
}

// TestBitmapRoundsItselfFromItsRadius keeps the map's tile rounding honest: the
// bitmap's own corner comes from the op's Radius, and ClipRadius only rounds
// the shared clip. Using the clip radius for both cut a star out of every tile
// grid point.
func TestBitmapRoundsItselfFromItsRadius(t *testing.T) {
	at := newTestImageRenderer(64)
	d := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	op := paint.Op{
		Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 8, 8},
		Radius: [4]float32{2, 2, 2, 2}, ClipRadius: 4,
	}
	at.prepare(&paint.List{Ops: []paint.Op{op}})
	at.addOp(op)
	inst := at.gpu.instances[len(at.gpu.instances)-1]
	if inst.Params[1] != 2 {
		t.Fatalf("bitmap radius = %v, want the op's 2", inst.Params[1])
	}
	if inst.Misc[2] != 4 {
		t.Fatalf("clip radius = %v, want 4", inst.Misc[2])
	}
}

// TestBitmapInvertFlag checks the map tile dark-mode flag: the invert
// flag must reach the one free float of the bitmap instance that the shader
// reads.
func TestBitmapInvertFlag(t *testing.T) {
	at := newTestImageRenderer(64)
	d := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 8, 8}, Invert: true}
	at.prepare(&paint.List{Ops: []paint.Op{op}})
	at.addOp(op)
	inst := at.gpu.instances[len(at.gpu.instances)-1]
	if inst.Misc[3] != 1 {
		t.Fatalf("invert flag = %v, want 1", inst.Misc[3])
	}
}

// TestImageAtlasStartsOverWhenFull is the map's scratch guard: old zoom levels
// used to fill the atlas, so new tiles were packed smaller (blurry) and bled
// into their neighbours. The atlas now drops the old regions and repacks the
// current frame.
func TestImageAtlasStartsOverWhenFull(t *testing.T) {
	at := newTestImageRenderer(64)
	old := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	at.prepare(&paint.List{Ops: []paint.Op{{Kind: paint.Bitmap, Src: old, Rect: [4]float32{0, 0, 8, 8}}}})
	at.packed = imageAtlasSoftCap

	fresh := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: fresh, Rect: [4]float32{0, 0, 8, 8}}
	at.prepare(&paint.List{Ops: []paint.Op{op}})
	if len(at.regions) != 1 {
		t.Fatalf("atlas kept %d regions, want only the current image", len(at.regions))
	}
	if _, ok := at.regions[at.keyFor(op)]; !ok {
		t.Fatal("the current image was not repacked")
	}
}

// TestImageUVsAreInset checks the half-texel inset that stops a linear sample at
// a tile edge from reading the neighbouring atlas entry.
func TestImageUVsAreInset(t *testing.T) {
	at := newTestImageRenderer(64)
	d := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 8, 8}, UV: [4]float32{0, 0, 1, 1}}
	at.prepare(&paint.List{Ops: []paint.Op{op}})
	at.addOp(op)
	inst := at.gpu.instances[len(at.gpu.instances)-1]
	want0 := float32(0.5) / 64
	want1 := float32(7.5) / 64
	if inst.Params[2] != want0 || inst.Misc[0] != want1 {
		t.Fatalf("uv = %v..%v, want %v..%v", inst.Params[2], inst.Misc[0], want0, want1)
	}
}

// TestImageAtlasForceResetShrinksToTheCurrentFrame covers a page switch: the
// old page's regions must not keep their decoded bitmaps and the atlas texture
// must shrink back to what the new page draws.
func TestImageAtlasForceResetShrinksToTheCurrentFrame(t *testing.T) {
	at := newTestImageRenderer(1024)
	old := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	oldOp := paint.Op{Kind: paint.Bitmap, Src: old, Rect: [4]float32{0, 0, 8, 8}}
	at.prepare(&paint.List{Ops: []paint.Op{oldOp}})
	if _, ok := at.regions[at.keyFor(oldOp)]; !ok {
		t.Fatal("the first image was not packed")
	}

	fresh := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	freshOp := paint.Op{Kind: paint.Bitmap, Src: fresh, Rect: [4]float32{0, 0, 8, 8}}
	g := &GPU{images: at}
	g.ResetImageAtlas()
	at.prepare(&paint.List{Ops: []paint.Op{freshOp}})
	if _, ok := at.regions[at.keyFor(oldOp)]; ok {
		t.Fatal("the hidden page's image stayed in the atlas")
	}
	if _, ok := at.regions[at.keyFor(freshOp)]; !ok {
		t.Fatal("the current image was not repacked")
	}
	if at.w != initImageAtlasDim || at.h != initImageAtlasDim {
		t.Fatalf("atlas = %dx%d, want %d after shrinking", at.w, at.h, initImageAtlasDim)
	}
}

// TestImageAtlasResetsByPixels covers large images: 128 small regions can fit
// where a couple of full-page diagrams cannot, so the atlas must start over
// when the pixel budget, not just the region count, is full.
func TestImageAtlasResetsByPixels(t *testing.T) {
	at := newTestImageRenderer(64)
	at.packedPix = maxImageAtlasDim * maxImageAtlasDim * 4 * 3 / 4
	d := &img.Data{W: 8, H: 8, Pix: make([]byte, 8*8*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 8, 8}}
	at.prepare(&paint.List{Ops: []paint.Op{op}})
	if _, ok := at.regions[at.keyFor(op)]; !ok {
		t.Fatal("the current image was not repacked after the pixel reset")
	}
	if at.packedPix >= maxImageAtlasDim*maxImageAtlasDim*4*3/4 {
		t.Fatalf("packedPix = %d, want the reset budget", at.packedPix)
	}
}

// TestLargeImageGrowsInsteadOfDownscaling: an image larger than the starting
// atlas grows the texture, rather than being halved to fit. A downscale here is
// the blurred first frame a large Mermaid diagram used to show.
func TestLargeImageGrowsInsteadOfDownscaling(t *testing.T) {
	at := newTestImageRenderer(512)
	d := &img.Data{W: 1000, H: 200, Pix: make([]byte, 1000*200*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 1000, 200}}
	list := &paint.List{Ops: []paint.Op{op}}
	at.prepare(list)
	key := at.keyFor(op)
	slot, ok := at.regions[key]
	if !ok {
		t.Fatalf("no region for %dx%d", key.w, key.h)
	}
	if slot.r.W != 1000 || slot.r.H != 200 {
		t.Fatalf("packed at %dx%d, want the full 1000x200", slot.r.W, slot.r.H)
	}
}

// TestBorderAlphaIsSeparateFromWidth: a border colour carries its own opacity,
// and the width stays in the fourth component the shader reads as .w.
func TestBorderAlphaIsSeparateFromWidth(t *testing.T) {
	v := borderVec(0x11223380, 2)
	if v[3] != 2 {
		t.Fatalf("border width = %v, want 2", v[3])
	}
	if got, want := borderAlpha(0x11223380), float32(0x80)/255; got != want {
		t.Fatalf("border alpha = %v, want %v", got, want)
	}
	if borderAlpha(0) != 0 {
		t.Fatal("a zero border colour has alpha")
	}
}

// TestIconTextureIsPrefiltered: a 96px rasterized SVG drawn at 20dp is packed
// at the drawn size, not left at 96 or a 2x copy for the sampler to alias.
func TestIconTextureIsPrefiltered(t *testing.T) {
	at := newTestImageRenderer(512)
	d := &img.Data{W: 96, H: 96, Pix: make([]byte, 96*96*4)}
	op := paint.Op{Kind: paint.Bitmap, Src: d, Rect: [4]float32{0, 0, 20, 20}}
	if got := at.keyFor(op).w; got != 20 {
		t.Fatalf("icon packed at %d, want the drawn 20", got)
	}
}

// TestAtlasCropPacksAtItsDrawnSize: a cover crop must scale the whole source so
// the visible crop lands on the drawn size, not stretch the crop to the quad.
func TestAtlasCropPacksAtItsDrawnSize(t *testing.T) {
	at := newTestImageRenderer(1024)
	d := &img.Data{W: 1000, H: 500, Pix: make([]byte, 1000*500*4)}
	op := paint.Op{
		Kind: paint.Bitmap, Src: d,
		Rect: [4]float32{0, 0, 100, 100},
		UV:   [4]float32{0.25, 0, 0.75, 1},
	}
	if key := at.keyFor(op); key.w != 200 || key.h != 100 {
		t.Fatalf("packed at %dx%d, want the 200x100 source holding the 100x100 crop", key.w, key.h)
	}
}
