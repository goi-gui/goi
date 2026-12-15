package i18n

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// FormatNumber writes v with the separators and digits of lang. maxFrac is the
// maximum fraction digits, or -1 to keep the value's own precision.
func FormatNumber(lang string, v float64, maxFrac int) string {
	p := printer(lang)
	if maxFrac >= 0 {
		return p.Sprintf("%v", number.Decimal(v, number.MaxFractionDigits(maxFrac)))
	}
	return p.Sprintf("%v", number.Decimal(v))
}

// FormatPercent writes the fraction v (0.12 is 12%) in lang.
func FormatPercent(lang string, v float64, maxFrac int) string {
	p := printer(lang)
	if maxFrac >= 0 {
		return p.Sprintf("%v", number.Percent(v, number.MaxFractionDigits(maxFrac)))
	}
	return p.Sprintf("%v", number.Percent(v))
}

// FormatCurrency writes v in the ISO currency code with lang's number
// separators and symbol conventions. An unknown code keeps the number and
// appends the code.
func FormatCurrency(lang string, v float64, code string) string {
	unit, err := currency.ParseISO(strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		money := number.Decimal(v, number.MinFractionDigits(2), number.MaxFractionDigits(2))
		return printer(lang).Sprintf("%v", money) + " " + code
	}
	return printer(lang).Sprintf("%v", currency.Symbol(unit.Amount(v)))
}

// FormatDate writes t in the locale's date style: short, medium (the default),
// long, time or datetime. These common locales ship their own month names; a
// language without a table uses English month names and numeric dates.
func FormatDate(lang string, t time.Time, style string) string {
	style = strings.ToLower(strings.TrimSpace(style))
	if style == "time" {
		return formatClock(lang, t)
	}
	if style == "datetime" {
		return formatDatePattern(lang, t, "medium") + " " + formatClock(lang, t)
	}
	switch style {
	case "short", "long":
	default:
		style = "medium"
	}
	return formatDatePattern(lang, t, style)
}

// ParseDate reads the formats a design is likely to hold: an ISO date, a
// datetime with or without seconds, or RFC 3339.
func ParseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// DateFromUnix reads seconds (or milliseconds when the value is large) as a
// local time, which is what a design gets when it passes a timestamp.
func DateFromUnix(v float64) time.Time {
	if v > 1e12 {
		return time.UnixMilli(int64(v))
	}
	return time.Unix(int64(v), 0)
}

var printerCache sync.Map // normalized language code -> *message.Printer

func printer(lang string) *message.Printer {
	code := strings.ToLower(strings.TrimSpace(lang))
	if code == "" {
		code = "en"
	}
	if p, ok := printerCache.Load(code); ok {
		return p.(*message.Printer)
	}
	tag := language.Make(code)
	if tag == language.Und {
		tag = language.English
	}
	p := message.NewPrinter(tag)
	actual, _ := printerCache.LoadOrStore(code, p)
	return actual.(*message.Printer)
}

type dateLocale struct {
	short, medium, long     string
	monthsShort, monthsLong [12]string
	time12                  bool
}

