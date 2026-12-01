package tree

import (
	"runtime"
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/i18n"
)

// TestOSExpression covers the platform global: a design can hide a title bar
// it did not write for this OS.
func TestOSExpression(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Rectangle { id: box visible: app.os == "linux" width: 40 height: 20 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetViewport(800, 600)
	tr.ApplyExpressions()
	box := tr.ids["box"].Base()
	if got, want := box.Visible(), runtime.GOOS == "linux"; got != want {
		t.Fatalf("visible = %v on %s", got, runtime.GOOS)
	}
}

// TestThemeExpressions covers the point of the expression layer: a view can ask
// about the scheme and pick a value, and it must follow a later switch.
func TestThemeExpressions(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		theme: light
		Column {
			Text { id: label text: app.dark ? "Dark" : "Light" color: app.dark ? theme.onSurface : theme.onPrimary }
			Rectangle { id: box visible: app.dark width: 40 height: 20 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetViewport(800, 600)
	tr.ApplyExpressions()
	label := tr.ids["label"].Base()
	if got, _ := label.PropValue("text"); got != "Light" {
		t.Fatalf("light text = %v", got)
	}
	if got := label.colorRoleFor("color"); got != "theme:onPrimary" {
		t.Fatalf("light role = %q", got)
	}
	if box := tr.ids["box"].Base(); box.Visible() {
		t.Fatal("box is visible in light mode")
	}

	tr.Root.Theme.Set("dark")
	tr.ApplyExpressions()
	if got, _ := label.PropValue("text"); got != "Dark" {
		t.Fatalf("dark text = %v", got)
	}
	if got := label.colorRoleFor("color"); got != "theme:onSurface" {
		t.Fatalf("dark role = %q", got)
	}
	if box := tr.ids["box"].Base(); !box.Visible() {
		t.Fatal("box is hidden in dark mode")
	}

	// Re-evaluating an unchanged expression must not keep the tree dirty, or
	// the frame loop would never go idle.
	tr.ids["label"].Base().ClearDirty()
	tr.ids["box"].Base().ClearDirty()
	tr.ApplyExpressions()
	if _, dirty := tr.ids["box"].Base().Dirty(); dirty {
		t.Fatal("unchanged expression marked the node dirty")
	}
}

// TestWindowExpressions checks the size globals and that a comparison result can
// feed a numeric property.
func TestWindowExpressions(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Rectangle { id: wide visible: window.width >= 640 width: window.width / 2 height: 20 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetViewport(800, 600)
	tr.ApplyExpressions()
	wide := tr.ids["wide"].Base()
	if !wide.Visible() {
		t.Fatal("wide layout should show the rectangle")
	}
	if wide.Width() != 400 {
		t.Fatalf("width = %v, want 400", wide.Width())
	}
	tr.SetViewport(400, 600)
	tr.ApplyExpressions()
	if wide.Visible() {
		t.Fatal("narrow layout should hide the rectangle")
	}
}

// TestStringConcat keeps `text: a.text + "!"` working.
func TestStringConcat(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Text { id: a text: "Hi" }
			Text { id: b text: a.text + "!" }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.ApplyExpressions()
	if got, _ := tr.ids["b"].Base().PropValue("text"); got != "Hi!" {
		t.Fatalf("text = %v", got)
	}
}

// TestGoSetTakesThePropertyFromItsExpression is the theme-switch case: a design
// that starts on `app.systemMode` must still let Go pick a scheme, and the
// frame loop must not put the expression's value back.
func TestGoSetTakesThePropertyFromItsExpression(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		theme: app.systemMode
		Text { id: label text: app.mode }
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetSystemMode(ModeLight)
	tr.ApplyExpressions()
	label := tr.ids["label"].(*Text)
	if got := tr.Root.Theme.Get(); got != "light" {
		t.Fatalf("theme = %q, want the desktop's light", got)
	}
	if got := label.Text.Get(); got != "light" {
		t.Fatalf("text = %q", got)
	}

	// Go takes both properties over, the way the gallery's switch does.
	tr.Root.Theme.Set("dark")
	tr.SetMode(ModeDark)
	tr.ApplyExpressions()
	label.Text.Set("manual")
	tr.SetSystemMode(ModeLight)
	tr.ApplyExpressions()

	if got := tr.Root.Theme.Get(); got != "dark" {
		t.Fatalf("theme = %q, the expression overwrote a Go value", got)
	}
	if got := label.Text.Get(); got != "manual" {
		t.Fatalf("text = %q, the expression overwrote a Go value", got)
	}

	// The expression still owns a property Go never wrote.
	tr, diag = BuildSource([]byte(`Window {
		theme: app.systemMode
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetSystemMode(ModeDark)
	tr.ApplyExpressions()
	if got := tr.Root.Theme.Get(); got != "dark" {
		t.Fatalf("theme = %q, want it to follow the desktop", got)
	}
	tr.SetSystemMode(ModeLight)
	tr.ApplyExpressions()
	if got := tr.Root.Theme.Get(); got != "light" {
		t.Fatalf("theme = %q after the desktop switched", got)
	}
}

// TestTranslateExpression covers t(...) end to end: a plain key, a nested key,
// format arguments, the key itself for a miss, and a language switch that is
// read again on the next expression pass.
func TestTranslateExpression(t *testing.T) {
	cat, err := i18n.Load(fstest.MapFS{
		"i18n/en.json": &fstest.MapFile{Data: []byte(`{
			"welcome": "Welcome",
			"settings": {"theme": "Theme"},
			"hello": "Hello %s",
			"count": "%d items"
		}`)},
		"i18n/tr.json": &fstest.MapFile{Data: []byte(`{
			"welcome": "Hoşgeldiniz",
			"settings": {"theme": "Tema"},
			"hello": "Merhaba %s"
		}`)},
	}, "i18n")
	if err != nil {
		t.Fatal(err)
	}
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Text { id: plain text: t("welcome") }
			Text { id: nested text: t("settings.theme") }
			Text { id: filled text: t("hello", "Kaan") }
			Text { id: miss text: t("nope.key") }
			Text { id: lang text: app.language }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetI18n(cat)
	tr.SetSystemLanguage("tr")
	tr.ApplyExpressions()
	text := func(id string) string { return tr.ids[id].(*Text).Text.Get() }
	if got := text("plain"); got != "Hoşgeldiniz" {
		t.Fatalf("plain = %q", got)
	}
	if got := text("nested"); got != "Tema" {
		t.Fatalf("nested = %q", got)
	}
	if got := text("filled"); got != "Merhaba Kaan" {
		t.Fatalf("filled = %q", got)
	}
	if got := text("miss"); got != "nope.key" {
		t.Fatalf("miss = %q, want the key", got)
	}
	// No SetLanguage yet, so the design follows the desktop.
	if got := text("lang"); got != "tr" {
		t.Fatalf("app.language = %q, want the system language", got)
	}

	// A language the design does not ship uses the fallback entry by entry.
	tr.SetFallbackLanguage("en")
	tr.SetLanguage("de")
	tr.ApplyExpressions()
	if got := text("plain"); got != "Welcome" {
		t.Fatalf("fallback = %q", got)
	}
	if got := text("filled"); got != "Hello Kaan" {
		t.Fatalf("fallback format = %q", got)
	}
	// A key the fallback does not have is still the key, not blank.
	if got := text("miss"); got != "nope.key" {
		t.Fatalf("unpaired key = %q, want the key", got)
	}

	tr.SetLanguage("en")
	tr.ApplyExpressions()
	if got := text("lang"); got != "en" {
		t.Fatalf("explicit app.language = %q", got)
	}
}

// TestTranslateIntegerVerb keeps %d working: a design number is a float64 and
// has to reach fmt as an integer, the same rule formatf follows.
func TestTranslateIntegerVerb(t *testing.T) {
	cat, err := i18n.Load(fstest.MapFS{
		"i18n/en.json": &fstest.MapFile{Data: []byte(`{"count": "%d items"}`)},
	}, "i18n")
	if err != nil {
		t.Fatal(err)
	}
	tr, diag := BuildSource([]byte(`Window {
		Column { Text { id: label text: t("count", 1 + 2) } }
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetI18n(cat)
	tr.SetLanguage("en")
	tr.ApplyExpressions()
	if got := tr.ids["label"].(*Text).Text.Get(); got != "3 items" {
		t.Fatalf("text = %q", got)
	}
}

// TestExpressionPassAllocationBudget guards the per-frame cost: every frame
// re-evaluates every expression, so the unchanged case must not build literals
// or the reference chain. Reading a property still boxes its value into `any`,
// which is the one allocation left per reference.
func TestExpressionPassAllocationBudget(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Text { id: a text: "x" }
			Text { id: b text: a.text }
			Rectangle { id: box width: 120 }
			Rectangle { id: box2 width: box.width height: 10 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetViewport(800, 600)
	tr.ApplyExpressions()
	// Two reference reads (b.text, box.width) plus the write that follows each;
	// the literal construction and the cycle chain cost nothing.
	if n := testing.AllocsPerRun(50, tr.ApplyExpressions); n > 3 {
		t.Fatalf("expression pass allocates %.1f times, want at most 3", n)
	}
}

// TestModuloExpression drives `i % 2 == 0` from a bridge value: the remainder
// changes the condition without rebuilding the tree.
func TestModuloExpression(t *testing.T) {
	tr, diag := BuildSource([]byte(`store Test { n float64 }
Window {
		Column {
			Rectangle { id: even visible: store.Test.n % 2 == 0 width: 10 height: 10 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetStoreData("Test", "n", 4.0)
	tr.ApplyExpressions()
	if !tr.ids["even"].Base().Visible() {
		t.Fatal("4 is even but the rectangle is hidden")
	}
	tr.SetStoreData("Test", "n", 5.0)
	tr.ApplyExpressions()
	if tr.ids["even"].Base().Visible() {
		t.Fatal("5 is odd but the rectangle is visible")
	}
	tr.SetStoreData("Test", "n", 0.0)
	tr.ApplyExpressions()
	if !tr.ids["even"].Base().Visible() {
		t.Fatal("0 is even but the rectangle is hidden")
	}
}

// TestModuloLoopCondition is the exact design shape `if i % 2 == 0` inside a
// loop: each row keeps its own scope and only the matching arm shows.
func TestModuloLoopCondition(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			for i := range 4 {
				if i % 2 == 0 {
					Text { text: "even" }
				} else {
					Text { text: "odd" }
				}
			}
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	var shown []string
	for _, n := range tr.All() {
		tx, ok := n.(*Text)
		if ok && tx.Visible() {
			shown = append(shown, tx.Text.Get())
		}
	}
	if got, want := len(shown), 4; got != want {
		t.Fatalf("visible rows = %d (%v), want %d", got, shown, want)
	}
	if shown[0] != "even" || shown[1] != "odd" || shown[2] != "even" || shown[3] != "odd" {
		t.Fatalf("rows = %v, want even odd even odd", shown)
	}
}

// TestParentExpressions: `parent` reads the box an element lives in, the step
// chains, an id can start the walk, and a parent's percentage is read after it
// resolves.
func TestParentExpressions(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			size: 70
			Icon { id: icon width: parent.width / 2 height: parent.height / 2 }
			Row {
				width:  60
				height: 20
				Text { id: fromIcon width: icon.parent.width / 4 }
				Text { id: fromGrand width: parent.parent.width / 7 }
			}
		}
		Column {
			id:    pct
			width: 50%
			Rectangle { id: half width: parent.width / 2 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetViewport(400, 300)
	tr.ApplyExpressions()
	want := map[string]float64{"icon": 35, "fromIcon": 17.5, "fromGrand": 10}
	for id, w := range want {
		got, _ := tr.ids[id].Base().PropValue("width")
		if got != w {
			t.Errorf("%s width = %v, want %v", id, got, w)
		}
	}
	if h, _ := tr.ids["icon"].Base().PropValue("height"); h != 35.0 {
		t.Errorf("icon height = %v, want 35", h)
	}
	// A percentage is resolved when its parent is placed; layout must then
	// re-read the child in the same pass.
	tr.ids["pct"].Base().ResolveSize(400, 300)
	tr.ids["half"].Base().ResolveSize(400, 300)
	if w, _ := tr.ids["pct"].Base().PropValue("width"); w != 200.0 {
		t.Fatalf("pct width = %v, want 200", w)
	}
	if w, _ := tr.ids["half"].Base().PropValue("width"); w != 100.0 {
		t.Fatalf("half width = %v, want 100", w)
	}
}

// TestSizePercentResolvesBothAxes: the size shorthand takes a percentage and
// follows the parent's width and height, not one shared axis.
func TestSizePercentResolvesBothAxes(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		Column {
			Rectangle { id: half size: 50% }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.ids["half"].Base().ResolveSize(400, 300)
	if w, _ := tr.ids["half"].Base().PropValue("width"); w != 200.0 {
		t.Fatalf("size width = %v, want 200", w)
	}
	if h, _ := tr.ids["half"].Base().PropValue("height"); h != 150.0 {
		t.Fatalf("size height = %v, want 150", h)
	}
}
