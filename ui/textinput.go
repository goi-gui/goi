package ui

import "github.com/goi-gui/goi/internal/platform"

// TextInputType reports the Android keyboard the focused text field asks for: an
// android.text.InputType, or 0 when no field has focus. The generated Android
// entry hands it to the activity, which puts it on the shown keyboard when focus
// moves between fields that want different keyboards. An app has no reason to
// call it.
func TextInputType() int { return platform.TextInputType() }

// TextAutofill returns the focused field's autofill description as JSON, or ""
// when the field has no autofill hint. The generated Android entry hands it to
// the activity; an app has no reason to call it.
func TextAutofill() string { return platform.TextAutofill() }

// keyboardTypeFor is the keyboard a focused field asks the platform for: the
// design's own choice, except that a hidden value takes the password keyboard
// and a text area the multiline one, which is what their content means when the
// design named none.
func keyboardTypeFor(kind string, obscured, multiline bool) string {
	if kind == "" || kind == "text" {
		switch {
		case obscured:
			return "password"
		case multiline:
			return "multiline"
		}
		return "text"
	}
	return kind
}
