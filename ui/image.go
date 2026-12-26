package ui

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/img"
	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/render"
	"github.com/goi-gui/goi/internal/svg"
	"github.com/goi-gui/goi/internal/tree"
)

// maxDecodedImageDim caps a decoded picture's longest side. A 12-megapixel
// photo shown in a 400dp box does not need its 4288 source pixels, and the
// extra RGBA copy is tens of megabytes for pixels no screen shows. The renderer
// scales into the atlas anyway; this keeps the source from outliving its use.
const maxDecodedImageDim = 2048

// defaultImageBudget is how many decoded image bytes the cache may hold. A
// picture is reloaded when it comes back; keeping a session's whole history is
// what makes a long-running app grow without bound.
const defaultImageBudget = 64 << 20

// svgCacheBudget is the same for rasterized SVG bitmaps.
const svgCacheBudget = 8 << 20

// capDecoded shrinks a bitmap whose longest side is over the cap.
func capDecoded(d *img.Data) *img.Data {
	if d == nil || (d.W <= maxDecodedImageDim && d.H <= maxDecodedImageDim) {
		return d
	}
	scale := float64(maxDecodedImageDim) / float64(max(d.W, d.H))
	w, h := max(1, int(float64(d.W)*scale)), max(1, int(float64(d.H)*scale))
	return img.Scale(d, w, h)
}

// assetScheme marks a src that lives in the design's asset container: the
// directory LoadWindow read the design from, or an embedded FS passed with
// RegisterAssets.
const assetScheme = "goi://"

