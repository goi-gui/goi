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

	wantLine := at(t, src, "store.Lang.selectLang()", 0).Line
	var found bool
	for _, d := range c.diagnostics(uri) {
		if strings.Contains(d.Message, "not enough arguments") {
			found = true
			if d.Range.Start.Line != wantLine {
				t.Fatalf("diagnostic line = %d, want %d", d.Range.Start.Line, wantLine)
			}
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
	for _, tc := range []struct {
		needle string
		delta  int
	}{{"lang.Title", len("lang.")}, {"selectLang(lang.", len("selectLang(lang.")}} {
		got := items(at(t, src, tc.needle, tc.delta))
		if !got["Title"] || !got["Code"] {
			t.Fatalf("%s offered %v", tc.needle, got)
		}
	}
	store := items(at(t, src, "store.Lang.", len("store.Lang.")))
	if !store["selectLang"] || !store["selectedLang"] {
		t.Fatalf("store.Lang offered %v", store)
	}
	if store["Title"] || store["Code"] || store["goiSync"] {
		t.Fatalf("store.Lang offered internals or the setup type fields: %v", store)
	}
}

// TestInlineHandlerSeesFragmentProps: a fragment with props and only inline
// handlers has no setup block, yet its handler must complete props members.
func TestInlineHandlerSeesFragmentProps(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	src := "props {\n\ttitle string\n}\nColumn {\n\tButton { onClick: func() { _ = props. } }\n}\n"
	uri := writeDesign(t, dir, "Card.goi", src)
	c.openDoc(uri, src)
	list := completionAt(t, c, uri, src, "props.")
	var found bool
	for _, it := range list.Items {
		if it.Label == "title" {
			found = true
		}
	}
	if !found {
		t.Fatalf("props.title missing from inline handler completion: %+v", list.Items)
	}
}
