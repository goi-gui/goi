package i18n

import (
	"testing"
	"testing/fstest"
)

func TestPluralCategories(t *testing.T) {
	cases := []struct {
		lang string
		n    float64
		want string
	}{
		{"en", 1, "one"},
		{"en", 2, "other"},
		{"en", 0, "other"},
		{"tr", 1, "one"},
		{"tr", 3, "other"},
		{"fr", 0, "one"},
		{"fr", 2, "other"},
		{"ru", 1, "one"},
		{"ru", 2, "few"},
		{"ru", 5, "many"},
		{"ru", 11, "many"},
		{"ru", 21, "one"},
		{"ru", 22, "few"},
		{"pl", 1, "one"},
		{"pl", 2, "few"},
		{"pl", 5, "many"},
		{"ar", 0, "zero"},
		{"ar", 1, "one"},
		{"ar", 2, "two"},
		{"ar", 3, "few"},
		{"ar", 11, "many"},
		{"ja", 1, "other"},
		{"ja", 2, "other"},
		{"unknown", 1, "one"},
	}
	for _, c := range cases {
		if got := PluralCategory(c.lang, c.n); got != c.want {
			t.Errorf("PluralCategory(%s, %v) = %q, want %q", c.lang, c.n, got, c.want)
		}
	}
}

func TestPluralAndGenderLookup(t *testing.T) {
	b, err := Load(fstest.MapFS{
		"i18n/en.json": &fstest.MapFile{Data: []byte(`{
			"cart": {"items": {"one": "%s item", "other": "%s items"}},
			"friend": {"male": "He", "female": "She", "other": "They"},
			"plain": "Plain"
		}`)},
		"i18n/tr.json": &fstest.MapFile{Data: []byte(`{
			"cart": {"items": {"one": "%s ürün", "other": "%s ürün"}},
			"friend": {"female": "O"}
		}`)},
	}, "i18n")
	if err != nil {
		t.Fatal(err)
	}
	if got := b.TranslatePlural("en", "en", "cart.items", 1, "1"); got != "1 item" {
		t.Fatalf("en one = %q", got)
	}
	if got := b.TranslatePlural("en", "en", "cart.items", 3, "3"); got != "3 items" {
		t.Fatalf("en other = %q", got)
	}
	if got := b.TranslatePlural("tr", "en", "cart.items", 3, "3"); got != "3 ürün" {
		t.Fatalf("tr other = %q", got)
	}
	if got := b.TranslatePlural("de", "en", "cart.items", 1, "1"); got != "1 item" {
		t.Fatalf("fallback plural = %q", got)
	}
	if got := b.TranslatePlural("en", "en", "plain", 1); got != "Plain" {
		t.Fatalf("bare key = %q", got)
	}
	if got := b.TranslateGender("en", "en", "friend", "female"); got != "She" {
		t.Fatalf("female = %q", got)
	}
	if got := b.TranslateGender("tr", "en", "friend", "male"); got != "He" {
		t.Fatalf("fallback gender = %q", got)
	}
	if got := b.TranslateGender("en", "en", "friend", "unknown"); got != "They" {
		t.Fatalf("other gender = %q", got)
	}
	if got := b.TranslatePlural("en", "en", "missing", 1); got != "missing" {
		t.Fatalf("missing plural = %q", got)
	}
}

// TestPluralFallbackUsesFallbackCategory: the category belongs to the language
// whose catalog is being read. English has no "two" form; an Arabic fallback
// must not be probed with English's "other".
func TestPluralFallbackUsesFallbackCategory(t *testing.T) {
	b, err := Load(fstest.MapFS{
		"i18n/en.json": &fstest.MapFile{Data: []byte(`{"n": {"other": "%d things"}}`)},
		"i18n/ar.json": &fstest.MapFile{Data: []byte(`{"n": {"zero": "zero", "one": "one", "two": "two", "few": "few", "many": "many", "other": "other"}}`)},
	}, "i18n")
	if err != nil {
		t.Fatal(err)
	}
	if got := b.TranslatePlural("en", "ar", "n", 2); got != "two" {
		t.Fatalf("fallback two = %q, want arabic two", got)
	}
	if got := b.TranslatePlural("en", "en", "n", 2, 2); got != "2 things" {
		t.Fatalf("active other = %q", got)
	}
}

func TestPluralFractionCategories(t *testing.T) {
	cases := []struct {
		lang string
		n    float64
		want string
	}{
		{"fr", 1.5, "one"},
		{"pt", 0.5, "one"},
		{"cs", 1.5, "many"},
		{"sk", 2.5, "many"},
		{"lt", 1.5, "many"},
	}
	for _, c := range cases {
		if got := PluralCategory(c.lang, c.n); got != c.want {
			t.Errorf("PluralCategory(%s, %v) = %q, want %q", c.lang, c.n, got, c.want)
		}
	}
}