// isRemoteSrc reports whether src is an absolute http(s) URL rather than a local
// one.
func isRemoteSrc(src string) bool {
	s := strings.ToLower(src)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// isAssetSrc reports whether src names a file inside the design's container.
func isAssetSrc(src string) bool { return strings.HasPrefix(src, assetScheme) }

// readSrc returns the bytes behind a local src. `goi://path` reads the design's
// asset container; anything else is a path on this machine, relative to the
// working directory or absolute. Remote URLs never reach here: they are fetched
// in the background.
func (a *App) readSrc(src string) ([]byte, error) {
	if isPickSrc(src) {
		if b, ok := a.picked[src]; ok {
			return b, nil
		}
		if b, ok := platform.DroppedFile(src); ok {
			return b, nil
		}
		return nil, fmt.Errorf("%s: not picked this session", src)
	}
	if isAssetSrc(src) {
		if a.assets == nil {
			return nil, fmt.Errorf("%s: no asset container", src)
		}
		return fs.ReadFile(a.assets, path.Clean(strings.TrimPrefix(src, assetScheme)))
	}
	return os.ReadFile(src)
}

// loadImages fills in every Image and SVG element in a freshly built tree.
// Local files are read and decoded here, on the UI goroutine, because they are
// small and the result is needed for the first frame; decoding is cached by src,
// so a hot reload does not decode again and a failed file is not retried every
// frame.
//
// A remote src is not read here: the node is marked Loading and the fetch runs
// in the background, so a slow host cannot hold up the window. The placeholder
// breathes until the bitmap lands.
//
// A src written as an expression (`src: team.badge`) has no value yet at this
// point, so syncImages picks it up once the expression pass has run.
func (a *App) loadImages(tr *tree.Tree) {
	if tr == nil {
		return
	}
	a.hasSVG = false
	a.hasSVGAnim = false
	a.hasImages = false
	a.hasMarkdown = false
	a.hasMermaid = false
	a.hasMaps = false
	a.hasShaders = false
	a.releaseShaderStates()
	a.hasModels = false
	a.modelStates = nil
	a.models = nil
	for _, n := range tr.All() {
		if _, ok := n.(*tree.Markdown); ok {
			a.hasMarkdown = true
		}
		if _, ok := n.(*tree.Mermaid); ok {
			a.hasMermaid = true
		}
		if _, ok := n.(*tree.Map); ok {
			a.hasMaps = true
		}
		if _, ok := n.(*tree.Shader); ok {
			a.hasShaders = true
		}
		if _, ok := n.(*tree.Model3D); ok {
			a.hasModels = true
		}
		if s, ok := n.(*tree.SVG); ok {
			a.hasSVG = true
			if shownInTree(s) && !a.lazyDeferred(s) {
				a.loadSVG(s)
			}
			continue
		}
		im, ok := n.(*tree.Image)
		if !ok {
			continue
		}
		a.hasImages = true
		if shownInTree(im) && !a.lazyDeferred(im) {
			a.loadImage(im, im.Src.Get())
		}
	}
	a.seenStructure = tr.StructureVersion()
}

// beginImageFade keeps the outgoing bitmap when the new one replaces it, so
// paint can crossfade the two. A first load has nothing to fade from.
func beginImageFade(im *tree.Image) {
	if d := im.CrossfadeSrc.Get(); d > 0 && im.Data != nil {
		im.Fade.Begin(im.Data, d)
	}
}

// beginSVGFade is beginImageFade for a rasterized SVG.
func beginSVGFade(n *tree.SVG) {
	if d := n.CrossfadeSrc.Get(); d > 0 && n.Data != nil {
		n.Fade.Begin(n.Data, d)
	}
}

// loadImage gives one node the bitmap behind src: from the cache when it has
// been decoded before, from disk on the UI goroutine, or from the network in the
// background. It records the src it loaded, which is how syncImages notices a
// later change.
func (a *App) loadImage(im *tree.Image, src string) {
	im.NoFile = false
	im.NoRetry = false
	im.RenderedSrc = src
	if src == "" {
		return
	}
	if isRemoteSrc(src) {
		a.loadRemoteImage(im, src)
		return
	}
	// A non-default HDR exposure/tone-map needs the linear source, so bypass
	// the tone-mapped bitmap cache and read/decode the file for this node.
	if im.Exposure.Get() != 0 || (im.ToneMap.Get() != "" && im.ToneMap.Get() != "aces") {
		if b, err := a.readSrc(src); err == nil && img.IsHDR(b) {
			a.loadImageHDR(im, src, b)
			return
		}
	}
	d, cached := a.images[src]
	if !cached {
		b, err := a.readSrc(src)
		if err != nil {
			im.LoadErr = err
			return
		}
		if img.IsHDR(b) {
			a.loadImageHDR(im, src, b)
			return
		}
		im.HDR = nil
		im.RenderedExposure, im.RenderedToneMap = 0, ""
		var anim *img.Anim
		if d, anim, err = img.DecodeAnimated(b); err != nil {
			im.LoadErr = fmt.Errorf("%s: %w", src, err)
			return
		}
		if anim == nil {
			d = capDecoded(d)
		}
		a.cacheImage(src, d, anim)
	}
	anim := a.anims[src]
	beginImageFade(im)
	animData(im, d, anim)
	if a.imageTries != nil {
		delete(a.imageTries, im)
	}
	if anim != nil {
		a.hasAnim = true
	}
}

// loadImageHDR decodes a Radiance HDR file into linear pixels kept on the node
// and tone-maps them with the element's exposure/toneMap props. The linear copy
// stays so changing those props later re-tones without re-reading the file.
func (a *App) loadImageHDR(im *tree.Image, src string, data []byte) {
	h, err := img.DecodeHDR(data)
	if err != nil {
		im.LoadErr = fmt.Errorf("%s: %w", src, err)
		return
	}
	im.HDR = h
	im.LoadErr = nil
	a.applyImageHDR(im)
	im.RenderedSrc = src
}

func (a *App) applyImageHDR(im *tree.Image) {
	if im == nil || im.HDR == nil {
		return
	}
	exp := im.Exposure.Get()
	tm := im.ToneMap.Get()
	if tm == "" {
		tm = "aces"
	}
	d, err := im.HDR.ToneMap(img.HDRDecodeOptions{Exposure: exp, ToneMap: tm})
	if err != nil {
		im.LoadErr = err
		return
	}
	d = capDecoded(d)
	im.LoadErr = nil
	beginImageFade(im)
	im.Data = d
	im.Anim = nil
	im.RenderedExposure = exp
	im.RenderedToneMap = tm
	im.Base().MarkDirty(tree.DirtyPaint)
}

// syncImages loads a src that an expression or Go changed after the build. It
// runs once per frame and only walks the tree while the design has an Image or a
// frame is pending.
//
// A row built by `for ... range` over bridge data is the case that needs it: the
// build made the row before the data arrived, so it saw neither an Image nor a
// src, and the picture would stay a placeholder. A pending frame is what a row
// rebuild leaves behind, which is why the walk cannot trust the flag from the
// build alone.
func (a *App) syncImages() {
	if a.win == nil || a.win.tree == nil || (!a.hasImages && a.win.tree.StructureVersion() == a.seenStructure) {
		return
	}
	// The walk sees every node, so it also maintains the flag: a rebuilt row may
	// be the first Image in the design, and one removed leaves no reason to walk.
	a.hasImages = false
	if a.nextShownImages == nil {
		a.nextShownImages = map[*img.Data]bool{}
	} else {
		clear(a.nextShownImages)
	}
	next := a.nextShownImages
	a.win.tree.Walk(func(n tree.Node) {
		im, ok := n.(*tree.Image)
		if !ok {
			return
		}
		a.hasImages = true
		if !shownInTree(im) {
			a.releaseImage(im)
			return
		}
		if im.Data != nil {
			next[im.Data] = true
		}
		if im.Fade.Active && im.Fade.Prev != nil {
			next[im.Fade.Prev] = true
		}
		if a.lazyDeferred(im) {
			return
		}
		src := im.Src.Get()
		if src == im.RenderedSrc {
			if im.HDR != nil && !im.NoFile {
				tm := im.ToneMap.Get()
				if tm == "" {
					tm = "aces"
				}
				if im.RenderedExposure != im.Exposure.Get() || im.RenderedToneMap != tm {
					a.applyImageHDR(im)
					if im.Data != nil {
						next[im.Data] = true
					}
					return
				}
			}
			if im.Data != nil || im.Loading || src == "" || im.NoFile {
				return
			}
			// The bitmap went missing without a new src: an eviction that ran
			// after this walk visited the node, or a decode that failed. Retry
			// a few times; otherwise one bad read leaves a blank element until
			// the design changes its src.
			if a.imageTries == nil {
				a.imageTries = map[*tree.Image]int{}
			}
			if a.imageTries[im] >= 3 {
				im.NoRetry = true
				return
			}
			a.imageTries[im]++
			im.RenderedSrc = ""
		} else {
			delete(a.imageTries, im)
		}
		a.loadImage(im, src)
		if im.Data != nil {
			next[im.Data] = true
		}
		if im.Fade.Active && im.Fade.Prev != nil {
			next[im.Fade.Prev] = true
		}
		// A new bitmap may be a different size, and a design that declares no
		// width or height takes the picture's.
		im.Base().MarkDirty(tree.DirtyLayout)
	})
	a.finishShownImages(next)
}

// releaseImage drops a hidden node's bitmap and animation state. The cache
// entry is dropped by finishShownImages once no shown element uses it, so the
// next visit decodes from the disk cache instead of holding the hidden page's
// pixels in memory.
func (a *App) releaseImage(im *tree.Image) bool {
	if im == nil || im.NoFile {
		return false // a bitmap Go supplied has no src to reload from
	}
	changed := im.Data != nil || im.Anim != nil || im.HDR != nil ||
		im.Fade.Active || im.Fade.Prev != nil || im.RenderedSrc != "" ||
		im.Loading || im.LoadErr != nil || im.Frame != 0 || im.AnimTime != 0 || im.AnimDone ||
		im.RenderedExposure != 0 || im.RenderedToneMap != ""
	if !changed {
		return false
	}
	im.Data, im.Anim, im.HDR = nil, nil, nil
	im.Fade = tree.SrcFade{}
	im.RenderedSrc = ""
	im.RenderedExposure, im.RenderedToneMap = 0, ""
	im.Frame, im.AnimTime, im.AnimDone = 0, 0, false
	im.Loading = false
	im.LoadErr = nil
	im.NoRetry = false
	delete(a.imageTries, im)
	return true
}

// finishShownImages compares the set of bitmaps drawn this frame with the last
// one. A picture whose visible page went away makes the image atlas start over
// and lets the cache release everything no shown element uses, even when the
// LRU still has room; returning decodes it from the disk cache again.
func (a *App) finishShownImages(next map[*img.Data]bool) {
	old := a.shownImages
	lost, lostCount := false, 0
	for d := range old {
		if !next[d] {
			lost = true
			lostCount++
		}
	}
	a.shownImages = next
	// Clear the previous map right away: it holds *img.Data keys, and keeping
	// it until the next pass would pin the hidden page's bitmaps when the loop
	// goes idle.
	clear(old)
	a.nextShownImages = old
	if !lost {
		return
	}
	a.imageAtlasDirty = true
	a.reclaimHeap(a.dropUnusedImages(), lostCount)
}

// dropUnusedImages removes decoded pictures no shown Image element uses and
// returns the byte count released. Map tiles have their own map and order, so
// a hidden gallery never drops them.
func (a *App) dropUnusedImages() int {
	inUse := a.imageSrcsInUse()
	freed := 0
	order := a.imageOrder[:0]
	for _, src := range a.imageOrder {
		if inUse[src] {
			order = append(order, src)
			continue
		}
		if d, ok := a.images[src]; ok {
			a.imageBytes -= len(d.Pix)
			img.ForgetAverage(d)
			delete(a.images, src)
			freed += len(d.Pix)
		}
		if anim, ok := a.anims[src]; ok {
			a.imageBytes -= animBytes(anim)
			delete(a.anims, src)
			freed += animBytes(anim)
		}
		a.invalidateImage(src)
	}
	a.imageOrder = order
	if a.imageBytes < 0 {
		a.imageBytes = 0
	}
	return freed
}

// flushImageAtlasReset hands a pending atlas start-over to the GPU. A headless
// test has no renderer, so the flag is simply cleared there.
func (a *App) flushImageAtlasReset() {
	if !a.imageAtlasDirty {
		return
	}
	a.imageAtlasDirty = false
	d, ok := a.driver.(*gpuDriver)
	if !ok || d == nil || d.gpu == nil {
		return
	}
	if g, ok := d.gpu.(*render.GPU); ok {
		g.ResetImageAtlas()
	}
}

// animData gives an animated node its own bitmap, so two elements with the same
// src advance independently instead of swapping one shared Pix.
func animData(im *tree.Image, d *img.Data, anim *img.Anim) {
	im.Anim = anim
	im.Frame, im.AnimTime, im.AnimDone = 0, 0, false
	im.Data = d
	if anim == nil || len(anim.Frames) == 0 {
		return
	}
	im.Data = &img.Data{W: anim.W, H: anim.H, Pix: anim.Frames[0].Pix}
}

// cacheImage stores a decoded bitmap for src, and its animation when it has
// one. The cache is a byte-budgeted LRU: a long session that shows many images
// would otherwise keep every one of them decoded forever.
func (a *App) cacheImage(src string, d *img.Data, anim *img.Anim) {
	if a.images == nil {
		a.images = map[string]*img.Data{}
	}
	if old, ok := a.images[src]; ok {
		a.imageBytes -= len(old.Pix)
		img.ForgetAverage(old)
		if oldAnim, ok := a.anims[src]; ok {
			a.imageBytes -= animBytes(oldAnim)
			delete(a.anims, src)
		}
	} else {
		a.imageOrder = append(a.imageOrder, src)
	}
	a.images[src] = d
	a.imageBytes += len(d.Pix)
	if anim != nil {
		if a.anims == nil {
			a.anims = map[string]*img.Anim{}
		}
		a.anims[src] = anim
		a.imageBytes += animBytes(anim)
	}
	a.evictImages()
}

// cacheTile stores one map tile. Tiles keep their own byte budget, so a pan
// across many zooms cannot push the design's pictures out of the image cache.
func (a *App) cacheTile(url string, d *img.Data) {
	if a.images == nil {
		a.images = map[string]*img.Data{}
	}
	if old, ok := a.images[url]; ok {
		a.mapBytes -= len(old.Pix)
	} else {
		a.mapKeys = append(a.mapKeys, url)
	}
	a.images[url] = d
	a.mapBytes += len(d.Pix)
}

// animBytes is the pixels one animation holds.
func animBytes(a *img.Anim) int {
	n := 0
	for _, f := range a.Frames {
		n += len(f.Pix)
	}
	return n
}

// evictImages drops the oldest decoded pictures once the cache is over its
// budget. A node using an evicted src is cleared and reloaded on the next frame
// (from disk, or from the network when the src is remote).
func (a *App) evictImages() {
	budget := a.imageBudget
	if budget <= 0 {
		budget = defaultImageBudget
	}
	// A picture an element is showing cannot be dropped, or a page that needs
	// more than the budget would reload every frame. Only unused ones leave; the
	// visible set may sit above the budget until it scrolls away.
	// The in-use set is built once: walking the tree per candidate would scan
	// it hundreds of times in one sweep when most pictures are still shown.
	inUse := a.imageSrcsInUse()
	tries := 0
	for a.imageBytes > budget && len(a.imageOrder) > 0 && tries < len(a.imageOrder) {
		src := a.imageOrder[0]
		a.imageOrder = a.imageOrder[1:]
		if inUse[src] {
			a.imageOrder = append(a.imageOrder, src)
			tries++
			continue
		}
		tries = 0
		d, ok := a.images[src]
		if !ok {
			continue
		}
		a.imageBytes -= len(d.Pix)
		img.ForgetAverage(d)
		if anim, ok := a.anims[src]; ok {
			a.imageBytes -= animBytes(anim)
			delete(a.anims, src)
		}
		delete(a.images, src)
		a.invalidateImage(src)
	}
}

// imageSrcsInUse lists the srcs an Image element is still showing.
func (a *App) imageSrcsInUse() map[string]bool {
	inUse := make(map[string]bool)
	if a.win == nil || a.win.tree == nil {
		return inUse
	}
	a.win.tree.Walk(func(n tree.Node) {
		if im, ok := n.(*tree.Image); ok && im.RenderedSrc != "" && !im.NoFile && shownInTree(im) {
			inUse[im.RenderedSrc] = true
		}
	})
	return inUse
}

// invalidateImage clears the nodes that show src, so the memory is really
// released and the next sync loads the picture again.
func (a *App) invalidateImage(src string) {
	if a.win == nil || a.win.tree == nil {
		return
	}
	a.win.tree.Walk(func(n tree.Node) {
		im, ok := n.(*tree.Image)
		if !ok || im.RenderedSrc != src {
			return
		}
		im.Data, im.Anim, im.HDR = nil, nil, nil
		im.RenderedExposure, im.RenderedToneMap = 0, ""
		im.RenderedSrc = ""
		im.Base().MarkDirty(tree.DirtyPaint)
	})
	a.needsFrame = true
}

// svgColor normalises a design colour for the rasterizer. SVG colours have no
// alpha channel, so 0 means "the design named none" and gets black; the alpha of
// a real colour becomes drawing opacity.
func svgColor(color uint32) uint32 {
	if color == 0 {
		return 0x000000FF
	}
	return color
}

// svgKey identifies a rasterized SVG: the same file in the same colour is one
// bitmap on the GPU atlas, however many nodes use it.
type svgKey struct {
	src   string
	color uint32
}

// loadSVG rasterizes one SVG node. A document set from Go wins over `src`, and
// an empty src leaves the node as it is.
func (a *App) loadSVG(n *tree.SVG) {
	if n.InlineGen > 0 {
		a.renderSVGData(n, n.Inline, n.Color.Get())
		return
	}
	if src := n.Src.Get(); src != "" {
		a.renderSVG(n, src, n.Color.Get())
	}
}

// renderSVGData rasterizes SVG source held in Go. It is not cached: the bytes
// belong to one node, and a set arrives once, not once per frame.
func (a *App) renderSVGData(n *tree.SVG, b []byte, color uint32) {
	n.RenderedGen = n.InlineGen
	n.RenderedColor = color
	n.LoadErr = nil
	n.Loading = false
	source, err := svg.Parse(b)
	if err != nil {
		n.Data = nil
		n.LoadErr = err
		return
	}
	n.IntrinsicW, n.IntrinsicH = source.Intrinsic()
	a.useAnimatedSVG(n, source)
	d, err := source.Render(svgColor(color))
	if err != nil {
		n.Data = nil
		n.LoadErr = err
		return
	}
	beginSVGFade(n)
	n.Data = d
}

// useAnimatedSVG records that a node plays an SMIL document, so the frame loop
// re-rasterizes it; a still file clears the state.
func (a *App) useAnimatedSVG(n *tree.SVG, source *svg.SVG) {
	if !source.Animated() {
		n.Source, n.AnimDur, n.AnimTime, n.Frame, n.AnimDone = nil, 0, 0, 0, false
		return
	}
	n.Source, n.AnimDur = source, source.Duration()
	n.AnimTime, n.Frame, n.AnimDone = 0, 0, false
	a.hasSVGAnim = true
}

// renderSVG resolves src, parses it and rasterizes it with color as
// currentColor. Local files are read from the asset container; a remote URL is
// only parsed once the fetch has landed, until then the node stays Loading.
//
// shortcut: a file is read once per app. Editing it on disk needs a restart,
// the same as a bitmap; upgrade with an mtime check in the watcher.
func (a *App) renderSVG(n *tree.SVG, src string, color uint32) {
	n.RenderedSrc, n.RenderedColor = src, color
	n.LoadErr = nil
	if src == "" {
		n.Data = nil
		n.Loading = false
		return
	}
	if isRemoteSrc(src) {
		if _, ok := a.svgRemote[src]; !ok {
			a.loadRemoteSVG(n, src)
			return
		}
	}
	source, err := a.svgSource(src)
	if err != nil {
		n.Data = nil
		n.LoadErr = err
		return
	}
	if source == nil {
		return // no asset container (a headless test, or a detached node)
	}
	n.Loading = false
	n.IntrinsicW, n.IntrinsicH = source.Intrinsic()
	a.useAnimatedSVG(n, source)
	if n.AnimDur > 0 {
		// An animated file cannot use the shared bitmap: two nodes must be able
		// to sit on different moments, and every frame replaces the pixels.
		d, err := source.RenderAtLoop(svgColor(color), n.AnimTime, n.Loop.Get())
		if err != nil {
			n.Data = nil
			n.LoadErr = fmt.Errorf("%s: %w", src, err)
			return
		}
		beginSVGFade(n)
		n.Data = d
		return
	}

	c := svgColor(color)
	key := svgKey{src: src, color: c}
	d, ok := a.svgData[key]
	if !ok {
		if d, err = source.Render(c); err != nil {
			n.Data = nil
			n.LoadErr = fmt.Errorf("%s: %w", src, err)
			return
		}
		if a.svgData == nil {
			a.svgData = map[svgKey]*img.Data{}
		}
		a.svgData[key] = d
		a.svgBytes += len(d.Pix)
		a.svgOrder = append(a.svgOrder, key)
		a.evictSVGs()
	}
	beginSVGFade(n)
	n.Data = d
	// shortcut: a colour change rasterizes a new bitmap and the image atlas
	// keeps the superseded region, so animating Color every frame grows GPU
	// memory. Upgrade with a tint mask or in-place atlas updates if that is
	// ever needed; state changes and theme switches are fine.
}

// evictSVGs drops the oldest rasterized icons once the cache is over its
// budget, and clears the nodes that drew them so the pixels can be collected.
func (a *App) evictSVGs() {
	for a.svgBytes > svgCacheBudget && len(a.svgOrder) > 0 {
		key := a.svgOrder[0]
		a.svgOrder = a.svgOrder[1:]
		d, ok := a.svgData[key]
		if !ok {
			continue
		}
		a.svgBytes -= len(d.Pix)
		delete(a.svgData, key)
		a.invalidateSVG(key)
	}
}

// invalidateSVG clears the nodes showing one rasterized icon; syncSVGs renders
// it again from the parsed file.
func (a *App) invalidateSVG(key svgKey) {
	if a.win == nil || a.win.tree == nil {
		return
	}
	a.win.tree.Walk(func(n tree.Node) {
		s, ok := n.(*tree.SVG)
		if !ok || s.RenderedSrc != key.src || s.RenderedColor != key.color {
			return
		}
		s.Data = nil
		s.RenderedSrc = ""
		s.Base().MarkDirty(tree.DirtyPaint)
	})
	a.needsFrame = true
}

// svgSource returns the parsed file for src, reading a local asset or using the
// bytes a remote fetch cached. A nil source with a nil error means the app has
// no asset container yet.
func (a *App) svgSource(src string) (*svg.SVG, error) {
	if s, ok := a.svgs[src]; ok {
		return s, nil
	}
	var b []byte
	var err error
	if isRemoteSrc(src) {
		b = a.svgRemote[src]
	} else if b, err = a.readSrc(src); err != nil {
		return nil, err
	}
	s, err := svg.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", src, err)
	}
	if a.svgs == nil {
		a.svgs = map[string]*svg.SVG{}
	}
	a.svgs[src] = s
	return s, nil
}

