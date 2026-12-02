package setup

import (
	"testing"

	"github.com/goi-gui/goi/internal/schema"
)

func TestSetupTypeLoopCaptureCompiles(t *testing.T) {
	f := parse(t, `store App { pick func(code string) }
setup {
	var languages = []Lang{{Title: "ENG", Code: "en"}}
	type Lang struct {
		Title string
		Code  string
	}
}
Popover {
	$popover {
		for _, lang := range languages {
			Button { onClick: func() { store.App.pick(lang.Code) } }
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