var dateLocales = map[string]*dateLocale{
	"en": {short: "{m}/{d}/{yyyy}", medium: "{mon} {d}, {yyyy}", long: "{month} {d}, {yyyy}", time12: true,
		monthsShort: [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		monthsLong:  [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}},
	"tr": {short: "{dd}.{mm}.{yyyy}", medium: "{d} {mon} {yyyy}", long: "{d} {month} {yyyy}",
		monthsShort: [12]string{"Oca", "Şub", "Mar", "Nis", "May", "Haz", "Tem", "Ağu", "Eyl", "Eki", "Kas", "Ara"},
		monthsLong:  [12]string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}},
	"de": {short: "{dd}.{mm}.{yyyy}", medium: "{d}. {mon} {yyyy}", long: "{d}. {month} {yyyy}",
		monthsShort: [12]string{"Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"},
		monthsLong:  [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}},
	"fr": {short: "{dd}/{mm}/{yyyy}", medium: "{d} {mon} {yyyy}", long: "{d} {month} {yyyy}",
		monthsShort: [12]string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."},
		monthsLong:  [12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}},
	"es": {short: "{d}/{m}/{yyyy}", medium: "{d} {mon} {yyyy}", long: "{d} de {month} de {yyyy}",
		monthsShort: [12]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sept", "oct", "nov", "dic"},
		monthsLong:  [12]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}},
	"it": {short: "{dd}/{mm}/{yyyy}", medium: "{d} {mon} {yyyy}", long: "{d} {month} {yyyy}",
		monthsShort: [12]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"},
		monthsLong:  [12]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"}},
	"pt": {short: "{dd}/{mm}/{yyyy}", medium: "{d} {mon} {yyyy}", long: "{d} de {month} de {yyyy}",
		monthsShort: [12]string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"},
		monthsLong:  [12]string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}},
	"ru": {short: "{dd}.{mm}.{yyyy}", medium: "{d} {mon} {yyyy}", long: "{d} {month} {yyyy}",
		monthsShort: [12]string{"янв.", "февр.", "мар.", "апр.", "мая", "июн.", "июл.", "авг.", "сент.", "окт.", "нояб.", "дек."},
		monthsLong:  [12]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}},
	"ja": {short: "{yyyy}/{mm}/{dd}", medium: "{yyyy}年{m}月{d}日", long: "{yyyy}年{m}月{d}日",
		monthsShort: [12]string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		monthsLong:  [12]string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"}},
	"zh": {short: "{yyyy}/{mm}/{dd}", medium: "{yyyy}年{m}月{d}日", long: "{yyyy}年{m}月{d}日",
		monthsShort: [12]string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		monthsLong:  [12]string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"}},
	"ko": {short: "{yyyy}. {mm}. {dd}.", medium: "{yyyy}년 {m}월 {d}일", long: "{yyyy}년 {m}월 {d}일",
		monthsShort: [12]string{"1월", "2월", "3월", "4월", "5월", "6월", "7월", "8월", "9월", "10월", "11월", "12월"},
		monthsLong:  [12]string{"1월", "2월", "3월", "4월", "5월", "6월", "7월", "8월", "9월", "10월", "11월", "12월"}},
}

func localeFor(lang string) *dateLocale {
	base := baseLang(lang)
	if l, ok := dateLocales[base]; ok {
		return l
	}
	return dateLocales["en"]
}

func formatDatePattern(lang string, t time.Time, style string) string {
	l := localeFor(lang)
	pattern := l.medium
	switch style {
	case "short":
		pattern = l.short
	case "long":
		pattern = l.long
	}
	month := int(t.Month()) - 1
	if month < 0 || month > 11 {
		month = 0
	}
	day, mon, year := t.Day(), int(t.Month()), t.Year()
	var b strings.Builder
	b.Grow(len(pattern) + 8)
	for i := 0; i < len(pattern); {
		if pattern[i] != '{' {
			b.WriteByte(pattern[i])
			i++
			continue
		}
		rest := pattern[i:]
		switch {
		case strings.HasPrefix(rest, "{dd}"):
			b.WriteByte(byte('0' + day/10))
			b.WriteByte(byte('0' + day%10))
			i += 4
		case strings.HasPrefix(rest, "{d}"):
			b.WriteString(strconv.Itoa(day))
			i += 3
		case strings.HasPrefix(rest, "{mm}"):
			b.WriteByte(byte('0' + mon/10))
			b.WriteByte(byte('0' + mon%10))
			i += 4
		case strings.HasPrefix(rest, "{m}"):
			b.WriteString(strconv.Itoa(mon))
			i += 3
		case strings.HasPrefix(rest, "{yyyy}"):
			b.WriteString(strconv.Itoa(year))
			i += 6
		case strings.HasPrefix(rest, "{mon}"):
			b.WriteString(l.monthsShort[month])
			i += 5
		case strings.HasPrefix(rest, "{month}"):
			b.WriteString(l.monthsLong[month])
			i += 7
		default:
			b.WriteByte('{')
			i++
		}
	}
	return b.String()
}

func formatClock(lang string, t time.Time) string {
	l := localeFor(lang)
	if !l.time12 {
		return fmt.Sprintf("%02d:%02d", t.Hour(), t.Minute())
	}
	h := t.Hour() % 12
	if h == 0 {
		h = 12
	}
	ampm := "AM"
	if t.Hour() >= 12 {
		ampm = "PM"
	}
	return fmt.Sprintf("%d:%02d %s", h, t.Minute(), ampm)
}
