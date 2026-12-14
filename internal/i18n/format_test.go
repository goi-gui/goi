package i18n

import (
	"testing"
	"time"
)

func TestFormatNumberAndCurrency(t *testing.T) {
	cases := []struct {
		lang string
		v    float64
		max  int
		want string
	}{
		{"en", 1234567.89, 2, "1,234,567.89"},
		{"tr", 1234567.89, 2, "1.234.567,89"},
		{"de", 1234.5, 2, "1.234,5"},
		{"ar", 1234, 0, "١٬٢٣٤"},
	}
	for _, c := range cases {
		if got := FormatNumber(c.lang, c.v, c.max); got != c.want {
			t.Errorf("FormatNumber(%s, %v) = %q, want %q", c.lang, c.v, got, c.want)
		}
	}
	if got := FormatCurrency("en", 1234.5, "USD"); got != "$ 1,234.50" {
		t.Errorf("en USD = %q", got)
	}
	if got := FormatCurrency("tr", 1234.5, "TRY"); got != "₺ 1.234,50" {
		t.Errorf("tr TRY = %q", got)
	}
	if got := FormatCurrency("en", 10, "NOPE"); got != "10.00 NOPE" {
		t.Errorf("unknown currency = %q", got)
	}
}

func TestFormatDateLegacy(t *testing.T) {
	d := time.Date(2026, 12, 14, 15, 4, 0, 0, time.UTC)
	cases := []struct {
		lang, style, want string
	}{
		{"en", "short", "12/14/2026"},
		{"en", "medium", "Dec 14, 2026"},
		{"en", "long", "December 14, 2026"},
		{"en", "time", "3:04 PM"},
		{"en", "datetime", "Dec 14, 2026 3:04 PM"},
		{"tr", "short", "14.12.2026"},
		{"tr", "medium", "14 Ara 2026"},
		{"tr", "long", "14 Aralık 2026"},
		{"tr", "time", "15:04"},
		{"de", "long", "14. Dezember 2026"},
		{"fr", "medium", "14 déc. 2026"},
		{"es", "long", "14 de diciembre de 2026"},
		{"ja", "medium", "2026年12月14日"},
		{"tr-TR", "medium", "14 Ara 2026"},
		{"xx", "medium", "Dec 14, 2026"},
	}
	for _, c := range cases {
		if got := FormatDate(c.lang, d, c.style); got != c.want {
			t.Errorf("FormatDate(%s, %q) = %q, want %q", c.lang, c.style, got, c.want)
		}
	}
}

func TestParseDateAndUnix(t *testing.T) {
	for _, s := range []string{"2026-12-14", "2026-12-14 15:04", "2026-12-14T15:04:05Z"} {
		if _, ok := ParseDate(s); !ok {
			t.Errorf("ParseDate(%q) failed", s)
		}
	}
	if _, ok := ParseDate("not a date"); ok {
		t.Fatal("a bad date parsed")
	}
	if got := DateFromUnix(0).Unix(); got != 0 {
		t.Fatalf("unix seconds = %d", got)
	}
	if got := DateFromUnix(1700000000000).UnixMilli(); got != 1700000000000 {
		t.Fatalf("unix millis = %d", got)
	}
}