// loadRemoteSVG marks the node as loading and starts one fetch per URL, which
// the placeholder breathes over until the file lands.
func (a *App) loadRemoteSVG(n *tree.SVG, src string) {
	// Keep Data: the old drawing stays on screen until the new one lands, which
	// is also what a crossfade starts from.
	n.Loading = true
	a.pulsing = true
	if a.svgPending == nil {
		a.svgPending = map[string]bool{}
	}
	if a.svgPending[src] {
		return
	}
	a.svgPending[src] = true
	go func() {
		b, err := fetchRemote(src)
		// Post runs on the UI goroutine, which is the only place a node may be
		// touched.
		a.Post(func() { a.finishSVGLoad(src, b, err) })
	}()
}

// finishSVGLoad hands a finished download to the SVG nodes with that src. It
// walks the current tree, so a fetch that lands after a hot reload still fills
// in the new nodes.
func (a *App) finishSVGLoad(src string, b []byte, err error) {
	delete(a.svgPending, src)
	if a.win == nil || a.win.tree == nil {
		return
	}
	waiting := false
	a.win.tree.Walk(func(n tree.Node) {
		if s, ok := n.(*tree.SVG); ok && s.Src.Get() == src && s.Loading {
			waiting = true
		}
	})
	if !waiting {
		// No visible node wants this document anymore; fetchRemote already put
		// the bytes on disk, so keeping the source in memory is not useful.
		return
	}
	if err == nil {
		if a.svgRemote == nil {
			a.svgRemote = map[string][]byte{}
		}
		a.svgRemote[src] = b
	}
	a.win.tree.Walk(func(n tree.Node) {
		s, ok := n.(*tree.SVG)
		if !ok || s.Src.Get() != src || !s.Loading {
			return
		}
		s.Loading = false
		if err != nil {
			s.Data = nil
			s.LoadErr = err
			s.Base().MarkDirty(tree.DirtyPaint)
			return
		}
		a.renderSVG(s, src, s.Color.Get())
		// The viewBox is only known now, so width/height can change with it.
		s.Base().MarkDirty(tree.DirtyLayout)
	})
	a.needsFrame = true
}

