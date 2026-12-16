package setupcompile

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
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
	for _, want := range []string{"setupgen.Meta{", `Values: []string{"count"}`, `Funcs: []string{"inc"}`} {
		if !strings.Contains(p.Source, want) {
			t.Fatalf("generated program missing %q:\n%s", want, p.Source)
		}
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "setup.go", p.Source, parser.AllErrors); err != nil {
		t.Fatalf("generated source does not parse: %v\n%s", err, p.Source)
	}
}

func TestCompileProgramsCompilesFunctionVariables(t *testing.T) {
	src := "setup {\n\tvar f = func(x string) string { return x + \"!\" }\n}\nWindow { Text { text: f(\"a\") } Button { onClick: f } }\n"
	f, diag := syntax.ParseNamed([]byte(src), "ui/Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	programs, unsupported, err := CompilePrograms(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(unsupported) != 0 || len(programs) != 1 || !strings.Contains(programs[0].Source, "case \"f\":") {
		t.Fatalf("programs=%d unsupported=%v source=%s", len(programs), unsupported, programs[0].Source)
	}
}

func TestCompileProgramsOrdersFunctionInitializers(t *testing.T) {
	src := "setup {\n\ttype T struct{}\n\tvar x = helper()\n\tfunc helper() int { return 1 }\n}\nWindow { Text { text: \"x\" } }\n"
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
	srcOut := programs[0].Source
	if strings.Contains(srcOut, "case \"T\":") {
		t.Fatalf("setup type leaked into the value switch:\n%s", srcOut)
	}
	if strings.Index(srcOut, "helper = func") > strings.Index(srcOut, "x = helper()") {
		t.Fatalf("variable initializer runs before its helper assignment:\n%s", srcOut)
	}
}

func TestCompileProgramsCompilesStateReadingMethods(t *testing.T) {
	src := "setup {\n\tvar n = 0\n\ttype T struct{ n int }\n\tfunc (t T) M() int { return n }\n}\nWindow { Text { text: \"x\" } }\n"
	f, diag := syntax.ParseNamed([]byte(src), "ui/Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	programs, unsupported, err := CompilePrograms(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(unsupported) != 0 || len(programs) != 1 || !strings.Contains(programs[0].Source, "goiCurrentMethods") {
		t.Fatalf("programs=%d unsupported=%v", len(programs), unsupported)
	}
}

func TestCompileProgramsReportsUnsupportedFallback(t *testing.T) {
	src := "setup {\n\tfunc consume(xs []string) {}\n}\nWindow { Text { text: \"x\" } }\n"
	f, diag := syntax.ParseNamed([]byte(src), "ui/Main.goi")
	if !diag.Empty() {
		t.Fatal(diag)
	}
	programs, unsupported, err := CompilePrograms(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(programs) != 0 || len(unsupported) != 1 || !strings.Contains(unsupported[0], "non-primitive parameter") {
		t.Fatalf("programs=%d unsupported=%v", len(programs), unsupported)
	}
}

func TestNativeMetadataReadsDeclarationsWithoutSource(t *testing.T) {
	code := "import \"fmt\"\nvar n = 0\nvar f = func() int { return n }\ntype T struct{}\nfunc onMount() { fmt.Println(n) }\nfunc run() {}\n"
	values, funcs, hooks := NativeMetadata(code)
	if !hooks {
		t.Fatal("hooks = false")
	}
	if strings.Join(values, ",") != "T,f,n" {
		t.Fatalf("values = %v", values)
	}
	if strings.Join(funcs, ",") != "f,run" {
		t.Fatalf("funcs = %v", funcs)
	}
}
