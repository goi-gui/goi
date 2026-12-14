package platform

import (
	"encoding/json"
	"sync"
)

// AutofillInfo describes the focused text field for Android's autofill service.
// It travels as JSON to the generated activity, which applies it to SDL's
// hidden text input view.
type AutofillInfo struct {
	Hint  string  `json:"hint"`
	Label string  `json:"label"`
	Value string  `json:"value"`
	ID    int     `json:"id"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
}

var (
	autofillMu   sync.Mutex
	autofillJSON string
)

// SetTextAutofill replaces the focused field's autofill description. A nil info
// or an empty hint clears it, which disables autofill while no hinted field is
// focused.
func SetTextAutofill(info *AutofillInfo) {
	autofillMu.Lock()
	defer autofillMu.Unlock()
	if info == nil || info.Hint == "" {
		autofillJSON = ""
		return
	}
	b, err := json.Marshal(info)
	if err != nil {
		autofillJSON = ""
		return
	}
	autofillJSON = string(b)
}

// TextAutofill returns the current autofill JSON, or "" when no hinted field
// has focus. The generated Android entry hands it to the activity.
func TextAutofill() string {
	autofillMu.Lock()
	defer autofillMu.Unlock()
	return autofillJSON
}
