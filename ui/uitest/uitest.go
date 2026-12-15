// Package uitest builds deterministic headless snapshots of a .goi design for
// golden tests: layout geometry and display-list operations, with embedded
// fonts and theme roles resolved, without a window or GPU.
//
// Update golden files with -update.
package uitest

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

var update = flag.Bool("update", false, "update golden files")

// sceneMeasurers reuses parsed fonts across snapshots; NewLibrary parses every
// embedded font, which dominates a one-off Build.
var sceneMeasurers = sync.Pool{New: func() any { return &measurer{lib: text.NewLibrary()} }}

// Scene is one headless snapshot of a design.
type Scene struct {
	width, height float64
	theme         *m3.Theme
	list          *paint.List
	tree          *tree.Tree
}

// Build parses, validates, lays out and paints source at width x height.
// A design with theme: dark uses the dark scheme; other names use light.
// Decorative loops are frozen and the clock is zero for deterministic output.
func Build(source []byte, width, height float64) (*Scene, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("uitest: size must be positive, got %gx%g", width, height)
	}
	tr, diag := tree.BuildSource(source, nil)
	if !diag.Empty() {
		return nil, fmt.Errorf("uitest: %s", diag)
	}
	theme := m3.Light()
	if tr.Root.Theme.Get() == "dark" {
		theme = m3.Dark()
	}
	tr.SetViewport(width, height)
	tr.ApplyBreakpoints(width)
	tr.ResolveColors(theme.Colors.Role)
	m := sceneMeasurers.Get().(*measurer)
	defer sceneMeasurers.Put(m)
	layout.New(m).Layout(tr.Root, width, height)
	tr.ResolveColors(theme.Colors.Role)

	l := &paint.List{Theme: theme, ReducedMotion: true}
	l.Measure = m.MeasureWeightWidth
	l.MeasureFamily = m.MeasureFamilyWidth
	l.Build(tr, width, height)
	return &Scene{width: width, height: height, theme: theme, list: l, tree: tr}, nil
}

// String returns the full snapshot: size, layout tree and display-list ops.
func (s *Scene) String() string {
	if s == nil {
		return ""
	}
	theme := "light"
	if s.theme != nil && s.theme.Dark {
		theme = "dark"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "size %gx%g theme=%s\nlayout\n", s.width, s.height, theme)
	b.WriteString(s.Layout())
	b.WriteString("display\n")
	b.WriteString(s.DisplayList())
	return b.String()
}

// Layout returns the layout tree section.
func (s *Scene) Layout() string {
	if s == nil || s.tree == nil || s.tree.Root == nil {
		return ""
	}
	var b strings.Builder
	s.writeLayout(&b, s.tree.Root.Base(), 0, 0, 0)
	return b.String()
}

// DisplayList returns the display-list section.
func (s *Scene) DisplayList() string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	s.writeDisplay(&b)
	return b.String()
}

func (s *Scene) writeLayout(b *strings.Builder, n *tree.NodeBase, x, y float64, depth int) {
	if n == nil || !n.Visible() {
		return
	}
	id := ""
	if n.ID() != "" {
		id = " #" + n.ID()
	}
	br := n.Bounds()
	for i := 0; i < depth; i++ {
		b.WriteString("  ")
	}
	fmt.Fprintf(b, "%s%s @%g,%g %gx%g\n", n.Node().Kind(), id,
		x, y, br.W, br.H)
	for _, k := range n.Kids() {
		kb := k.Bounds()
		kx, ky := n.ChildScrollShift(k)
		if d, ok := n.Node().(*tree.Dismissible); ok {
			kx += d.OffsetX
			ky += d.OffsetY
		}
		s.writeLayout(b, k, x+kb.X+kx, y+kb.Y+ky, depth+1)
	}
}

