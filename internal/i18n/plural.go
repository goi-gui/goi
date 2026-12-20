package i18n

import (
	"math"
	"strings"
)

// PluralCategory returns the CLDR plural category for n in lang: one, few,
// many, zero, two or other. The rules cover the common families; a language
// without a rule treats 1 as one and everything else as other.
func PluralCategory(lang string, n float64) string {
	base := baseLang(lang)
	n = math.Abs(n)
	integer := n == math.Trunc(n)
	i := int64(n)
	switch base {
	case "ar":
		if !integer {
			return "other"
		}
		switch {
		case i == 0:
			return "zero"
		case i == 1:
			return "one"
		case i == 2:
			return "two"
		case i%100 >= 3 && i%100 <= 10:
			return "few"
		case i%100 >= 11 && i%100 <= 99:
			return "many"
		}
		return "other"
	case "ru", "uk", "be", "sr", "hr", "bs":
		if !integer {
			return "other"
		}
		switch {
		case i%10 == 1 && i%100 != 11:
			return "one"
		case i%10 >= 2 && i%10 <= 4 && (i%100 < 12 || i%100 > 14):
			return "few"
		case i%10 == 0 || i%10 >= 5 || (i%100 >= 11 && i%100 <= 14):
			return "many"
		}
		return "other"
	case "pl":
		if !integer {
			return "other"
		}
		switch {
		case i == 1:
			return "one"
		case i%10 >= 2 && i%10 <= 4 && (i%100 < 12 || i%100 > 14):
			return "few"
		}
		return "many"
	case "cs", "sk":
		if !integer {
			return "many"
		}
		switch {
		case i == 1:
			return "one"
		case i >= 2 && i <= 4:
			return "few"
		}
		return "other"
	case "lt":
		if !integer {
			return "many"
		}
		switch {
		case i%10 == 1 && (i%100 < 11 || i%100 > 19):
			return "one"
		case i%10 >= 2 && i%10 <= 9 && (i%100 < 11 || i%100 > 19):
			return "few"
		}
		return "other"
	case "lv":
		if !integer {
			return "other"
		}
		switch {
		case i%10 == 0 || (i%100 >= 11 && i%100 <= 19):
			return "zero"
		case i%10 == 1 && i%100 != 11:
			return "one"
		}
		return "other"
	case "fr", "pt":
		if i == 0 || i == 1 {
			return "one"
		}
		return "other"
	case "ja", "zh", "ko", "vi", "th", "id", "ms", "lo", "km", "my":
		return "other"
	}
	if n == 1 {
		return "one"
	}
	return "other"
}

// LookupPlural returns the pattern for the category of n, then the catalog's
// "other" form, then the bare key. The caller needs the pattern to know which
// format verbs are integers.
func (b *Bundle) LookupPlural(lang, fallback, key string, n float64) (string, bool) {
	if b == nil {
		return "", false
	}
	if category := PluralCategory(lang, n); category != "other" {
		if s, ok := b.lookup(lang, key+"."+category); ok {
			return s, true
		}
	}
	if category := PluralCategory(fallback, n); category != "other" {
		if s, ok := b.lookup(fallback, key+"."+category); ok {
			return s, true
		}
	}
	if s, ok := b.Lookup(lang, fallback, key+".other"); ok {
		return s, true
	}
	return b.Lookup(lang, fallback, key)
}

// TranslatePlural resolves a plural entry and fills its format verbs. The
// chosen category comes from the active language's rules.
func (b *Bundle) TranslatePlural(lang, fallback, key string, n float64, args ...any) string {
	if s, ok := b.LookupPlural(lang, fallback, key, n); ok {
		return apply(s, args)
	}
	return key
}

// LookupGender returns the pattern for a gender, then "other", then the bare
// key. Gender is free text ("female", "male", "nonbinary", ...); a catalog
// uses the matching suffix.
func (b *Bundle) LookupGender(lang, fallback, key, gender string) (string, bool) {
	if b == nil {
		return "", false
	}
	gender = strings.ToLower(strings.TrimSpace(gender))
	if gender != "" && gender != "other" {
		if s, ok := b.lookup(lang, key+"."+gender); ok {
			return s, true
		}
		if s, ok := b.lookup(fallback, key+"."+gender); ok {
			return s, true
		}
	}
	if s, ok := b.Lookup(lang, fallback, key+".other"); ok {
		return s, true
	}
	return b.Lookup(lang, fallback, key)
}

// TranslateGender resolves a gender-specific entry and fills its format verbs.
func (b *Bundle) TranslateGender(lang, fallback, key, gender string, args ...any) string {
	if s, ok := b.LookupGender(lang, fallback, key, gender); ok {
		return apply(s, args)
	}
	return key
}

// baseLang returns the lower-case primary language of a code such as tr-TR.
func baseLang(code string) string {
	code = strings.TrimSpace(code)
	if i := strings.IndexAny(code, "-_"); i > 0 {
		code = code[:i]
	}
	return strings.ToLower(code)
}
