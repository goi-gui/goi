package lsp

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestInlineBodyTypeChecksAndCompletes(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	body, err := os.ReadFile("testdata/inline_lang.goi")
	if err != nil {
		t.Fatal(err)
	}
	src := string(body)
	uri := writeDesign(t, dir, "main.goi", src)
	c.openDoc(uri, src)

	var found bool
	for _, d := range c.diagnostics(uri) {
		if strings.Contains(d.Message, "not enough arguments") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing inline body diagnostic: %v", c.diagnostics(uri))
	}

	items := func(pos position) map[string]bool {
		res := c.request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     pos,
		})
		var list completionList
		if err := json.Unmarshal(res, &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, it := range list.Items {
			out[it.Label] = true
		}
		return out
	}
	for _, needle := range []string{"label: lang.", "selectLang(lang."} {
		got := items(at(t, src, needle, len(needle)))
		if !got["Title"] || !got["Code"] {
			t.Fatalf("%s offered %v", needle, got)
		}
	}
}
