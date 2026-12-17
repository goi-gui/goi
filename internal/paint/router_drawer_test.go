package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestRouterSlideClipsClosedDrawerToPage: a closed DrawerWrapper panel sits\
// just outside its page's left edge. While the Router slides that page in, the\
// panel must stay clipped instead of sweeping across the window over the page.
func TestRouterSlideClipsClosedDrawerToPage(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Router {
			path:           "/"
			pageTransition: slide
			duration:       100ms
			Route { path: "/" Text { text: "Home" } }
			Route {
				path: "/details"
				DrawerWrapper {
					$leading { Column { width: 250 height: 100% background: #00ff00 } }
					Column { width: 100% height: 100% background: #ff0000 }
				}
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.Router().Push("/details")
	for f := 0; f < 12; f++ {
		tr.SyncRouters()
		tr.SyncEnterExit()
		layout.New(nil).Layout(tr.Root, 860, 580)
		tr.AdvanceEnterExit(0.02)
		l := &List{}
		l.Build(tr, 860, 580)
		for _, op := range l.Ops {
			if op.Kind != Fill || op.Color != 0x00FF00FF {
				continue
			}
			x0, x1 := op.Rect[0], op.Rect[0]+op.Rect[2]
			if op.Clip[0] > x0 {
				x0 = op.Clip[0]
			}
			if c1 := op.Clip[0] + op.Clip[2]; c1 < x1 {
				x1 = c1
			}
			if x1 > x0 {
				t.Fatalf("frame %d: closed drawer painted at x=%v..%v inside clip x=%v..%v",
					f, op.Rect[0], op.Rect[0]+op.Rect[2], op.Clip[0], op.Clip[0]+op.Clip[2])
			}
		}
	}
}
