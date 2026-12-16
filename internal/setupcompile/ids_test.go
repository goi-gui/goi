package setupcompile

import (
	"strings"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
)

func TestCompileProgramsDedupesRepeatedElementIDs(t *testing.T) {
	src := "Window { Column { Text { id: same text: \"a\" } Text { id: same text: \"b\" } Button { onClick: func() {} } } }"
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
	if n := strings.Count(programs[0].Source, "same := goiNode(\"same\")"); n != 1 {
		t.Fatalf("id proxy emitted %d times:\n%s", n, programs[0].Source)
	}
}