// syncSVGs re-rasterizes an SVG whose src or colour changed from Go. It runs
// once per frame and only walks the tree while the design has an SVG.
func (a *App) syncSVGs() {
	if a.win == nil || a.win.tree == nil {
		return
	}
	// The walk is free only while nothing is pending: a design with an SVG needs
	// it every frame for a colour change, and a document set from Go marks the
	// tree dirty, which is the frame this has to run on. A row built later can
	// bring the first SVG with it, so a pending frame has to walk even when the
	// build saw none, and the walk keeps the flag honest either way.
	if !a.hasSVG && a.win.tree.StructureVersion() == a.seenStructure {
		return
	}
	a.hasSVG = false
	if a.nextShownSVGs == nil {
		a.nextShownSVGs = map[*img.Data]bool{}
	} else {
		clear(a.nextShownSVGs)
	}
	next := a.nextShownSVGs
	a.win.tree.Walk(func(n tree.Node) {
		s, ok := n.(*tree.SVG)
		if !ok {
			return
		}
		a.hasSVG = true
		if !shownInTree(s) {
			a.releaseSVG(s)
			return
		}
		if s.Data != nil {
			next[s.Data] = true
		}
		if s.Fade.Active && s.Fade.Prev != nil {
			next[s.Fade.Prev] = true
		}
		// Inline source is already in memory; only a file or URL waits for the
		// viewport.
		if s.InlineGen == 0 && a.lazyDeferred(s) {
			return
		}
		color := s.Color.Get()
		if s.InlineGen > 0 {
			// A document from Go owns the node until another set replaces it.
			if s.InlineGen == s.RenderedGen && color == s.RenderedColor {
				return
			}
			a.renderSVGData(s, s.Inline, color)
			if s.Data != nil {
				next[s.Data] = true
			}
			if s.Fade.Active && s.Fade.Prev != nil {
				next[s.Fade.Prev] = true
			}
			s.Base().MarkDirty(tree.DirtyLayout)
			return
		}
		src := s.Src.Get()
		if src == s.RenderedSrc && color == s.RenderedColor {
			return
		}
		kind := tree.DirtyPaint
		if src != s.RenderedSrc {
			// A different file may have a different viewBox, and with no
			// declared width/height that changes the element's size.
			kind = tree.DirtyLayout
		}
		a.renderSVG(s, src, color)
		if s.Data != nil {
			next[s.Data] = true
		}
		if s.Fade.Active && s.Fade.Prev != nil {
			next[s.Fade.Prev] = true
		}
		s.Base().MarkDirty(kind)
	})
	a.finishShownSVGs(next)
}

