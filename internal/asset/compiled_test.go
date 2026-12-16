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
	if len(got.File.Setups) != 1 || got.File.Setups[0].Code != "" {
		t.Fatalf("compiled setup retained Go code: %+v", got.File.Setups)
	}
	if b.File.Setups[0].Code == "" {
		t.Fatal("encoding cleared the original source tree")
	}
	wantLits := syntax.FuncLits(b.File)
	gotLits := syntax.FuncLits(got.File)
	if len(wantLits) != len(gotLits) {
		t.Fatalf("func literals = %d, want %d", len(gotLits), len(wantLits))
	}
	for i, want := range wantLits {
		if want.Body == "" || gotLits[i].Body != "" {
			t.Fatalf("func literal %d retained body: %q", i, gotLits[i].Body)
		}
		if syntax.FuncLitKey(gotLits[i]) != syntax.FuncLitKey(want) || gotLits[i].Src != want.Src {
			t.Fatalf("func literal %d identity changed", i)
		}
	}
	// Compare the syntax trees after removing the code we intentionally drop.
	wantCopy := *b.File
	wantCopy.Setups = append([]syntax.Setup(nil), b.File.Setups...)
	for i := range wantCopy.Setups {
		wantCopy.Setups[i].Code = ""
	}
	wantLitsCopy := syntax.FuncLits(&wantCopy)
	for _, lit := range wantLitsCopy {
		lit.Body = ""
	}
	if !reflect.DeepEqual(got.File, &wantCopy) || !reflect.DeepEqual(got.Files, b.Files) {
		t.Fatalf("round-trip differs: got=%#v want=%#v", got, &wantCopy)
	}
}
