package paint

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

// TestChartClipFollowsPageSlide: a chart's internal plot clip must move with the
// gallery page while a Router swipe translates it, or the bars vanish before
// they enter the window.
func TestChartClipFollowsPageSlide(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Router {
			path:           "/"
			pageTransition: slide
			duration:       200ms
			Route {
				path: "/"
				Column {
					width:          100%
					height:         100%
					padding:        24
					crossAxisAlign: end
					BarChart {
						width:      300
						height:     200
						categories: ["A", "B", "C", "D", "E", "F", "G"]
						ChartSeries {
							label:  "s"
							values: [10, 20, 30, 40, 50, 60, 70]
							color:  #ff0000
						}
					}
				}
			}
			Route { path: "/profile" Text { text: "Profile" } }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r := tr.Router()
	_layout := func() { layout.New(nil).Layout(tr.Root, 1000, 600) }
	_layout()
	r.Push("/profile")
	_layout()
	for i := 0; i < 10; i++ {
		tr.SyncRouters()
		tr.SyncEnterExit()
		_layout()
		tr.AdvanceEnterExit(0.05)
	}
	tr.SyncRouters()
	tr.SyncEnterExit()
	_layout()

	if !r.StartSwipe(-1) {
		t.Fatal("swipe back did not start")
	}
	r.DragSwipe(0.5)
	_layout()
	l := &List{}
	l.Build(tr, 1000, 600)

	visible := 0
	for _, op := range l.Ops {
		if op.Kind != Fill || op.Color != 0xFF0000FF {
			continue
		}
		x0, x1 := op.Rect[0], op.Rect[0]+op.Rect[2]
		if op.Clip[0] > x0 {
			x0 = op.Clip[0]
		}
		if cx := op.Clip[0] + op.Clip[2]; cx < x1 {
			x1 = cx
		}
		if x1 > x0 && op.Clip[3] > 0 {
			visible++
		}
	}
	if visible == 0 {
		t.Fatal("all chart bars were masked out by a stale plot clip during the slide")
	}
}
