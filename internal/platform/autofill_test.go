package platform

import (
	"encoding/json"
	"testing"
)

func TestTextAutofillState(t *testing.T) {
	SetTextAutofill(&AutofillInfo{Hint: "username", Label: "Email", Value: "ada", ID: 7, X: 10, Y: 20, W: 200, H: 56})
	raw := TextAutofill()
	var got AutofillInfo
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Hint != "username" || got.Label != "Email" || got.Value != "ada" ||
		got.ID != 7 || got.X != 10 || got.Y != 20 || got.W != 200 || got.H != 56 {
		t.Fatalf("autofill = %+v", got)
	}
	SetTextAutofill(&AutofillInfo{Hint: ""})
	if TextAutofill() != "" {
		t.Fatal("empty hint did not clear autofill")
	}
	SetTextAutofill(&AutofillInfo{Hint: "password"})
	SetTextAutofill(nil)
	if TextAutofill() != "" {
		t.Fatal("nil did not clear autofill")
	}
}
