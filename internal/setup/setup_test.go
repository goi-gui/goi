package setup

import (
	"fmt"
	"strings"
	"testing"

	"testing/fstest"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/gosetup"
	"github.com/goi-gui/goi/internal/schema"
	"github.com/goi-gui/goi/internal/setupcompile"
	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/internal/tree"
	"github.com/traefik/yaegi/stdlib"
)

func parse(t *testing.T, src string) *syntax.File {
	t.Helper()
	f, diag := syntax.ParseNamed([]byte(src), "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	return f
}

func TestSetupValuesAndFunctions(t *testing.T) {
	f := parse(t, `setup {
	import "strings"

	var name = "Kaan"

	func greet(n string) string {
		return "Hi, " + strings.TrimSpace(n)
	}
}

Window { Text { text: greet(name) } }`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	sc := r.For(f.Src, "")
	if sc == nil {
		t.Fatal("no scope for the file")
	}
	if v, ok := sc.Value("name"); !ok || v != "Kaan" {
		t.Fatalf("name = %v, %v", v, ok)
	}
	v, found, err := sc.Call("greet", []any{" Ada "})
	if err != nil || !found || v != "Hi, Ada" {
		t.Fatalf("greet = %v, %v, %v", v, found, err)
	}
	if _, found, _ := sc.Call("missing", nil); found {
		t.Fatal("a missing function was found")
	}
}

// TestSetupFunctionTypedNumbers converts an argument into the parameter's own
// numeric type. The generated call used to pass the interpreter's int to a
// uint parameter, which fails to compile even though the setup is valid Go.
func TestSetupFunctionTypedNumbers(t *testing.T) {
	f := parse(t, `setup {
	func env(v uint) string {
		switch v {
		case 1:
			return "Inside"
		case 2:
			return "Outside"
		default:
			return "Unknown"
		}
	}

	func signed(v int8) int8       { return v }
	func wide(v int64) int64       { return v }
	func short(v int16) int16      { return v }
	func tiny(v int32) int32       { return v }
	func small(v uint8) uint8      { return v }
	func medium(v uint16) uint16   { return v }
	func huge(v uint64) uint64     { return v }
	func pointer(v uintptr) uintptr { return v }
	func letter(v byte) byte       { return v }
	func symbol(v rune) rune       { return v }
	func ratio(v float32) float32  { return v }
	func factor(v float64) float64 { return v }
	func many(v ...uint8) uint8    { return v[0] }
	func pair(usage, capacity uint) uint { return usage*1000000 + capacity }
}

Window { }`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	sc := r.For(f.Src, "")
	if sc == nil {
		t.Fatal("no scope for the file")
	}
	if v, found, err := sc.Call("env", []any{2}); err != nil || !found || v != "Outside" {
		t.Fatalf("env = %v, %v, %v", v, found, err)
	}
	usageArg, capacityArg := any(1), any(2)
	for name, tc := range map[string]struct {
		arg  any
		want string
	}{
		"signed":  {-3, "-3"},
		"wide":    {7, "7"},
		"short":   {7, "7"},
		"tiny":    {7, "7"},
		"small":   {7, "7"},
		"medium":  {7, "7"},
		"huge":    {7, "7"},
		"pointer": {7, "7"},
		"letter":  {7, "7"},
		"symbol":  {7, "7"},
		"ratio":   {7, "7"},
		"factor":  {7, "7"},
		"many":    {7, "7"},
	} {
		// Two names in one declaration take their own argument, not the first
		// one twice: `usage, capacity uint` is the shape the termhub byte
		// counter uses.
		if v, found, err := sc.Call("pair", []any{usageArg, capacityArg}); err != nil || !found || fmt.Sprint(v) != "1000002" {
			t.Fatalf("pair = %v, %v, %v", v, found, err)
		}
		v, found, err := sc.Call(name, []any{tc.arg})
		if err != nil || !found || fmt.Sprint(v) != tc.want {
			t.Fatalf("%s = %v, %v, %v; want %s", name, v, found, err, tc.want)
		}
	}
}

func TestSetupLoadsOnlyItsFile(t *testing.T) {
	f := parse(t, `setup {
	var count = 3
}

Window { Text { text: "x" } }`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.For("Other.goi", "") != nil {
		t.Fatal("a scope leaked to another file")
	}
}

func TestSetupErrorNamesTheFile(t *testing.T) {
	f := parse(t, `setup {
	var name = "Kaan"
	var broken = missingName
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	// A broken file is compiled when something reads it, not at load.
	if sc := r.For(f.Src, ""); sc == nil {
		t.Fatal("no scope for the broken file")
	}
	if err := r.Err(); err == nil || !strings.Contains(err.Error(), "Main.goi:3:") {
		t.Fatalf("error = %v", err)
	}
}

func TestSetupCompilesLazilyInOneMachine(t *testing.T) {
	f := parse(t, `setup {
	var count int
	func inc() { count++ }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	p := r.programs[f.Src]
	if p == nil {
		t.Fatal("setup did not register a program")
	}
	if p.compiled || p.newFn.IsValid() {
		t.Fatal("setup compiled before a scope asked for it")
	}
	a, _ := r.For(f.Src, "Main.goi#1").(*programInstance)
	b, _ := r.For(f.Src, "Main.goi#2").(*programInstance)
	if a == nil || b == nil || !p.compiled {
		t.Fatal("setup did not compile on first use")
	}
	if a.p.m != b.p.m {
		t.Fatal("instances did not share one machine")
	}
	if _, found, err := a.Call("inc", nil); err != nil || !found {
		t.Fatalf("inc = %v, %v", found, err)
	}
	if v, _ := b.Value("count"); v != 0 {
		t.Fatalf("second instance count = %v, want 0", v)
	}
}

func TestProgramsShareOneInterpreterAcrossFiles(t *testing.T) {
	f := parse(t, `setup {
	import "strings"

	var count int
	func inc() { count++ }
	func clean(s string) string { return strings.TrimSpace(s) }
}

Window {}`)
	g, diag := syntax.ParseNamed([]byte(`setup {
	var count int
	func inc() { count++ }
}

Window {}`), "Other.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	r, err := New(append(f.Setups, g.Setups...), f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	fp := r.programs[f.Src]
	if fp == nil {
		t.Skip("the first setup did not compile to a program")
	}
	gp := r.programs[g.Src]
	if gp == nil {
		t.Fatal("the second setup did not compile to a program")
	}
	if fp.m != gp.m {
		t.Fatal("files got separate machines")
	}
	for i := 0; i < 2; i++ {
		src := []string{f.Src, g.Src}[i]
		sc := r.For(src, "x#1")
		if _, _, err := sc.Call("inc", nil); err != nil {
			t.Fatalf("%s inc: %v", src, err)
		}
	}
	if v, _ := r.For(f.Src, "x#2").Value("count"); v != 0 {
		t.Fatalf("a new instance inherited state: %v", v)
	}
}

// TestLazyScopeSharesPureCalls covers the interpreter fallback, which a
// composite setup function signature still forces in the dev path.
func TestLazyScopeSharesPureCalls(t *testing.T) {
	f := parse(t, `setup {
	import "strings"

	var count int

	func first(xs []string) string { return xs[0] }
	func inc() { count++ }
	func greet(n string) string { return "Hi, " + strings.TrimSpace(n) }

	type T struct{ n int }

	func (t T) Double() int { return t.n + count }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	sc, ok := r.For(f.Src, "Main.goi#1").(*lazyScope)
	if !ok {
		t.Fatal("a fragment instance was not lazy")
	}
	if v, found, err := sc.Call("greet", []any{" Ada "}); err != nil || !found || v != "Hi, Ada" {
		t.Fatalf("greet = %v, %v, %v", v, found, err)
	}
	if sc.private != nil {
		t.Fatal("a pure function copied the interpreter")
	}
	if _, found, err := sc.Call("inc", nil); err != nil || !found {
		t.Fatalf("inc = %v, %v", found, err)
	}
	if sc.private == nil {
		t.Fatal("a stateful function stayed on the shared base")
	}
}

func TestProgramSharesOneInterpreter(t *testing.T) {
	f := parse(t, `setup {
	var count int

	func inc() { count++ }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := r.For(f.Src, "Main.goi#1").(*programInstance)
	b, _ := r.For(f.Src, "Main.goi#2").(*programInstance)
	if a == nil || b == nil {
		t.Fatal("the file did not compile to a shared program")
	}
	if a.p != b.p {
		t.Fatal("instances compiled separate interpreters")
	}
	if _, found, err := a.Call("inc", nil); err != nil || !found {
		t.Fatalf("inc = %v, %v", found, err)
	}
	if v, _ := b.Value("count"); v != 0 {
		t.Fatalf("second instance count = %v, want 0", v)
	}
	if _, found, _ := a.Call("missing", nil); found {
		t.Fatal("a missing function was found")
	}
}

func TestSetupMethodsAndVariadicCompileToTheProgram(t *testing.T) {
	f := parse(t, `setup {
	type point struct{ n int }

	func (p point) Double() int { return p.n * 2 }

	var count int
	func inc() { count++ }
	func scaled() int { return point{n: count}.Double() }
	func sum(xs ...int) int {
		n := 0
		for _, x := range xs {
			n += x
		}
		return n
	}
	func join(prefix string, xs ...string) string {
		s := prefix
		for _, x := range xs {
			s += x
		}
		return s
	}
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatalf("method file did not compile to a program: %v", r.Err())
	}
	sc := r.For(f.Src, "x")
	for _, tc := range []struct {
		name string
		args []any
		want any
	}{
		{"sum", []any{1, 2, 3}, 6},
		{"join", []any{"a", "b", "c"}, "abc"},
	} {
		v, found, err := sc.Call(tc.name, tc.args)
		if err != nil || !found || v != tc.want {
			t.Fatalf("%s = %v, %v, %v, want %v", tc.name, v, found, err, tc.want)
		}
	}
	if v, _, _ := sc.Call("scaled", nil); v != 0 {
		t.Fatalf("scaled = %v", v)
	}
	_, _, _ = sc.Call("inc", nil)
	if v, _, _ := sc.Call("scaled", nil); v != 2 {
		t.Fatalf("scaled after inc = %v", v)
	}
}

// TestSetupMethodReadingStateCompiles: a method that reads a factory-local
// variable routes through the instance's method table.
func TestSetupMethodReadingStateCompiles(t *testing.T) {
	f := parse(t, `setup {
	var count int
	func inc() { count++ }

	type T struct{ n int }
	func (t T) Plus() int { return t.n + count }
	func total() int { return T{n: 1}.Plus() }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatalf("a method reading setup state stayed on the fallback: %v", r.Err())
	}
	sc := r.For(f.Src, "x")
	v, _, err := sc.Call("total", nil)
	if err != nil || fmt.Sprint(v) != "1" {
		t.Fatalf("total = %v, %v", v, err)
	}
}

func TestSetupImportsUsedPackagesAndDropsUnusedOnes(t *testing.T) {
	f := parse(t, `setup {
	import "strings"

	func label() string { return fmt.Sprintf("%d", 7) }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	p := r.programs[f.Src]
	if p == nil {
		t.Fatalf("setup did not compile to a program: %v", r.Err())
	}
	paths := map[string]bool{}
	for _, im := range p.imports {
		paths[im.Path] = true
	}
	if !paths["fmt"] || paths["strings"] {
		t.Fatalf("imports = %v", p.imports)
	}
	v, found, err := r.For(f.Src, "").Call("label", nil)
	if err != nil || !found || v != "7" {
		t.Fatalf("label = %v, %v, %v", v, found, err)
	}
}

func TestSetupDoesNotImportAShadowedName(t *testing.T) {
	f := parse(t, `setup {
	type box struct{ n int }
	func label() int {
		fmt := box{n: 4}
		return fmt.n
	}
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	p := r.programs[f.Src]
	if p == nil {
		t.Fatalf("setup did not compile to a program: %v", r.Err())
	}
	if len(p.imports) != 0 {
		t.Fatalf("a local fmt was imported: %v", p.imports)
	}
	if v, _, err := r.For(f.Src, "").Call("label", nil); err != nil || fmt.Sprint(v) != "4" {
		t.Fatalf("label = %v, %v", v, err)
	}
}

func TestSetupAutoImportWithStateMethod(t *testing.T) {
	f := parse(t, `setup {
	import "sort"

	var seen int

	type T struct{ n int }
	func (x T) Label() string { return fmt.Sprintf("%d/%d", x.n, seen) }
	func label() string { return T{n: 3}.Label() }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatalf("a state-reading method stayed on the fallback: %v", r.Err())
	}
	if v, _, err := r.For(f.Src, "").Call("label", nil); err != nil || v != "3/0" {
		t.Fatalf("label = %v, %v", v, err)
	}
}

func TestStdPackageTableMatchesYaegi(t *testing.T) {
	for name, p := range gosetup.StdPackages() {
		if _, ok := stdlib.Symbols[p+"/"+name]; !ok {
			t.Fatalf("std package %q maps to %q, which the interpreter does not have", name, p)
		}
	}
}

func TestSetupLifecycleMountsEachInstanceOnce(t *testing.T) {
	f := parse(t, `setup {
	var mounted bool
	var order string

	func onMount() {
		mounted = true
		order += "m"
	}
	func onUnmount() { order += "u" }
	func state() string { return fmt.Sprintf("%v/%s", mounted, order) }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	a := r.For(f.Src, "a")
	b := r.For(f.Src, "b")
	if _, found, _ := a.Call("onMount", nil); found || a.HasFunc("onMount") {
		t.Fatal("onMount is visible to the design")
	}
	var posts []func()
	r.Start(func(fn func()) { posts = append(posts, fn) }, func(err error) { t.Error(err) })
	if len(posts) != 2 {
		t.Fatalf("queued %d mounts, want 2", len(posts))
	}
	for len(posts) > 0 {
		fn := posts[0]
		posts = posts[1:]
		fn()
	}
	if v, _, _ := a.Call("state", nil); v != "true/m" {
		t.Fatalf("a = %v", v)
	}
	if v, _, _ := b.Call("state", nil); v != "true/m" {
		t.Fatalf("b = %v", v)
	}
	r.Unmount()
	if v, _, _ := a.Call("state", nil); v != "true/mu" {
		t.Fatalf("a after unmount = %v", v)
	}
}

// TestSetupBeforeMountRunsOnBind: onBeforeMount runs when the instance is
// bound, before any frame, and before onMount which still waits for Start. It
// works on both the shared program and the fallback interpreter.
func TestSetupBeforeMountRunsOnBind(t *testing.T) {
	for _, tc := range []struct{ name, extra string }{
		{"program", ""},
		{"fallback", "\n\tfunc first(xs []string) string { return xs[0] }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := parse(t, `setup {
	var order string`+tc.extra+`

	func onBeforeMount() { order += "b" }
	func onMount() { order += "m" }
	func onUnmount() { order += "u" }
	func state() string { return order }
}

Window {}`)
			r, err := New(f.Setups, f.Stores, f.Shapes)
			if err != nil {
				t.Fatal(err)
			}
			tr, err := tree.Build(f, &tree.Hooks{})
			if err != nil {
				t.Fatal(err)
			}
			sc := r.For(f.Src, "a")
			if _, found, _ := sc.Call("onBeforeMount", nil); found {
				t.Fatal("onBeforeMount is visible to the design")
			}
			r.Bind(tr)
			if v, _, _ := sc.Call("state", nil); v != "b" {
				t.Fatalf("after bind = %v, want b", v)
			}
			var posts []func()
			r.Start(func(fn func()) { posts = append(posts, fn) }, func(err error) { t.Error(err) })
			for len(posts) > 0 {
				fn := posts[0]
				posts = posts[1:]
				fn()
			}
			if v, _, _ := sc.Call("state", nil); v != "bm" {
				t.Fatalf("after start = %v, want bm", v)
			}
			r.SetVisible(f.Src, "a", false)
			if v, _, _ := sc.Call("state", nil); v != "bmu" {
				t.Fatalf("after hide = %v, want bmu", v)
			}
			r.SetVisible(f.Src, "a", true)
			if v, _, _ := sc.Call("state", nil); v != "bmub" {
				t.Fatalf("after show = %v, want bmub", v)
			}
			for len(posts) > 0 {
				fn := posts[0]
				posts = posts[1:]
				fn()
			}
			r.Unmount()
			if v, _, _ := sc.Call("state", nil); v != "bmubmu" {
				t.Fatalf("after unmount = %v, want bmubmu", v)
			}
		})
	}
}

func TestSetupLifecycleWithStateMethod(t *testing.T) {
	f := parse(t, `setup {
	var mounted bool

	type T struct{ n int }
	func (x T) Plus() int {
		if mounted {
			return x.n
		}
		return 0
	}

	func onMount() { mounted = true }
	func answer() int { return T{n: 7}.Plus() }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatalf("a state-reading method stayed on the fallback: %v", r.Err())
	}
	sc := r.For(f.Src, "x")
	var posts []func()
	r.Start(func(fn func()) { posts = append(posts, fn) }, func(err error) { t.Error(err) })
	for len(posts) > 0 {
		fn := posts[0]
		posts = posts[1:]
		fn()
	}
	if v, _, _ := sc.Call("answer", nil); fmt.Sprint(v) != "7" {
		t.Fatalf("value = %v", v)
	}
	r.Unmount()
}

func TestSetupLifecycleMountsAScopeOnlyUsedForHooks(t *testing.T) {
	f := parse(t, `setup {
	var mounted bool
	func onMount() { mounted = true }
}

Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	r.Note(f.Src, "frag#1")
	var posts []func()
	r.Start(func(fn func()) { posts = append(posts, fn) }, func(err error) { t.Error(err) })
	for len(posts) > 0 {
		fn := posts[0]
		posts = posts[1:]
		fn()
	}
	sc := r.For(f.Src, "frag#1")
	if v, ok := sc.Value("mounted"); !ok || fmt.Sprint(v) != "true" {
		t.Fatalf("mounted = %v, %v", v, ok)
	}
}

// TestSetupSharedMachineAndImports covers the memory work: one interpreter is
// shared by every file, a file compiles on first use, and only the packages a
// file imports are registered.
func TestSetupSharedMachineAndImports(t *testing.T) {
	setups := []syntax.Setup{
		{Src: "A.goi", Code: `func label() string { return fmt.Sprintf("%d", 1) }`},
		{Src: "B.goi", Code: `import "strings"

var n int
func clean(s string) string { return strings.TrimSpace(s) }`},
		{Src: "C.goi", Code: `var count int
func inc() { count++ }`},
	}
	r, err := New(setups, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := r.programs["A.goi"], r.programs["B.goi"], r.programs["C.goi"]
	if a == nil || b == nil || c == nil {
		t.Fatal("a setup did not compile to a program")
	}
	if a.m != b.m || b.m != c.m {
		t.Fatal("files did not share one machine")
	}
	if a.compiled || b.compiled || c.compiled {
		t.Fatal("a file compiled before first use")
	}
	sa := r.For("A.goi", "")
	if v, _, err := sa.Call("label", nil); err != nil || v != "1" {
		t.Fatalf("label = %v, %v", v, err)
	}
	if !a.compiled || b.compiled || c.compiled {
		t.Fatal("first use compiled the wrong files")
	}
	if !a.m.registered["fmt/fmt"] {
		t.Fatal("fmt was not registered for the file that uses it")
	}
	before := len(a.m.registered)
	sc := r.For("C.goi", "x")
	if _, _, err := sc.Call("inc", nil); err != nil {
		t.Fatal(err)
	}
	if len(a.m.registered) != before {
		t.Fatal("a file with no imports registered another package")
	}
	clean := r.For("B.goi", "")
	if v, _, err := clean.Call("clean", []any{"  x "}); err != nil || v != "x" {
		t.Fatalf("clean = %v, %v", v, err)
	}
}

// TestProgramHasNoPackageGlobals keeps the shared interpreter safe: Yaegi
// stores package globals by slot, so a generated file must keep props and
// store inside the factory instead.
func TestProgramHasNoPackageGlobals(t *testing.T) {
	f := parse(t, `store Test { value string onOpen func(id string) }
props { title string }
setup { func label() string { return props.title } }
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	p := r.programs[f.Src]
	if p == nil {
		t.Fatal("the setup did not compile to a program")
	}
	for _, line := range strings.Split(p.src, "\n") {
		if strings.HasPrefix(line, "var ") {
			t.Errorf("generated package declares a global: %s", line)
		}
	}
}

// TestMethodReadsPropsAndStore keeps a setup method on the shared program:
// the method asks the running instance instead of a package global.
func TestMethodReadsPropsAndStore(t *testing.T) {
	f := parse(t, `props { title string }
store Test { value string }
setup {
	type Label struct{}
	func (Label) Text() string { return props.title + store.Test.value }
}
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatal("a method reading props/store forced the fallback interpreter")
	}
	if err := r.CompileAll(); err != nil {
		t.Fatal(err)
	}
}

func TestMethodReadsStoreAtRuntime(t *testing.T) {
	f := parse(t, `store Test { value string }
setup {
	type Label struct{}
	func (Label) Text() string { return store.Test.value }
	func run() string { var l Label; return l.Text() }
}
Window { Text { id: out text: run() } }`)
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	tr.SetStoreData("Test", "value", "x")
	tr.ApplyExpressions()
	n, _ := tr.ByID("out")
	if v, _ := n.Base().PropValue("text"); v != "x" {
		t.Fatalf("text = %#v", v)
	}
}

// TestIDNamedInlineKeepsTheFactoryVariable: an element id may share a name with
// a generated local, but the factory's own inline closure must win.
func TestIDNamedInlineKeepsTheFactoryVariable(t *testing.T) {
	f := parse(t, `setup { func ping() {} }
Window { Column { Button { id: inline onClick: func() { ping() } } } }`)
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if p := r.programs[f.Src]; p == nil {
		t.Fatal("the setup did not compile to a program")
	}
	if err := r.CompileAll(); err != nil {
		t.Fatal(err)
	}
}

// TestInlineCapturesStartAtZeroPerFunction pins the factory contract: each
// inline call receives only its own captures, so every case indexes from zero
// instead of continuing the previous function's count.
func TestInlineCapturesStartAtZeroPerFunction(t *testing.T) {
	f := parse(t, "store App {\n\trows []row\n\tonID func(id string)\n\tonName func(name string)\n}\n"+
		"type row struct {\n\tid string\n\ttitle string\n}\n"+
		"setup {}\n"+
		"Window {\n\tColumn {\n\t\tfor _, r := range store.App.rows {\n"+
		"\t\t\tButton { label: \"id\" onClick: func() { store.App.onID(r.id) } }\n"+
		"\t\t\tButton { label: \"title\" onClick: func() { store.App.onName(r.title) } }\n"+
		"\t\t}\n\t}\n}\n")
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	p := r.programs[f.Src]
	if p == nil {
		t.Fatal("the setup did not compile to a program")
	}
	if got := strings.Count(p.src, "goiCap[0]"); got != 2 {
		t.Fatalf("goiCap[0] appears %d times, want one per function:\n%s", got, p.src)
	}
	if strings.Contains(p.src, "goiCap[1]") {
		t.Fatalf("a function indexes a capture it was not given:\n%s", p.src)
	}
}

// TestReleaseDropsRemovedRowState keeps a list from growing one setup instance
// per row it ever held: a removed row's fragment gives its state back.
func TestReleaseDropsRemovedRowState(t *testing.T) {
	fsys := fstest.MapFS{
		"stores/S.store.goi": {Data: []byte(`store S { rows []item }
type item struct {
	id int
}
`)},
		"Main.goi": {Data: []byte(`import Child "./Child.goi"

Window {
	Column {
		for _, r := range store.S.rows {
			Child {
				key:  r.id
				item: r
			}
		}
	}
}
`)},
		"Child.goi": {Data: []byte(`props {
	item item
}

setup {
	var open = false
}

Column {
	if open {
		Text { text: "open" }
	} else {
		Text { text: "closed" }
	}
}
`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	for i := 0; i < 30; i++ {
		tr.SetStoreData("S", "rows", []any{map[string]any{"id": i}})
		if err := tr.Err(); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(r.scopes); got > 8 {
		t.Fatalf("%d setup scopes after 30 fills, want the removed rows released", got)
	}
}

// TestSetupFunctionWithErrorUsesProgram: a setup function may return one value
// and an error, as the docs say. The shared program used to reject that shape
// and fall back to a whole interpreter; it now generates the error check.
func TestSetupFunctionWithErrorUsesProgram(t *testing.T) {
	f := parse(t, `setup {
	import "errors"

	func risky() (int, error) { return 7, nil }
	func fail() error { return errors.New("no") }
}

Window { Text { text: formatf("%d", risky()) } }`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatal("a function returning an error fell back to the interpreter")
	}
	sc := r.For(f.Src, "")
	if v, found, err := sc.Call("risky", nil); err != nil || !found || v != 7 {
		t.Fatalf("risky = %v, %v, %v", v, found, err)
	}
	if _, found, err := sc.Call("fail", nil); err == nil || !found || !strings.Contains(err.Error(), "no") {
		t.Fatalf("fail = %v, %v, want the error", found, err)
	}
}

// TestFunctionValueStaysPerInstance: a setup variable holding a function may
// close over setup state, so a lazy instance must copy its interpreter before
// calling it instead of mutating the shared base.
func TestFunctionValueStaysPerInstance(t *testing.T) {
	f := parse(t, `setup {
	var count int
	var inc = func() { count++ }
}
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] != nil {
		t.Skip("a function value compiles to the shared program")
	}
	a := r.For(f.Src, "x#1")
	b := r.For(f.Src, "x#2")
	if _, found, err := a.Call("inc", nil); err != nil || !found {
		t.Fatalf("inc = %v, %v", found, err)
	}
	if v, _ := b.Value("count"); v != 0 {
		t.Fatalf("second instance count = %v, want 0", v)
	}
}

// TestFunctionValueReassignment: a setup variable holding a function can be
// reassigned; the cached reflect.Value must not keep calling the old closure.
func TestFunctionValueReassignment(t *testing.T) {
	f := parse(t, `setup {
	var f = func() string { return "a" }
	func setB() { f = func() string { return "b" } }
}
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	sc := r.For(f.Src, "x#1")
	if v, found, err := sc.Call("f", nil); err != nil || !found || v != "a" {
		t.Fatalf("f = %v, %v, %v", v, found, err)
	}
	if _, found, err := sc.Call("setB", nil); err != nil || !found {
		t.Fatalf("setB = %v, %v", found, err)
	}
	if v, found, err := sc.Call("f", nil); err != nil || !found || v != "b" {
		t.Fatalf("f after setB = %v, %v, %v, want b", v, found, err)
	}
}

// TestFallbackSetupRunsInlineHandlers: the per-instance interpreter also
// compiles inline handlers, so a file forced to the fallback path still has
// working buttons.
func TestFallbackSetupRunsInlineHandlers(t *testing.T) {
	f := parse(t, `setup {
	type T struct{ n int }
	var count int
	func (t T) M() int { return count }
	func bump() { count++ }
}
Window { Button { id: b onClick: func() { bump() } } }`)
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no button")
	}
	n.Base().Click.Emit(tree.ClickEvent{})
	if v, _ := r.For(f.Src, "").Value("count"); v != 1 {
		t.Fatalf("count = %v, want 1", v)
	}
}

// TestStoreWritesThroughCalls: a method or a builtin can mutate a store value
// without an assignment; the file must still flush after the call.
func TestStoreWritesThroughCalls(t *testing.T) {
	for _, code := range []string{
		`func f() { store.App.b.Inc() }`,
		`func f() { delete(store.App.m, "k") }`,
		`func f() { clear(store.App.m) }`,
		`func f() { copy(store.App.s, other) }`,
		`func f() { sort.Slice(store.App.rows, nil) }`,
	} {
		if !setupcompile.StoreWrites(code) {
			t.Errorf("storeWrites(%q) = false", code)
		}
	}
}

// TestUnmountRunsWhenARowLeaves: a list row that leaves the tree releases its
// setup instance and runs onUnmount, so resources opened by onMount are closed.
func TestUnmountRunsWhenARowLeaves(t *testing.T) {
	fsys := fstest.MapFS{
		"stores/S.store.goi": {Data: []byte(`store S {
	rows []item
	onMount()
	onUnmount()
}
type item struct { id int }
`)},
		"Main.goi": {Data: []byte(`import Child "./Child.goi"
Window { Column {
	for _, row := range store.S.rows {
		Child { key: row.id item: row }
	}
} }
`)},
		"Child.goi": {Data: []byte(`props { item item }
setup {
	var marker = 1
	func onMount() { store.S.onMount() }
	func onUnmount() { store.S.onUnmount() }
}
Text { text: formatf("%d", props.item.id + marker) }
`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	var mounts, unmounts int
	if err := tr.SetStoreHandler("S.onMount", func() { mounts++ }); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetStoreHandler("S.onUnmount", func() { unmounts++ }); err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("S", "rows", []any{
		map[string]any{"id": 1},
		map[string]any{"id": 2},
	})
	tr.Walk(func(n tree.Node) {
		b := n.Base()
		if b.AST != nil && b.AST.Scope != "" {
			r.Note(b.AST.Src, b.InstanceID())
		}
	})
	r.Start(func(fn func()) { fn() }, func(err error) { t.Error(err) })
	if mounts != 2 {
		t.Fatalf("mounts = %d, want 2", mounts)
	}
	tr.SetStoreData("S", "rows", []any{map[string]any{"id": 1}})
	if unmounts != 1 {
		t.Fatalf("unmounts = %d, want 1", unmounts)
	}
}

// TestStatefulThroughCalls: a function that calls a stateful function, or a
// method that reads setup state, is stateful itself; a lazy instance must copy
// its interpreter before the call.
func TestStatefulThroughCalls(t *testing.T) {
	f := parse(t, `setup {
	var count int
	func inc() { count++ }
	func twice() { inc(); inc() }
	type T struct{}
	func (T) bump() { count++ }
	func bump() { var t T; t.bump() }
}
Window {}`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] != nil {
		t.Skip("the method reading state falls back")
	}
	a, ok := r.For(f.Src, "x#1").(*lazyScope)
	if !ok {
		t.Fatal("not a lazy scope")
	}
	b, ok := r.For(f.Src, "x#2").(*lazyScope)
	if !ok {
		t.Fatal("not a lazy scope")
	}
	if _, found, err := a.Call("twice", nil); err != nil || !found {
		t.Fatalf("twice = %v, %v", found, err)
	}
	if a.private == nil {
		t.Fatal("a function calling a stateful function stayed on the shared base")
	}
	if v, _ := b.Value("count"); v != 0 {
		t.Fatalf("second instance count = %v, want 0", v)
	}
	if _, found, err := a.Call("bump", nil); err != nil || !found {
		t.Fatalf("bump = %v, %v", found, err)
	}
	if v, _ := b.Value("count"); v != 0 {
		t.Fatalf("second instance count after bump = %v, want 0", v)
	}
}

// TestMethodLocalPropsShadowsState: a method's own variable named props must
// not be rewritten to the fragment's props. The shared program still compiles
// and the local wins.
func TestMethodLocalPropsShadowsState(t *testing.T) {
	f := parse(t, `setup {
	type box struct{ n int }
	func (b box) get() int { return b.n }
	func (b box) local() int {
		props := b
		return props.get()
	}
	func compute() int { return box{n: 7}.local() }
}
Window { Text { text: formatf("%d", compute()) } }`)
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if r.programs[f.Src] == nil {
		t.Fatalf("method with a local props fell back: %v", r.Err())
	}
	sc := r.For(f.Src, "x")
	if v, found, err := sc.Call("compute", nil); err != nil || !found || v != 7 {
		t.Fatalf("value = %v, %v, %v", v, found, err)
	}
}

// TestFallbackInlineUsesProps: a fallback file's inline handler reads its
// instance props and calls the callback the caller passed.
func TestFallbackInlineUsesProps(t *testing.T) {
	fsys := fstest.MapFS{
		"Main.goi": {Data: []byte(`import Child "./Child.goi"
store S { onOpen func(v string) }
Window { Child { onOpen: func(v string) { store.S.onOpen(v) } } }
`)},
		"Child.goi": {Data: []byte(`props { onOpen func(v string) }
setup {
	type T struct{ n int }
	var x int
	func (t T) M() int { return x }
}
Button { id: b label: "open" onClick: func() { props.onOpen("x") } }
`)},
	}
	b, diag := asset.Load(fsys, "Main.goi")
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := NewFile(b.File)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(b.File, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	tr.Walk(func(n tree.Node) {
		b := n.Base()
		if b.AST != nil && b.AST.Scope != "" {
			r.Note(b.AST.Src, b.InstanceID())
		}
	})
	var got []string
	if err := tr.SetStoreHandler("S.onOpen", func(v string) { got = append(got, v) }); err != nil {
		t.Fatal(err)
	}
	n, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no button")
	}
	n.Base().Click.Emit(tree.ClickEvent{})
	if len(got) != 1 || got[0] != "x" {
		t.Fatalf("got %v", got)
	}
}

// TestFallbackInlineWritesStore: a fallback inline handler can assign a store
// value; the wrapper publishes the change after the handler returns.
func TestFallbackInlineWritesStore(t *testing.T) {
	f := parse(t, `store S { n int }
setup {
	type T struct{ n int }
	func (t T) M() int { return store.S.n }
}
Window { Button { id: b onClick: func() { store.S.n = 3 } } }`)
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	n, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no button")
	}
	n.Base().Click.Emit(tree.ClickEvent{})
	if v, _ := tr.Data("S.n"); v != 3 && v != float64(3) {
		t.Fatalf("S.n = %v, want 3", v)
	}
}

// TestFallbackInlineNodeMethod: a fallback inline handler can drive an element
// by id, such as p.toggle().
func TestFallbackInlineNodeMethod(t *testing.T) {
	f := parse(t, `setup {
	type T struct{ n int }
	var x int
	func (t T) M() int { return x }
}
Window {
	Popover {
		id: p
		Button { id: b label: "toggle" onClick: func() { p.toggle() } }
	}
}`)
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	n, ok := tr.ByID("b")
	if !ok {
		t.Fatal("no button")
	}
	n.Base().Click.Emit(tree.ClickEvent{})
	pop, ok := tr.ByID("p")
	if !ok {
		t.Fatal("no popover")
	}
	if !pop.(*tree.Popover).Shown.Get() {
		t.Fatal("popover did not toggle")
	}
}

// TestFallbackInlineCapturesRow: the fallback factory converts a loop row into
// the declared shape before the inline handler runs.
func TestFallbackInlineCapturesRow(t *testing.T) {
	f := parse(t, `store S {
	rows []item
	open func(id int)
}
type item struct { id int }
setup {
	type T struct{ n int }
	var x int
	func (t T) M() int { return x }
}
Window {
	Column {
		for _, row := range store.S.rows {
			Button { id: b onClick: func() { store.S.open(row.id) } }
		}
	}
}`)
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	var got []int
	if err := tr.SetStoreHandler("S.open", func(id int) { got = append(got, id) }); err != nil {
		t.Fatal(err)
	}
	tr.SetStoreData("S", "rows", []any{map[string]any{"id": 7}})
	var btn tree.Node
	tr.Walk(func(n tree.Node) {
		if btn == nil && n.Kind() == "Button" {
			btn = n
		}
	})
	if btn == nil {
		t.Fatal("no button")
	}
	btn.Base().Click.Emit(tree.ClickEvent{})
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("got %v", got)
	}
}

// TestProgramPureSetupCallDoesNotFlushStore: a setup file that only reads the
// store must not republish every field after a pure setup call, which would
// bump DataVersion and rebuild every store-driven loop.
func TestProgramPureSetupCallDoesNotFlushStore(t *testing.T) {
	f := parse(t, `store S { n int }
setup {
	func read() int { return store.S.n }
}
Window { Text { text: formatf("%d", read()) } }`)
	r, err := NewFile(f)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := tree.Build(f, &tree.Hooks{Setup: r.For, SetupHas: r.Has, Release: r.Release})
	if err != nil {
		t.Fatal(err)
	}
	r.Bind(tr)
	sc := r.For(f.Src, "")
	if sc == nil {
		t.Fatal("no scope")
	}
	before := tr.DataVersion()
	if v, found, err := sc.Call("read", nil); err != nil || !found || fmt.Sprint(v) != "0" {
		t.Fatalf("read = %v, %v, %v", v, found, err)
	}
	if after := tr.DataVersion(); after != before {
		t.Fatalf("pure setup call bumped DataVersion from %d to %d", before, after)
	}
}