// releaseSVG drops a hidden SVG's rasterized bitmap. A file reloads from parse
// or the raster cache; inline source rasterizes again from Inline bytes.
func (a *App) releaseSVG(s *tree.SVG) bool {
	if s == nil {
		return false
	}
	changed := s.Data != nil || s.Fade.Active || s.Fade.Prev != nil ||
		s.RenderedSrc != "" || s.RenderedGen != 0 || s.RenderedColor != 0 ||
		s.Source != nil || s.Loading || s.LoadErr != nil || s.AnimTime != 0 ||
		s.AnimDone || s.Frame != 0 || s.AnimDur != 0
	if !changed {
		return false
	}
	s.Data = nil
	s.Fade = tree.SrcFade{}
	s.RenderedSrc = ""
	s.RenderedGen = 0
	s.RenderedColor = 0
	s.Source = nil
	s.Loading = false
	s.LoadErr = nil
	s.AnimTime, s.AnimDone, s.Frame, s.AnimDur = 0, false, 0, 0
	return true
}

// finishShownSVGs mirrors finishShownImages for rasterized SVG bitmaps and
// their parsed/remote source caches.
func (a *App) finishShownSVGs(next map[*img.Data]bool) {
	old := a.shownSVGs
	lost, lostCount := false, 0
	for d := range old {
		if !next[d] {
			lost = true
			lostCount++
		}
	}
	a.shownSVGs = next
	clear(old)
	a.nextShownSVGs = old
	if !lost {
		return
	}
	a.imageAtlasDirty = true
	a.reclaimHeap(a.dropUnusedSVGs(), lostCount)
}