func (s *Scene) writeDisplay(b *strings.Builder) {
	if s.list == nil {
		return
	}
	for i, op := range s.list.Ops {
		fmt.Fprintf(b, "%d ", i)
		switch op.Kind {
		case paint.Fill:
			name := "fill"
			switch op.Shape {
			case paint.Circle:
				name = "circle"
			case paint.Arc:
				name = "arc"
			case paint.Wave:
				name = "wave"
			case paint.Gradient:
				name = "gradient"
			case paint.CSSGradient:
				name = "cssGradient"
			case paint.Loading:
				name = "loading"
			}
			fmt.Fprintf(b, "%s rect=%g,%g,%g,%g r=%g/%g/%g/%g color=#%08x border=#%08x/%g",
				name, op.Rect[0], op.Rect[1], op.Rect[2], op.Rect[3],
				op.Radius[0], op.Radius[1], op.Radius[2], op.Radius[3],
				op.Color, op.BorderColor, op.BorderThickness)
			if op.BorderDash != 0 {
				fmt.Fprintf(b, " dash=%g", op.BorderDash)
			}
			if op.Shape == paint.Arc || op.Thickness != 0 {
				fmt.Fprintf(b, " arc=%g..%g thickness=%g", op.StartAngle, op.EndAngle, op.Thickness)
			}
			if op.Shape == paint.Loading {
				fmt.Fprintf(b, " loading=%g/%g/%g", op.Depth, op.Square, op.Squash)
			}
			if op.Gradient != nil {
				fmt.Fprintf(b, " gradient=%s", gradientText(op.Gradient))
			}
		case paint.Shadow:
			fmt.Fprintf(b, "shadow rect=%g,%g,%g,%g r=%g blur=%g inset=%v offset=%g,%g spread=%g color=#%08x",
				op.Rect[0], op.Rect[1], op.Rect[2], op.Rect[3], op.Radius[0], op.Blur,
				op.Inset, op.OffsetX, op.OffsetY, op.Spread, op.Color)
		case paint.Backdrop:
			fmt.Fprintf(b, "backdrop rect=%g,%g,%g,%g r=%g blur=%g alpha=%g",
				op.Rect[0], op.Rect[1], op.Rect[2], op.Rect[3], op.Radius[0],
				op.Blur, float32(op.Color&0xFF)/255)
			if op.Gradient != nil {
				fmt.Fprintf(b, " gradient=%s", gradientText(op.Gradient))
			}
		case paint.Text:
			kind := "text"
			if op.Icon {
				kind = "icon"
			}
			fmt.Fprintf(b, "%s %q at=%g,%g size=%g weight=%g italic=%v family=%q align=%d color=#%08x boxW=%g",
				kind, op.Text, op.TextX, op.TextY, op.FontSize, op.Weight, op.Italic,
				op.FontFamily, op.Align, op.Color, op.BoxW)
			if len(op.TextShadows) > 0 {
				fmt.Fprintf(b, " shadows=%d", len(op.TextShadows))
			}
		case paint.Bitmap:
			src := "nil"
			if op.Src != nil {
				src = fmt.Sprintf("%dx%d", op.Src.W, op.Src.H)
			}
			fmt.Fprintf(b, "bitmap rect=%g,%g,%g,%g src=%s uv=%g,%g,%g,%g invert=%v color=#%08x",
				op.Rect[0], op.Rect[1], op.Rect[2], op.Rect[3], src,
				op.UV[0], op.UV[1], op.UV[2], op.UV[3], op.Invert, op.Color)
		case paint.Wipe:
			fmt.Fprintf(b, "wipe rect=%g,%g,%g,%g blur=%g", op.Rect[0], op.Rect[1], op.Rect[2], op.Rect[3], op.Blur)
		default:
			fmt.Fprintf(b, "op%d", op.Kind)
		}
		fmt.Fprintf(b, " clip=%g,%g,%g,%g", op.Clip[0], op.Clip[1], op.Clip[2], op.Clip[3])
		if op.ClipRadius != 0 {
			fmt.Fprintf(b, " clipRadius=%g", op.ClipRadius)
		}
		if op.ClipBox != [4]float32{} {
			fmt.Fprintf(b, " clipBox=%g,%g,%g,%g", op.ClipBox[0], op.ClipBox[1], op.ClipBox[2], op.ClipBox[3])
		}
		if op.Rotate != 0 {
			fmt.Fprintf(b, " rotate=%g pivot=%g,%g", op.Rotate, op.PivotX, op.PivotY)
		}
		if op.Scale[2] != 0 {
			fmt.Fprintf(b, " scale=%g,%g", op.Scale[0], op.Scale[1])
		}
		b.WriteByte('\n')
	}
}

func gradientText(g *tree.Gradient) string {
	if g == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d/%g", g.Kind, g.Angle)
	for _, stop := range g.Stops {
		fmt.Fprintf(&b, " %g:#%08x", stop.At, stop.Color)
	}
	return b.String()
}

// Golden compares got with testdata/<name>.golden. With -update it writes the
// file instead. A missing golden fails unless -update is passed.
func Golden(t testing.TB, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", filepath.FromSlash(name)+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Fatalf("golden %s missing; run with -update", path)
		}
		t.Fatal(err)
	}
	if string(want) == got {
		return
	}
	wl := strings.Split(string(want), "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			t.Fatalf("golden %s differs at line %d\n--- want ---\n%s\n--- got ---\n%s\nrun with -update to accept",
				path, i+1, w, g)
		}
	}
	t.Fatalf("golden %s differs", path)
}

type measurer struct{ lib *text.Library }

func (m measurer) Measure(s string, fontSize, maxWidth float64) (float64, float64) {
	if f := m.lib.Face(fontSize, text.WeightRegular); f != nil {
		return f.Measure(s, maxWidth)
	}
	return layout.FakeMeasurer{}.Measure(s, fontSize, maxWidth)
}

func (m measurer) MeasureWeight(s string, fontSize float64, weight int) (float64, float64) {
	if f := m.lib.Face(fontSize, text.Weight(weight)); f != nil {
		return f.Measure(s, -1)
	}
	return layout.FakeMeasurer{}.MeasureWeight(s, fontSize, weight)
}

func (m measurer) MeasureFamily(s string, fontSize float64, weight int, family string) (float64, float64) {
	if f := m.lib.FamilyFace(fontSize, text.Weight(weight), family); f != nil {
		return f.Measure(s, -1)
	}
	return layout.FakeMeasurer{}.MeasureWeight(s, fontSize, weight)
}

func (m measurer) MeasureWeightWidth(s string, fontSize float64, weight int) float64 {
	w, _ := m.MeasureWeight(s, fontSize, weight)
	return w
}

func (m measurer) MeasureFamilyWidth(s string, fontSize float64, weight int, family string) float64 {
	w, _ := m.MeasureFamily(s, fontSize, weight, family)
	return w
}
