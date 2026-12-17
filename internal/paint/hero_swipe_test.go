package paint

import (
	"testing"
	"time"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestHeroFollowsRouterSwipeProgress(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Router {
			id:             pages
			path:           "/"
			pageTransition: slide
			duration:       200ms
			Route {
				path: "/"
				Hero {
					id:  small
					tag: "pic"
					Rectangle { width: 50 height: 50 background: #00ff00 }
				}
			}
			Route {
				path: "/b"
				Hero {
					id:  big
					tag: "pic"
					Rectangle { width: 200 height: 100 background: #ff0000 }
				}
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r := tr.Root.Base().Kids()[0].Node().(*tree.Router)
	layout.New(nil).Layout(tr.Root, 400, 300)
	r.Push("/b")
	for i := 0; i < 20; i++ {
		tr.SyncRouters()
		tr.SyncEnterExit()
		layout.New(nil).Layout(tr.Root, 400, 300)
		tr.AdvanceEnterExit(0.1)
	}
	tr.SyncRouters()
	tr.SyncEnterExit()
	layout.New(nil).Layout(tr.Root, 400, 300)

	if !r.StartSwipe(-1) {
		t.Fatal("back swipe did not start")
	}
	r.DragSwipe(0.5)
	layout.New(nil).Layout(tr.Root, 400, 300)
	l := &List{}
	l.Build(tr, 400, 300)

	var old, destination bool
	for _, op := range l.Ops {
		if op.Kind != Fill {
			continue
		}
		switch op.Color {
		case 0x00FF00FF:
			destination = true
		case 0xFF0000FF:
			old = true
		}
	}
	if old {
		t.Fatal("the source Hero painted in its page during the swipe")
	}
	if !destination {
		t.Fatal("the destination Hero did not paint as the flight")
	}
}

// TestHeroFliesDuringRouterSlide: the destination Hero's ancestors are offscreen
// at the start of a slide, so culling must not drop the flight until the page
// reaches the window.
func TestHeroFliesDuringRouterSlide(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Router {
			path:           "/"
			pageTransition: slide
			duration:       200ms
			Route {
				path: "/"
				TextField {
					width: 300
					$leading {
						Hero {
							tag: "u"
							Column { width: 34 height: 34 background: #00ff00 }
						}
					}
				}
			}
			Route {
				path: "/dash"
				Column {
					width: 100%
					height: 100%
					padding: 24
					Row {
						width: 100%
						Rectangle { flex: 1 height: 1 }
						Hero {
							tag: "u"
							Column { width: 54 height: 54 background: #00ff00 }
						}
					}
				}
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r := tr.Router()
	_layout := func() { layout.New(nil).Layout(tr.Root, 800, 600) }
	_layout()
	tr.SyncEnterExit()
	_layout()
	tr.SyncEnterExit()
	_layout()
	l := &List{}
	l.Build(tr, 800, 600)

	r.Push("/dash")
	flew := false
	for f := 0; f < 5; f++ {
		tr.SyncRouters()
		tr.SyncEnterExit()
		_layout()
		tr.AdvanceEnterExit(0.02)
		l = &List{}
		l.Clock = time.Duration(f+1) * 20 * time.Millisecond
		l.Build(tr, 800, 600)
		for _, op := range l.Ops {
			if op.Kind == Fill && op.Color == 0x00FF00FF && op.Scale[2] != 0 && op.Clip[2] > 0 {
				flew = true
			}
		}
	}
	if !flew {
		t.Fatal("the Hero flight was culled with its offscreen destination page")
	}
}
