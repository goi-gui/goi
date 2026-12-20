package schema

import (
	"github.com/goi-gui/goi/internal/syntax"
)

// effectNames are the effects an in or out may name.
var effectNames = []string{"fade", "fly", "scale", "slide", "blur"}

// effectKeys is every parameter an effect accepts. delay, duration and easing
// are common to all of them.
var effectKeys = map[string][]string{
	"fade":  {"delay", "duration", "easing"},
	"fly":   {"delay", "duration", "easing", "x", "y", "opacity"},
	"scale": {"delay", "duration", "easing", "start", "opacity"},
	"slide": {"delay", "duration", "easing", "axis", "opacity"},
	"blur":  {"delay", "duration", "easing", "amount", "opacity"},
}

// checkEffect validates one effect against its kind. A blur is parsed but not
// drawn yet, so it gets a clear diagnostic instead of an effect that does
// nothing.
func (v *validator) checkEffect(element, prop string, eff *syntax.Effect) {
	what := element + "." + prop
	at, end := eff.At, eff.At+syntax.Pos(len(eff.Name))
	if eff.Name == "none" {
		if len(eff.Entries) > 0 {
			v.add(at, end, what+": none takes no parameters", "")
		}
		return
	}
	allowed, ok := effectKeys[eff.Name]
	if !ok {
		v.add(at, end, what+": unknown effect "+eff.Name,
			syntax.Suggest(eff.Name, effectNames))
		return
	}
	if eff.Name == "blur" {
		v.add(at, end, what+": blur is not drawn yet; use fade, fly, scale or slide", "")
	}
	seen := map[string]bool{}
	for _, en := range eff.Entries {
		keyAt, keyEnd := en.KeyAt, en.KeyAt+syntax.Pos(len(en.Key))
		if seen[en.Key] {
			v.add(keyAt, keyEnd, what+": "+en.Key+" is written twice", "")
			continue
		}
		seen[en.Key] = true
		known := false
		for _, k := range allowed {
			if k == en.Key {
				known = true
				break
			}
		}
		if !known {
			v.add(keyAt, keyEnd, what+": "+eff.Name+" has no parameter "+en.Key,
				syntax.Suggest(en.Key, allowed))
			continue
		}
		switch en.Key {
		case "delay", "duration":
			d, ok := en.Value.(*syntax.Duration)
			if !ok || d.Val < 0 {
				v.add(keyAt, keyEnd, what+": "+en.Key+" must be a duration such as 200ms or 0", "")
			}
		case "easing":
			id, ok := en.Value.(*syntax.Ident)
			if !ok || !effectTiming[id.Val] {
				v.add(keyAt, keyEnd, what+": easing must be linear, ease, ease-in, ease-out, ease-in-out or spring", "")
			}
		case "opacity":
			n, ok := en.Value.(*syntax.Number)
			if !ok || n.Val < 0 || n.Val > 1 {
				v.add(keyAt, keyEnd, what+": opacity must be a number from 0 to 1", "")
			}
		case "start":
			n, ok := en.Value.(*syntax.Number)
			if !ok || n.Val <= 0 {
				v.add(keyAt, keyEnd, what+": start must be a number above 0", "")
			}
		case "amount":
			n, ok := en.Value.(*syntax.Number)
			if !ok || n.Val < 0 {
				v.add(keyAt, keyEnd, what+": amount must be a non-negative number", "")
			}
		case "x", "y":
			if _, ok := en.Value.(*syntax.Number); !ok {
				v.add(keyAt, keyEnd, what+": "+en.Key+" must be a number", "")
			}
		case "axis":
			id, ok := en.Value.(*syntax.Ident)
			if !ok || (id.Val != "x" && id.Val != "y") {
				v.add(keyAt, keyEnd, what+": axis must be x or y", "")
			}
		}
	}
}

// effectTiming is the timing-function set an effect's easing accepts.
var effectTiming = map[string]bool{
	"linear": true, "ease": true, "ease-in": true, "ease-out": true, "ease-in-out": true,
	"spring": true,
}
