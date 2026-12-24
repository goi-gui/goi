package ui

import (
	"image"
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/tree"
)

// TestRouterPageSwitchReleasesHiddenImages: the page left behind drops its
// bitmaps, the cache can evict them, and going back loads the picture again.
func TestRouterPageSwitchReleasesHiddenImages(t *testing.T) {
	a := newHeadlessApp()
	png := testPNG(t)
	a.assets = fstest.MapFS{
		"a.png": &fstest.MapFile{Data: png},
		"b.png": &fstest.MapFile{Data: png},
	}
	a.win = &Window{}
	tr, diag := tree.BuildSource([]byte(`Window {
		Router {
			id:             pages
			path:           "/"
			pageTransition: none
			Route { path: "/" Column {
				Image { id: a src: "goi://a.png" width: 20 height: 20 }
			} }
			Route { path: "/b" Column {
				Image { id: b src: "goi://b.png" width: 20 height: 20 }
			} }
		}
	}`), &tree.Hooks{Marked: a.markDirty})
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	a.win.tree = tr
	tr.SyncRouters()
	a.loadImages(tr)
	a.syncImages() // first frame records the page's bitmap
	imA := MustByID[*Image](a.win, "a")
	imB := MustByID[*Image](a.win, "b")
	if imA.Data == nil {
		t.Fatal("the active page's image did not load")
	}
	if imB.Data != nil {
		t.Fatal("the inactive page decoded its image before being shown")
	}

	// Leave room for several pictures in the cache: a hidden page still drops
	// its decoded data instead of keeping it until the budget fills.
	a.imageBudget = 64 << 20
	tr.Router().Push("/b")
	tr.SyncRouters()
	a.syncImages()
	if imA.Data != nil {
		t.Fatal("the hidden page kept its bitmap")
	}
	if imB.Data == nil {
		t.Fatal("the new page did not load its image")
	}
	if _, ok := a.images["goi://a.png"]; ok {
		t.Fatal("the hidden page's image was not evicted from the cache")
	}
	if !a.imageAtlasDirty {
		t.Fatal("the page switch did not request an atlas reset")
	}
	a.flushImageAtlasReset()
	if a.imageAtlasDirty {
		t.Fatal("the atlas reset request was not consumed")
	}

	// Going back reloads from disk after the eviction.
	tr.Router().Push("/")
	tr.SyncRouters()
	a.syncImages()
	if imA.Data == nil {
		t.Fatal("the first page did not reload its image on return")
	}
	if imB.Data != nil {
		t.Fatal("the second hidden page kept its bitmap")
	}
}

// TestHiddenContainerDropsCacheAndScratchMaps covers a hidden page branch: its
// decoded cache entry goes immediately (even with a big budget), and no
// scratch map keeps the old *img.Data alive while the app is idle.
func TestHiddenContainerDropsCacheAndScratchMaps(t *testing.T) {
	a := newHeadlessApp()
	a.imageBudget = 64 << 20
	a.assets = fstest.MapFS{"a.png": &fstest.MapFile{Data: testPNG(t)}}
	a.win = &Window{}
	tr, diag := tree.BuildSource([]byte(`Window { Column {
		id: page
		Image { id: pic src: "goi://a.png" width: 20 height: 20 }
	} }`), &tree.Hooks{Marked: a.markDirty})
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	a.win.tree = tr
	a.loadImages(tr)
	a.syncImages()
	im := MustByID[*Image](a.win, "pic")
	page := MustByID[*Column](a.win, "page")
	if im.Data == nil || len(a.images) == 0 {
		t.Fatal("the image did not load")
	}

	page.SetVisible(false)
	a.syncImages()
	if im.Data != nil || len(a.images) != 0 || a.imageBytes != 0 {
		t.Fatalf("hidden image kept data=%v cache=%d bytes=%d", im.Data != nil, len(a.images), a.imageBytes)
	}
	if len(a.shownImages) != 0 || len(a.nextShownImages) != 0 {
		t.Fatalf("scratch maps kept bitmaps: shown=%d next=%d", len(a.shownImages), len(a.nextShownImages))
	}
	if !a.imageAtlasDirty {
		t.Fatal("hiding the picture did not request an atlas reset")
	}

	page.SetVisible(true)
	a.syncImages()
	if im.Data == nil {
		t.Fatal("showing the page did not load the picture again")
	}
}

// TestHiddenGoImageSurvivesHide keeps a Go-supplied bitmap: there is no src to
// recreate it from, so hiding its page must not clear it.
func TestHiddenGoImageSurvivesHide(t *testing.T) {
	a, win := reloadApp(t, `Window { Column {
		id: page visible: false
		Image { id: pic width: 20 height: 20 }
	} }`)
	im := MustByID[*Image](win, "pic")
	im.SetImage(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	a.syncImages()
	if im.Data == nil {
		t.Fatal("SetImage bitmap was cleared while hidden")
	}
}
