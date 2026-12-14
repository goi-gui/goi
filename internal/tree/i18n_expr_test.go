package tree

import (
	"testing"
	"testing/fstest"

	"github.com/goi-gui/goi/internal/i18n"
)

// TestPluralGenderAndFormatBuiltins drives tn, tg and the locale formatters
// through a design expression: language switches change the separators,
// plural category and date style.
func TestPluralGenderAndFormatBuiltins(t *testing.T) {
	cat, err := i18n.Load(fstest.MapFS{
		"i18n/en.json": &fstest.MapFile{Data: []byte(`{
			"cart": {"items": {"one": "%s item", "other": "%s items"}},
			"friend": {"male": "He", "female": "She", "other": "They"}
		}`)},
		"i18n/tr.json": &fstest.MapFile{Data: []byte(`{
			"cart": {"items": {"one": "%s ürün", "other": "%s ürün"}},
			"friend": {"female": "O"}
		}`)},
	}, "i18n")
	if err != nil {
		t.Fatal(err)
	}
	tr, diag := BuildSource([]byte(`store Test {
	Count  int
	Gender string
}
Window {
	Column {
		Text { id: plural text: tn("cart.items", store.Test.Count, formatNumber(store.Test.Count)) }
		Text { id: gender text: tg("friend", store.Test.Gender) }
		Text { id: money text: formatCurrency(1234.5, "TRY") }
		Text { id: date text: formatDate("2026-12-14", "medium") }
		Text { id: num text: formatNumber(1234567.89, 2) }
		Text { id: pct text: formatPercent(0.125, 1) }
	}
}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	tr.SetI18n(cat)
	tr.SetLanguage("tr")
	tr.SetFallbackLanguage("en")
	tr.SetStoreData("Test", "Count", 1)
	tr.SetStoreData("Test", "Gender", "female")
	tr.ApplyExpressions()
	text := func(id string) string { return tr.ids[id].(*Text).Text.Get() }
	if got := text("plural"); got != "1 ürün" {
		t.Fatalf("tr plural = %q", got)
	}
	if got := text("gender"); got != "O" {
		t.Fatalf("tr gender = %q", got)
	}
	if got := text("money"); got != "₺ 1.234,50" {
		t.Fatalf("tr money = %q", got)
	}
	if got := text("date"); got != "14 Ara 2026" {
		t.Fatalf("tr date = %q", got)
	}
	if got := text("num"); got != "1.234.567,89" {
		t.Fatalf("tr number = %q", got)
	}
	if got := text("pct"); got != "%12,5" {
		t.Fatalf("tr percent = %q", got)
	}

	tr.SetStoreData("Test", "Count", 3)
	tr.SetStoreData("Test", "Gender", "male")
	tr.SetLanguage("en")
	tr.ApplyExpressions()
	if got := text("plural"); got != "3 items" {
		t.Fatalf("en plural = %q", got)
	}
	if got := text("gender"); got != "He" {
		t.Fatalf("en gender = %q", got)
	}
	if got := text("money"); got != "TRY 1,234.50" {
		t.Fatalf("en money = %q", got)
	}
	if got := text("date"); got != "Dec 14, 2026" {
		t.Fatalf("en date = %q", got)
	}
	if got := text("num"); got != "1,234,567.89" {
		t.Fatalf("en number = %q", got)
	}
}
