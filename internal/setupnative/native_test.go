package setupnative

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/asset"
	_ "github.com/goi-gui/goi/internal/setupnative/fixturecounter"
	_ "github.com/goi-gui/goi/internal/setupnative/fixturemain"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
)

const (
	nativeStoreSource   = "store App {\n\tbump(v int)\n}\n"
	nativeMainSource    = "import \"./Counter.goi\"\n\nsetup {\n\tvar started = false\n\n\tfunc onMount() {\n\t\tstarted = true\n\t\tstore.App.bump(7)\n\t}\n\n\tfunc onUnmount() {\n\t\tstore.App.bump(9)\n\t}\n}\n\nWindow {\n\tColumn {\n\t\tCounter { title: \"One\" }\n\t\tCounter { title: \"Two\" }\n\t}\n}\n"
	nativeCounterSource = "props {\n\ttitle string\n}\n\nsetup {\n\timport \"fmt\"\n\n\tvar count int\n\tvar hits int\n\tvar runs int\n\n\tfunc label() string {\n\t\treturn fmt.Sprintf(\"%s:%d:%d:%d\", props.title, count, hits, runs)\n\t}\n\n\tfunc inc() {\n\t\tcount++\n\t\thits++\n\t}\n\n\tfunc doubled() int {\n\t\treturn box{n: 2}.Double()\n\t}\n\n\ttype box struct{ n int }\n\n\tfunc (b box) Double() int {\n\t\treturn b.n + count\n\t}\n\n\tfunc onBeforeMount() {\n\t\thits += 10\n\t}\n\n\tfunc onMount() {\n\t\thits += 5\n\t\teffect(func() { runs++ }, &count)\n\t}\n\n\tfunc onUnmount() {\n\t\thits = -1\n\t}\n}\n\nColumn {\n\tText { text: label() }\n\tButton { label: \"inc\" onClick: inc }\n\tButton { label: \"inline\" onClick: func() { inc(); store.App.bump(count) } }\n}\n"
)