// dropUnusedSVGs removes rasterized, parsed and remote SVG caches no shown SVG
// element uses, returning the bytes released. A hidden page's remote SVG bytes
// come back from the disk cache next time through fetchRemote.
func (a *App) dropUnusedSVGs() int {
	inUse := map[svgKey]bool{}
	usedSrc := map[string]bool{}
	if a.win != nil && a.win.tree != nil {
		a.win.tree.Walk(func(n tree.Node) {
			s, ok := n.(*tree.SVG)
			if !ok || s.RenderedSrc == "" || !shownInTree(s) {
				return
			}
			key := svgKey{src: s.RenderedSrc, color: svgColor(s.Color.Get())}
			inUse[key] = true
			usedSrc[key.src] = true
		})
	}
	freed := 0
	order := a.svgOrder[:0]
	for _, key := range a.svgOrder {
		if inUse[key] {
			order = append(order, key)
			continue
		}
		if d, ok := a.svgData[key]; ok {
			a.svgBytes -= len(d.Pix)
			delete(a.svgData, key)
			freed += len(d.Pix)
		}
		a.invalidateSVG(key)
	}
	a.svgOrder = order
	if a.svgBytes < 0 {
		a.svgBytes = 0
	}
	for src, b := range a.svgRemote {
		if usedSrc[src] || a.svgPending[src] {
			continue
		}
		delete(a.svgRemote, src)
		freed += len(b)
	}
	for src := range a.svgs {
		if !usedSrc[src] && !a.svgPending[src] {
			delete(a.svgs, src)
		}
	}
	return freed
}

