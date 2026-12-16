//go:build goi_compiled

package ui

import (
	"encoding/base64"
	"testing"

	"github.com/goi-gui/goi/internal/asset"
	"github.com/goi-gui/goi/internal/syntax"
)

func TestCompiledDesignLoad(t *testing.T) {
	const name = "ui/CompiledTest.goi"
	f, diag := syntax.ParseNamed([]byte("Window { Text { text: \"hi\" } }"), name)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	raw, err := asset.EncodeCompiledBundle(&asset.Bundle{File: f, Files: []string{name}, Sources: map[string][]byte{name: []byte("src")}})
	if err != nil {
		t.Fatal(err)
	}
	RegisterCompiledDesign(name, base64.StdEncoding.EncodeToString(raw))
	b, err := loadBundle(nil, name)
	if err != nil {
		t.Fatal(err)
	}
	if b == nil || b.File == nil || b.File.Root == nil || b.File.Root.Name != "Window" {
		t.Fatalf("loaded compiled bundle = %+v", b)
	}
	if _, err := loadBundle(nil, "ui/NotCompiled.goi"); err == nil {
		t.Fatal("uncompiled design loaded without an error")
	}
}
