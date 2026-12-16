package asset

import (
	"reflect"
	"testing"

	"github.com/goi-gui/goi/internal/syntax"
)

func TestCompiledBundleRoundTrip(t *testing.T) {
	src := `import "./Part.goi"

store Data {
	count int
	onInc  func()
}

type Row struct {
	id    string
	title string
}

setup {
	var x = 1
	func inc() { x++ }
}

Window {
	title: "Hi"
	Column {
		responsive: { narrow: 1, wide: 2 }
		background: linear-gradient(180deg, theme.primary 0%, #FFFFFF 100%)
		shadow: 0 2 4 #00000066
		transition: opacity 200ms, background 1s

		for _, r := range store.Data.rows {
			Text {
				key: r.id
				text: formatf("%s %s", r.title, t("key"))
				selected: r.id == "a" ? true : false
				onClick: func() { store.Data.onInc() }
			}
		}

		if 1 < 2 {
			Text { text: x }
		}

		Button {
			label: "Go"
			onClick: inc
		}
	}
}
`
	f, diag := syntax.ParseNamed([]byte(src), "Main.goi")
	if file, _ := syntax.ParseNamed([]byte("Column { }"), "Part.goi"); file != nil {
		_ = file
	}
	if !diag.Empty() {
		t.Fatalf("parse: %v", diag)
	}
	b := &Bundle{File: f, Files: []string{"Main.goi"}, Sources: map[string][]byte{"Main.goi": []byte(src)}}
	raw, err := EncodeCompiledBundle(b)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCompiledBundle(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Sources) != 0 {
		t.Fatalf("compiled bundle retained source files: %v", got.Sources)
	}
	if !reflect.DeepEqual(got.File, b.File) || !reflect.DeepEqual(got.Files, b.Files) {
		t.Fatalf("round-trip differs: got=%#v want=%#v", got, b)
	}
}
