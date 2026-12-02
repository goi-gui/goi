package setup

import (
	"testing"

	"github.com/goi-gui/goi/internal/schema"
)

func TestInlineBodyImportsStdlib(t *testing.T) {
	f := parse(t, `store App { pick func() }
setup { func ping() { store.App.pick() } }
Window {
	Button {
		onClick: func() {
			fmt.Println("hi")
			ping()
		}
	}
}`)
	if _, diag := schema.Validate(f); !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	r, err := New(f.Setups, f.Stores, f.Shapes)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.CompileAll(); err != nil {
		t.Fatal(err)
	}
}
