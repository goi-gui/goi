// Command goicheck loads .goi designs, expanding imports, and prints diagnostics.
//
// The examples are a sibling module, so their designs are checked by path:
//
//	go run ./cmd/goicheck ../examples/gallery/MainPage.goi
//	go run ./cmd/goicheck -layout ../examples/*/*.goi
//
// With -layout it also lays the design out headlessly and reports nodes that
// collapsed to zero size. That is the class of bug a syntax check cannot see: a
// container with a height but no width, or a row of children with no width to
// share, draws nothing and looks like a missing element.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/m3"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setup"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/text"
	"github.com/goi-gui/goi/internal/tree"
)

// container returns the file system root a design's imports resolve against,
// and its name inside that root.
func container(file string) (dir, name string) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return filepath.Dir(file), filepath.Base(file)
	}
	root := ""
	for d := filepath.Dir(abs); ; d = filepath.Dir(d) {
		if filepath.Base(d) == "assets" {
			root = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	if root == "" {
		return filepath.Dir(abs), filepath.Base(abs)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return filepath.Dir(abs), filepath.Base(abs)
	}
	return root, filepath.ToSlash(rel)
}

func main() {
	checkLayout := flag.Bool("layout", false, "lay the design out and report collapsed nodes")
	ops := flag.Bool("ops", false, "print the display list op count")
	size := flag.String("size", "1100x900", "client size for -layout and -ops")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: goicheck [-layout] [-ops] FILE.goi...")
	}
	flag.Parse()
	if flag.NArg() < 2 && flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	// One font library for the whole run: measuring real text is what makes the
	// layout report match what the window draws.
	var measurer layout.Measurer = layout.FakeMeasurer{}
	var lib *text.Library
	if *checkLayout || *ops {
		lib = text.NewLibrary()
		if lib.HasFont() {
			measurer = fontMeasurer{lib: lib}
		}
	}

	fail := false
	for _, file := range flag.Args() {
		// A project keeps designs under its asset directory and imports them as
		// goi://ui/Foo.goi, so that directory is the container. A loose file
		// outside one resolves imports next to itself.
		dir, name := container(file)
		if strings.HasSuffix(name, ".store.goi") {
			b, diag := asset.LoadStore(os.DirFS(dir), name)
			if !diag.Empty() {
				fmt.Fprintln(os.Stderr, diag.FormatFiles(name, b.Sources[name], b.Sources))
				fail = true
				continue
			}
			if _, diag := schema.ValidateStore(b.File); !diag.Empty() {
				fmt.Fprintln(os.Stderr, diag.FormatFiles(name, b.Sources[name], b.Sources))
				fail = true
				continue
			}
			fmt.Printf("%s: ok (store, %d files)\n", file, len(b.Files))
			continue
		}
		b, diag := asset.Load(os.DirFS(dir), name)
		if !diag.Empty() {
			fmt.Fprintln(os.Stderr, diag.FormatFiles(name, b.Sources[name], b.Sources))
			fail = true
			continue
		}
		// Anything without a Window root is a fragment: it draws part of a
		// design and gets its values from whoever imports it. goicheck checks
		// such a file after wrapping it in a Window; only the runtime requires
		// a program's entry point to be one.
		if _, diag := schema.Validate(b.File); !diag.Empty() {
			fmt.Fprintln(os.Stderr, diag.FormatFiles(name, b.Sources[name], b.Sources))
			fail = true
			continue
		}
		if diag := schema.InlineDiagnostics(b.File); !diag.Empty() {
			fmt.Fprintln(os.Stderr, diag.FormatFiles(name, b.Sources[name], b.Sources))
			fail = true
			continue
		}
		// The root decides: a Window is a program's entry point whatever slots
		// its children pass, and anything else is part of a design. A file that
		// fills an empty slot is not a fragment for this.
		if b.File.Root.Name != "Window" {
			if !*checkLayout && !*ops {
				fmt.Printf("%s: ok (fragment, %d props, %d files)\n", file, len(b.File.Props), len(b.Files))
				continue
			}
			// Preview it on its own: fill the props with their defaults, then
			// wrap the root in a Window so it sizes the way the window would.
			body, pdiag := asset.Preview(b.File)
			if !pdiag.Empty() {
				fmt.Fprintln(os.Stderr, pdiag.FormatFiles(name, b.Sources[name], b.Sources))
				fail = true
				continue
			}
			preview := *body
			preview.Root = &syntax.Element{Name: "Window", Src: body.Src,
				Members: []syntax.Member{body.Root}}
			b.File = &preview
		}
		setups, err := setup.NewFile(b.File)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", file, err)
			fail = true
			continue
		}
		// The app compiles a setup file on first use; a checker reports a
		// broken block even when no element reads its names.
		if err := setups.CompileAll(); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", file, err)
			fail = true
			continue
		}
		tr, err := tree.Build(b.File, &tree.Hooks{Setup: setups.For, SetupHas: setups.Has, Release: setups.Release})
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", file, err)
			fail = true
			continue
		}
		setups.Bind(tr)
		line := fmt.Sprintf("%s: ok (%d nodes, %d ids, %d files)", file, len(tr.All()), tr.IDs(), len(b.Files))
		if *checkLayout || *ops {
			w, h := parseSize(*size)
			// The frame loop records the client size and resolves responsive
			// values and expressions before layout; a design reading
			// `window.height` would otherwise lay out at zero.
			tr.SetViewport(w, h)
			tr.ApplyBreakpoints(w)
			tr.ApplyExpressions()
			layout.New(measurer).Layout(tr.Root, w, h)
			if bad := collapsed(tr); len(bad) > 0 {
				for _, id := range bad {
					fmt.Fprintf(os.Stderr, "%s: %s has zero size after layout at %.0fx%.0f\n", file, id, w, h)
				}
				fail = true
				continue
			}
			line += fmt.Sprintf(", laid out at %.0fx%.0f", w, h)
		}
		if *ops {
			w, h := parseSize(*size)
			l := &paint.List{Theme: paintTheme(tr)}
			l.Build(tr, w, h)
			line += fmt.Sprintf(", %d ops", len(l.Ops))
		}
		fmt.Println(line)
	}
	if fail {
		os.Exit(1)
	}
}

