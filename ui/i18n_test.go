package ui

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/goi-gui/goi/internal/i18n"
)

// TestAppI18nFormatting covers the Go side of the locale helpers before a
// window exists: the active and fallback language still resolve the catalog.
func TestAppI18nFormatting(t *testing.T) {
	a := newHeadlessApp()
	cat, err := i18n.Load(fstest.MapFS{
		"i18n/en.json": &fstest.MapFile{Data: []byte(`{"hello": "Hello", "items": {"one": "%s item", "other": "%s items"}}`)},
		"i18n/tr.json": &fstest.MapFile{Data: []byte(`{"hello": "Merhaba", "items": {"one": "%s ürün", "other": "%s ürün"}}`)},
	}, "i18n")
	if err != nil {
		t.Fatal(err)
	}
	a.catalog = cat
	a.language = "tr"
	a.fallbackLanguage = "en"
	if got := a.Translate("hello"); got != "Merhaba" {
		t.Fatalf("Translate = %q", got)
	}
	if got := a.TranslatePlural("items", 2, a.FormatNumber(2)); got != "2 ürün" {
		t.Fatalf("TranslatePlural = %q", got)
	}
	if got := a.Translate("missing"); got != "missing" {
		t.Fatalf("missing = %q", got)
	}
	if got := a.FormatNumber(1234.5, 2); got != "1.234,5" {
		t.Fatalf("FormatNumber = %q", got)
	}
	if got := a.FormatCurrency(1234.5, "TRY"); got != "₺ 1.234,50" {
		t.Fatalf("FormatCurrency = %q", got)
	}
	d := time.Date(2026, 12, 14, 15, 4, 0, 0, time.UTC)
	if got := a.FormatDate(d); got != "14 Ara 2026" {
		t.Fatalf("FormatDate = %q", got)
	}
	if got := a.FormatDate(d, "long"); got != "14 Aralık 2026" {
		t.Fatalf("FormatDate long = %q", got)
	}
}
