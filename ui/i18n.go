package ui

import (
	"time"

	"github.com/goi-gui/goi/internal/i18n"
)

// languagePair is the active and fallback language for translations.
func (a *App) languagePair() (string, string) {
	if a == nil {
		return "", ""
	}
	if a.win != nil && a.win.tree != nil {
		return a.win.tree.Language(), a.win.tree.FallbackLanguage()
	}
	lang := a.language
	if lang == "" {
		lang = a.SystemLanguage()
	}
	fallback := a.fallbackLanguage
	if fallback == "" {
		fallback = a.SystemLanguage()
	}
	return lang, fallback
}

// Translate resolves an i18n key in the active language, then the fallback,
// then the key itself. The design reads the same value with t(...).
func (a *App) Translate(key string, args ...any) string {
	lang, fallback := a.languagePair()
	if a == nil || a.catalog == nil {
		return key
	}
	return a.catalog.Translate(lang, fallback, key, args...)
}

// TranslatePlural resolves a plural entry for n in the active language.
func (a *App) TranslatePlural(key string, n float64, args ...any) string {
	lang, fallback := a.languagePair()
	if a == nil || a.catalog == nil {
		return key
	}
	return a.catalog.TranslatePlural(lang, fallback, key, n, args...)
}

// TranslateGender resolves a gender-specific entry in the active language.
func (a *App) TranslateGender(key, gender string, args ...any) string {
	lang, fallback := a.languagePair()
	if a == nil || a.catalog == nil {
		return key
	}
	return a.catalog.TranslateGender(lang, fallback, key, gender, args...)
}

// FormatNumber writes v with the active language's separators. -1 keeps the
// value's own fraction digits.
func (a *App) FormatNumber(v float64, maxFractionDigits ...int) string {
	max := -1
	if len(maxFractionDigits) > 0 {
		max = maxFractionDigits[0]
	}
	lang, _ := a.languagePair()
	return i18n.FormatNumber(lang, v, max)
}

// FormatPercent writes a fraction in the active language.
func (a *App) FormatPercent(v float64, maxFractionDigits ...int) string {
	max := -1
	if len(maxFractionDigits) > 0 {
		max = maxFractionDigits[0]
	}
	lang, _ := a.languagePair()
	return i18n.FormatPercent(lang, v, max)
}

// FormatCurrency writes v in an ISO currency with the active language's
// separators and symbol.
func (a *App) FormatCurrency(v float64, code string) string {
	lang, _ := a.languagePair()
	return i18n.FormatCurrency(lang, v, code)
}

// FormatDate writes t in the active language's short, medium (default), long,
// time or datetime style.
func (a *App) FormatDate(t time.Time, style ...string) string {
	st := "medium"
	if len(style) > 0 {
		st = style[0]
	}
	lang, _ := a.languagePair()
	return i18n.FormatDate(lang, t, st)
}
