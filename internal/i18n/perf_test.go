package i18n

import (
	"testing"
	"testing/fstest"
	"time"
)

func BenchmarkFeature_I18N(b *testing.B) {
	m := fstest.MapFS{
		"i18n/en.json": &fstest.MapFile{Data: []byte(`{"welcome":"Welcome %s","items.one":"%d item","items.other":"%d items","invite.male":"He invited you","invite.female":"She invited you","invite.other":"They invited you","settings.theme":"Theme"}`)},
		"i18n/tr.json": &fstest.MapFile{Data: []byte(`{"welcome":"Hoşgeldin %s","items.one":"%d öğe","items.other":"%d öğe","invite.male":"Seni davet etti","invite.female":"Seni davet etti","invite.other":"Seni davet etti"}`)},
	}
	bun, err := Load(m, "i18n")
	if err != nil {
		b.Fatal(err)
	}
	tm := time.Date(2026, 12, 15, 14, 35, 0, 0, time.UTC)
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		lang := "tr"
		if i%2 == 1 {
			lang = "en-US"
		}
		sink = bun.Translate(lang, "en", "welcome", "Kaan")
		sink += bun.TranslatePlural(lang, "en", "items", float64(i%7), int64(i%7))
		sink += bun.TranslateGender(lang, "en", "invite", []string{"female", "male", "other"}[i%3])
		sink += FormatNumber(lang, 1234567.891, 2)
		sink += FormatPercent(lang, 0.126, 1)
		sink += FormatCurrency(lang, 1499.5, "USD")
		sink += FormatDate(lang, tm, "medium")
		sink += FormatDate(lang, tm, "long")
		sink += FormatDate(lang, tm, "datetime")
		if _, ok := ParseDate("2026-12-15 14:35:00"); !ok {
			b.Fatal("parse date")
		}
	}
	_ = sink
}