// parseSize reads the -size flag, falling back to a roomy desktop window so a
// responsive design is checked at its widest tier by default.
func parseSize(s string) (float64, float64) {
	w, h := 1100.0, 900.0
	if _, err := fmt.Sscanf(s, "%fx%f", &w, &h); err != nil {
		return 1100, 900
	}
	return w, h
}

// collapsed lists nodes that are visible but cannot draw. An empty container is
// fine; a container with children that has no height (a column) or no width (a
// row) lays every child out at zero and draws nothing, which is the class of bug
// a syntax check cannot see. A leaf is reported when it has a surface or text but
// no area.
func collapsed(tr *tree.Tree) []string {
	var bad []string
	for _, n := range tr.All() {
		b := n.Base()
		if b.Parent() == nil || !shown(b) {
			continue
		}
		bb := b.Bounds()
		kids := 0
		for _, k := range b.Kids() {
			if k.Visible() {
				kids++
			}
		}
		if kids == 0 {
			// A leaf with something to draw but no room for it. An empty Text
			// draws nothing: a label filled from data is empty until the app
			// sets it.
			draws := b.Background() != 0 || b.BorderThickness() > 0
			if t, ok := n.(*tree.Text); ok {
				draws = draws || t.Text.Get() != ""
			} else if n.Kind() == "Text" {
				draws = true
			}
			if c, ok := n.(interface{ M3() *tree.Component }); ok {
				m := c.M3()
				draws = draws || m.Label.Get() != "" || m.Text.Get() != "" || m.Icon.Get() != ""
			}
			if draws && (bb.W == 0 || bb.H == 0) {
				bad = append(bad, name(n))
			}
			continue
		}
		switch n.Kind() {
		case "Divider", "Positioned", "Image", "SVG":
			continue
		}
		if bb.W == 0 || bb.H == 0 {
			bad = append(bad, name(n))
		}
	}
	return bad
}

func name(n tree.Node) string {
	if id := n.Base().ID(); id != "" {
		return id
	}
	return n.Kind()
}

// shown reports whether a node and every ancestor are visible.
func shown(b *tree.NodeBase) bool {
	// A fully transparent node and its subtree draw nothing, so a panel
	// collapsed with opacity and height is not a zero-size mistake.
	if !b.Visible() || b.Opacity() == 0 {
		return false
	}
	below := b
	for p := b.Parent(); p != nil; p = p.Base().Parent() {
		if !p.Base().Visible() || p.Base().Opacity() == 0 {
			return false
		}
		// A collapsed TreeTable row deliberately has no room for its nested
		// child rows; they are not a layout bug. The parent row's own cells
		// stay visible because only a child TableRow below it is hidden.
		if row, ok := p.(*tree.TableRow); ok && !row.Expanded.Get() && tree.TreeTableOfRow(row) != nil {
			if _, childRow := below.Node().(*tree.TableRow); childRow {
				return false
			}
		}
		below = p.Base()
	}
	return true
}

// fontMeasurer measures with the same library the window uses, so a layout
// report matches the pixels.
type fontMeasurer struct{ lib *text.Library }

func (m fontMeasurer) Measure(s string, size, maxWidth float64) (float64, float64) {
	f := m.lib.Face(size, text.WeightRegular)
	if f == nil {
		return layout.FakeMeasurer{}.Measure(s, size, maxWidth)
	}
	return f.Measure(s, maxWidth)
}

func (m fontMeasurer) MeasureWeight(s string, size float64, weight int) (float64, float64) {
	f := m.lib.Face(size, text.Weight(weight))
	if f == nil {
		return layout.FakeMeasurer{}.MeasureWeight(s, size, weight)
	}
	return f.Measure(s, -1)
}

// paintTheme reads the root's theme so op colours match the design.
func paintTheme(tr *tree.Tree) *m3.Theme {
	if tr.Root.Theme.Get() == "dark" {
		return m3.Dark()
	}
	return m3.Light()
}
