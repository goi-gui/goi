package lsp

import "testing"

func TestPathAtRejectsClosedQuotesAndComments(t *testing.T) {
	cases := []struct {
		name string
		src  string
		off  int
		ok   bool
	}{
		{"import query", `import "goi://`, len(`import "goi://`), true},
		{"import closed", `import "x.goi"`, len(`import "x.goi"`), false},
		{"import trailing comment", "import \"x.goi\" // comment", len(`import "x.goi" // comm`), false},
		{"src open", `Window { Image { src: "./`, len(`Window { Image { src: "./`), true},
		{"src closed", `Window { Image { src: "./x.png"`, len(`Window { Image { src: "./x.png"`), false},
		{"property named important", `important: "x`, len(`important: "x`), false},
	}
	for _, tc := range cases {
		_, _, _, _, ok := pathAt([]byte(tc.src), tc.off)
		if ok != tc.ok {
			t.Errorf("%s: pathAt ok=%v, want %v", tc.name, ok, tc.ok)
		}
	}
}

func TestSlotPrefixFindsLenSlot(t *testing.T) {
	for _, text := range []string{"len($", "len($ch", "len($children)"} {
		off := len(text)
		if text == "len($children)" {
			off = len("len($ch")
		}
		if !slotPrefix(text, off) {
			t.Errorf("slotPrefix(%q, %d) = false, want true", text, off)
		}
	}
	for _, text := range []string{"len($children) + x", "len(children", "x"} {
		if slotPrefix(text, len(text)) {
			t.Errorf("slotPrefix(%q) = true, want false", text)
		}
	}
}