func TestGeneratedNativeSetupFragmentsEffectsStoreAndVisibility(t *testing.T) {
	sub := fstest.MapFS{
		"App.store.goi": {Data: []byte(nativeStoreSource)},
		"Main.goi":      {Data: []byte(nativeMainSource)},
		"Counter.goi":   {Data: []byte(nativeCounterSource)},
	}
	bundle, diag := asset.Load(sub, "Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	raw, err := asset.EncodeCompiledBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	stripped, err := asset.DecodeCompiledBundle(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range stripped.File.Setups {
		if st.Code != "" {
			t.Fatalf("%s setup retained Go code", st.Src)
		}
	}
	for _, lit := range syntax.FuncLits(stripped.File) {
		if lit.Body != "" {
			t.Fatalf("%s inline function at %d retained Go code", lit.Src, lit.BodyAt)
		}
	}

	r, err := NewFile(stripped.File)
	if err != nil {
		t.Fatal(err)
	}
	if value, function := r.Has("Counter.goi", "count"); !value || function {
		t.Fatalf("Counter count = value %v function %v", value, function)
	}
	if value, function := r.Has("Counter.goi", "label"); value || !function {
		t.Fatalf("Counter label = value %v function %v", value, function)
	}
	if value, function := r.Has("Counter.goi", "onMount"); value || function {
		t.Fatalf("lifecycle hook leaked as a design name: value %v function %v", value, function)
	}

	var runErrs []error
	tr, err := tree.Build(stripped.File, &tree.Hooks{
		Setup:      r.For,
		SetupHas:   r.Has,
		Visibility: r.SetVisible,
		Release:    r.Release,
		Error:      func(err error) { runErrs = append(runErrs, err) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var bumps []int
	if err := tr.SetStoreHandler("App.bump", func(v int) { bumps = append(bumps, v) }); err != nil {
		t.Fatal(err)
	}

	// Note every fragment scope the tree holds, the way the UI does before Bind.
	seen := map[string]bool{}
	var scopes []string
	for _, n := range tr.All() {
		base := n.Base()
		if base == nil || base.AST == nil || base.AST.Src != "Counter.goi" || base.AST.Scope == "" {
			continue
		}
		id := base.InstanceID()
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		scopes = append(scopes, id)
		r.Note(base.AST.Src, id)
	}
	if len(scopes) != 2 {
		t.Fatalf("fragment scopes = %v, want one per Counter instance", scopes)
	}
	r.Note("Main.goi", "")
	r.Bind(tr)

	call := func(src, scope, name string, args ...any) any {
		t.Helper()
		v, found, err := r.For(src, scope).Call(name, args)
		if err != nil || !found {
			t.Fatalf("%s.%s found=%v err=%v", src, name, found, err)
		}
		return v
	}
	label := func(scope string) string {
		t.Helper()
		return call("Counter.goi", scope, "label").(string)
	}

	if got := label(scopes[0]); got != "One:0:10:0" {
		t.Fatalf("before mount = %q", got)
	}
	if got := label(scopes[1]); got != "Two:0:10:0" {
		t.Fatalf("second before mount = %q", got)
	}
	if got := call("Counter.goi", scopes[0], "doubled"); got != 2 {
		t.Fatalf("state-reading method result = %v, want 2", got)
	}

	r.Start(func(fn func()) { fn() }, func(err error) { runErrs = append(runErrs, err) })
	if got := label(scopes[0]); got != "One:0:15:0" {
		t.Fatalf("after mount = %q", got)
	}
	if len(bumps) != 1 || bumps[0] != 7 {
		t.Fatalf("Main onMount store calls = %v, want [7]", bumps)
	}

	buttons := map[string]map[string]*tree.Button{}
	for _, n := range tr.All() {
		b, ok := n.(*tree.Button)
		if !ok || b.AST == nil || b.AST.Src != "Counter.goi" {
			continue
		}
		scope := b.InstanceID()
		if buttons[scope] == nil {
			buttons[scope] = map[string]*tree.Button{}
		}
		buttons[scope][b.Label.Get()] = b
	}
	click := func(scope, label string) {
		t.Helper()
		b := buttons[scope][label]
		if b == nil {
			t.Fatalf("no %q button in scope %s", label, scope)
		}
		b.Click.Emit(tree.ClickEvent{})
	}

	click(scopes[0], "inc")
	if got := label(scopes[0]); got != "One:1:16:0" {
		t.Fatalf("after inc = %q", got)
	}
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := label(scopes[0]); got != "One:1:16:1" {
		t.Fatalf("after effect = %q", got)
	}
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := label(scopes[0]); got != "One:1:16:1" {
		t.Fatalf("unchanged pump fired effect: %q", got)
	}

	click(scopes[1], "inline")
	if got := label(scopes[1]); got != "Two:1:16:0" {
		t.Fatalf("after inline = %q", got)
	}
	if len(bumps) != 2 || bumps[1] != 1 {
		t.Fatalf("inline store calls = %v, want [7 1]", bumps)
	}

	r.SetVisible("Counter.goi", scopes[0], false)
	if _, _, err := r.For("Counter.goi", scopes[0]).Call("inc", nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := label(scopes[0]); got != "One:2:0:1" {
		t.Fatalf("hidden scope = %q", got)
	}
	r.SetVisible("Counter.goi", scopes[0], true)
	if got := label(scopes[0]); got != "One:2:15:1" {
		t.Fatalf("shown scope = %q", got)
	}
	if _, _, err := r.For("Counter.goi", scopes[0]).Call("inc", nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := label(scopes[0]); got != "One:3:16:2" {
		t.Fatalf("reshown effect = %q", got)
	}

	r.Release("Counter.goi", scopes[1])
	r.SetVisible("Counter.goi", scopes[1], true)
	if got := label(scopes[1]); got != "Two:0:15:0" {
		t.Fatalf("released scope was not recreated and mounted: %q", got)
	}
	r.Unmount()
	if len(bumps) < 3 || bumps[len(bumps)-1] != 9 {
		t.Fatalf("unmount store calls = %v, want final 9", bumps)
	}
	if len(runErrs) != 0 {
		t.Fatalf("runtime setup errors: %v", runErrs)
	}
}

func TestNativeSetupRequiresCompiledFactory(t *testing.T) {
	f := &syntax.File{Setups: []syntax.Setup{{Src: "Missing.goi"}}}
	if _, err := NewFile(f); err == nil || !strings.Contains(err.Error(), "was not compiled into this release build") {
		t.Fatalf("err = %v", err)
	}
}