// loadRemoteImage shows the cached bitmap at once, or marks the node as loading
// and starts one fetch per URL. Several nodes may share a src, so the request is
// keyed by URL rather than by node.
func (a *App) loadRemoteImage(im *tree.Image, src string) {
	if d, ok := a.images[src]; ok {
		anim := a.anims[src]
		beginImageFade(im)
		animData(im, d, anim)
		if anim != nil {
			a.hasAnim = true
		}
		return
	}
	im.Loading = true
	a.pulsing = true
	if a.pending == nil {
		a.pending = map[string]bool{}
	}
	if a.pending[src] {
		return
	}
	a.pending[src] = true
	go func() {
		d, anim, err := fetchRemoteImage(src)
		// Post runs on the UI goroutine, which is the only place a node may be
		// touched.
		a.Post(func() { a.finishImageLoad(src, d, anim, err) })
	}()
}

// finishImageLoad hands a finished download to the nodes that asked for it. It
// walks the current tree rather than remembering node pointers, so a fetch that
// lands after a hot reload still fills in the new nodes.
func (a *App) finishImageLoad(src string, d *img.Data, anim *img.Anim, err error) {
	delete(a.pending, src)
	if a.win == nil || a.win.tree == nil {
		return
	}
	used := false
	a.win.tree.Walk(func(n tree.Node) {
		im, ok := n.(*tree.Image)
		if !ok || im.Src.Get() != src || !im.Loading {
			return
		}
		used = true
		im.Loading = false
		if d != nil {
			beginImageFade(im)
			animData(im, d, anim)
			if anim != nil {
				a.hasAnim = true
			}
		} else {
			im.LoadErr = err
		}
		im.Base().MarkDirty(tree.DirtyPaint)
	})
	if !used {
		// The page went away while the picture was in flight. Its bytes are
		// already in the disk cache; keeping a decoded copy here would only
		// hold memory no node shows.
		return
	}
	if d != nil {
		a.cacheImage(src, d, anim)
	}
	a.needsFrame = true
}

// svgFrameStep quantizes SMIL playback: the document is re-rasterized only when
// the quantized time changes, so a 240Hz window does not pay 240 parses a second.
const svgFrameStep = time.Second / 30

// tickAnimations advances every animated Image and SVG, in one walk of the
// visible tree. It reports whether a frame actually changed, so the loop paints
// only when a picture moved, and how long until the next frame is due, so the
// loop can sleep instead of spinning at the display rate for an 8 fps GIF.
//
// The walk is skipped outright when the design has no animation, and the tree
// is pruned at hidden nodes, so a clip on a background page costs nothing.
func (a *App) tickAnimations(dt float64) (changed bool, wait time.Duration) {
	if (!a.hasAnim && !a.hasSVGAnim) || a.win == nil || a.win.tree == nil {
		return false, 0
	}
	step := time.Duration(dt * float64(time.Second))
	a.win.tree.WalkVisible(func(n tree.Node) {
		var due time.Duration
		switch v := n.(type) {
		case *tree.Image:
			var c bool
			c, due = tickImage(v, step)
			changed = changed || c
		case *tree.SVG:
			var c bool
			c, due = tickSVG(v, step)
			changed = changed || c
		}
		if due > 0 && (wait == 0 || due < wait) {
			wait = due
		}
	})
	return changed, wait
}

