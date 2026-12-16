package setup

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
	"github.com/goi-gui/goi/setupgen"
)

func TestCompileProgramsGeneratesNativePackages(t *testing.T) {
	src := "setup {\n\tvar count = 0\n\tfunc inc() { count++ }\n}\nWindow {\n\tText { id: unusedLabel text: formatf(\"%d\", count) }\n\tButton { label: \"Go\" onClick: inc } Button { label: \"X\" onClick: func() {} }\n}"
	f, diag := syntax.ParseNamed([]byte(src), "ui/Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	programs, unsupported, err := CompilePrograms(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(unsupported) != 0 || len(programs) != 1 {
		t.Fatalf("programs=%d unsupported=%v", len(programs), unsupported)
	}
	p := programs[0]
	if p.Src != "ui/Main.goi" || !strings.Contains(p.Source, "setupgen.RegisterCompiled(\"ui/Main.goi\"") {
		t.Fatalf("generated program = %+v", p)
	}
	if !strings.Contains(p.Source, "_ = unusedLabel") {
		t.Fatalf("generated program leaves an unused id proxy:\n%s", p.Source)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "setup.go", p.Source, parser.AllErrors); err != nil {
		t.Fatalf("generated source does not parse: %v\n%s", err, p.Source)
	}
}

func TestCompileProgramsReportsUnsupportedFallback(t *testing.T) {
	src := "setup {\n\tvar f = func() {}\n}\nWindow { Button { onClick: f } }\n"
	f, diag := syntax.ParseNamed([]byte(src), "ui/Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	programs, unsupported, err := CompilePrograms(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(programs) != 0 || len(unsupported) != 1 || !strings.Contains(unsupported[0], "function") {
		t.Fatalf("programs=%d unsupported=%v", len(programs), unsupported)
	}
}

type nativeSetupFake struct {
	Value       func(string) any
	Call        func(string, []any) (any, error)
	BeforeMount func()
	Mount       func()
	Unmount     func()
	SyncProps   func()
	SyncStore   func()
	Props       func() any
	Store       func() any
}

func TestCompiledProgramUsesRegisteredNativeFactory(t *testing.T) {
	const srcPath = "test/native_setup.goi"
	count := 0
	setupgen.RegisterCompiled(srcPath, func(func() map[string]any) any {
		return &nativeSetupFake{
			Value: func(name string) any {
				if name == "count" {
					return count
				}
				return nil
			},
			Call: func(name string, args []any) (any, error) {
				if name == "inc" {
					count++
				}
				return nil, nil
			},
			Props: func() any { return nil },
			Store: func() any { return nil },
		}
	}, setupgen.NewBridge())
	src := "setup {\n\tvar count = 0\n\tfunc inc() { count++ }\n}\nWindow { Text { text: count } Button { onClick: inc } }\n"
	f, diag := syntax.ParseNamed([]byte(src), srcPath)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	p, err := newProgram(f.Setups[0], nil, nil, nil, nil, 0, newMachine())
	if err != nil {
		t.Fatal(err)
	}
	if p.compiledNew == nil || p.bridge == nil {
		t.Fatal("newProgram did not pick the registered native factory")
	}
	if err := p.compile(); err != nil {
		t.Fatal(err)
	}
	inst := p.newInstance(func() map[string]any { return nil })
	if inst == nil {
		t.Fatal("compiled factory produced no instance")
	}
	if v, ok := inst.Value("count"); !ok || v != 0 {
		t.Fatalf("count before inc = %v ok=%v", v, ok)
	}
	if _, found, err := inst.Call("inc", nil); err != nil || !found {
		t.Fatalf("inc call found=%v err=%v", found, err)
	}
	if v, ok := inst.Value("count"); !ok || v != 1 {
		t.Fatalf("count after inc = %v ok=%v", v, ok)
	}
}