// tickImage advances one animation (GIF, APNG, WebP or JPEG XL) and reports
// whether its pixels changed,
// plus how long until its next frame is due.
func tickImage(im *tree.Image, step time.Duration) (bool, time.Duration) {
	if im.Anim == nil || im.Paused.Get() || im.Data == nil {
		return false, 0
	}
	if im.AnimDone && !im.Loop.Get() {
		return false, 0
	}
	im.AnimDone = false
	im.AnimTime += step
	// A design that turned looping off plays the first pass only, whatever the
	// file declares, and holds the last frame at the end.
	at := im.AnimTime
	oneShot := false
	if !im.Loop.Get() {
		if pass := im.Anim.Duration(); pass > 0 && at >= pass {
			at, oneShot = pass-1, true
		}
	}
	i, done := im.Anim.FrameAt(at)
	if oneShot {
		done = true
	}
	if done {
		im.AnimDone = true // a finite loop holds its last frame
	}
	// Only swap pixels when the frame actually changed, which is what keeps a
	// slow GIF cheap in a fast window.
	if i != im.Frame || im.Data.Pix == nil {
		im.Frame = i
		im.Data.Pix = im.Anim.Frames[i].Pix
		// The generation makes the renderer upload this image's atlas region
		// again instead of packing the new frame beside the old one.
		im.Data.Gen++
		im.Base().MarkDirty(tree.DirtyPaint)
		return true, 0
	}
	if im.AnimDone {
		return false, 0
	}
	return false, im.Anim.UntilNextFrame(i, im.AnimTime)
}

// tickSVG advances one SMIL document and reports whether its pixels changed,
// plus how long until the next 30 Hz step is due. The document is re-rasterized
// at most once per svgFrameStep.
func tickSVG(s *tree.SVG, step time.Duration) (bool, time.Duration) {
	if s.Source == nil || s.AnimDur <= 0 || s.Paused.Get() || s.Data == nil {
		return false, 0
	}
	if s.AnimDone && !s.Loop.Get() {
		return false, 0
	}
	s.AnimDone = false
	s.AnimTime += step
	end := s.Source.PlayLength()
	if !s.Loop.Get() {
		// loop: false means the first pass, whatever repeatCount says.
		end = s.AnimDur
	}
	if end > 0 && s.AnimTime >= end {
		s.AnimDone = true
	}
	frame := int(s.AnimTime / svgFrameStep)
	if frame == s.Frame {
		if s.AnimDone {
			return false, 0
		}
		return false, svgFrameStep - s.AnimTime%svgFrameStep
	}
	s.Frame = frame
	d, err := s.Source.RenderAtLoop(svgColor(s.RenderedColor), s.AnimTime, s.Loop.Get())
	if err != nil {
		s.LoadErr = err
		return false, 0
	}
	// The pixels go into the node's existing bitmap and only its generation
	// changes, so the renderer rewrites that one atlas rect. A new *img.Data
	// per frame would pack a fresh region each time, and the atlas would fill
	// up until images were downscaled away.
	writePix(s.Data, d)
	s.Base().MarkDirty(tree.DirtyPaint)
	return true, 0
}

// writePix copies one decoded frame over a node's bitmap, keeping the pointer
// the atlas is keyed by, and bumps the generation the renderer watches.
func writePix(dst, src *img.Data) {
	if dst.W == src.W && dst.H == src.H && len(dst.Pix) == len(src.Pix) {
		copy(dst.Pix, src.Pix)
		dst.Gen++
		return
	}
	dst.W, dst.H, dst.Pix = src.W, src.H, src.Pix
	dst.Gen++
}

// loadPulsePeriod is how long one breath of the loading placeholder takes.
const loadPulsePeriod = 1.2 // seconds

// tickImageLoads advances the loading placeholder and reports whether a frame is
// still needed. It only walks the tree while something is actually loading, so an
// idle window pays nothing.
func (a *App) tickImageLoads(dt float64) bool {
	if !a.pulsing || a.win == nil || a.win.tree == nil {
		return false
	}
	a.loadClock += dt
	t := math.Mod(a.loadClock, loadPulsePeriod) / loadPulsePeriod
	phase := 0.5 - 0.5*math.Cos(2*math.Pi*t)

	still := false
	a.win.tree.Walk(func(n tree.Node) {
		switch v := n.(type) {
		case *tree.Image:
			if !v.Loading {
				return
			}
			v.Phase = phase
			v.Base().MarkDirty(tree.DirtyPaint)
			still = true
		case *tree.SVG:
			if !v.Loading {
				return
			}
			v.Phase = phase
			v.Base().MarkDirty(tree.DirtyPaint)
			still = true
		case *tree.Audio:
			if !v.Loading {
				return
			}
			v.Phase = phase
			v.Base().MarkDirty(tree.DirtyPaint)
			still = true
		case *tree.Video:
			if !v.Loading {
				return
			}
			v.Phase = phase
			v.Base().MarkDirty(tree.DirtyPaint)
			still = true
		}
	})
	if !still {
		a.pulsing = false
		a.loadClock = 0
	}
	return still
}
