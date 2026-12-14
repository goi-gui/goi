package ui

import (
	"testing"

	"strings"

	"github.com/goi-gui/goi/internal/tree"
)

// formFixture builds a small sign-up form with every field kind a validator can
// read.
func formFixture(t *testing.T) (*interactor, *Window, *tree.Form) {
	t.Helper()
	_, win, in := inputFixture(t, `Window {
	Form {
		id:      form
		padding: 16
		spacing: 12

		TextField {
			id:         name
			label:      "Name"
			supporting: "Your name"
			width:      100%
		}
		TextField {
			id:         email
			label:      "Email"
			supporting: "We never share it"
			width:      100%
		}
		Select {
			id:      country
			label:   "Country"
			options: ["TR", "US"]
			width:   100%
		}
		Checkbox { id: agree label: "Accept terms" }
	}
}`, 420, 500)
	form := MustByID[*Form](win, "form")
	form.SetValidator("name", func(v string) string {
		if v == "" {
			return "Name is required"
		}
		return ""
	})
	form.SetValidator("email", func(v string) string {
		if !strings.Contains(v, "@") {
			return "Enter a valid email"
		}
		return ""
	})
	form.SetValidator("country", func(v string) string {
		if v == "" {
			return "Pick a country"
		}
		return ""
	})
	form.SetValidator("agree", func(v string) string {
		if v != "true" {
			return "You must accept the terms"
		}
		return ""
	})
	return in, win, form
}

// TestFormEnterValidatesAndFocusesFirst: Enter in a field validates the whole
// form, writes each error into the field, and focuses the first failing one.
func TestFormEnterValidatesAndFocusesFirst(t *testing.T) {
	in, win, form := formFixture(t)
	var submitted []bool
	form.OnSubmit(func(valid bool) { submitted = append(submitted, valid) })
	name := MustByID[*TextField](win, "name")
	email := MustByID[*TextField](win, "email")
	country := MustByID[*Select](win, "country")
	if name.Bounds().Y >= email.Bounds().Y {
		t.Fatalf("fields are not stacked: name y=%v email y=%v", name.Bounds().Y, email.Bounds().Y)
	}

	r := absoluteRect(email)
	clickAt(in, r.X+r.W/2, r.Y+r.H/2)
	in.key(tree.KeyEnter, Mods{})
	if len(submitted) != 1 || submitted[0] {
		t.Fatalf("submitted = %v, want [false]", submitted)
	}
	if !name.Error.Get() || name.Supporting.Get() != "Name is required" {
		t.Fatalf("name error = %v %q", name.Error.Get(), name.Supporting.Get())
	}
	if !email.Error.Get() || email.Supporting.Get() != "Enter a valid email" {
		t.Fatalf("email error = %v %q", email.Error.Get(), email.Supporting.Get())
	}
	if !country.Error.Get() || country.Supporting.Get() != "Pick a country" {
		t.Fatalf("country error = %v %q", country.Error.Get(), country.Supporting.Get())
	}
	if got := form.Error("agree"); got != "You must accept the terms" {
		t.Fatalf("agree error = %q", got)
	}
	if form.FirstInvalid() != "name" {
		t.Fatalf("first invalid = %q, want name", form.FirstInvalid())
	}
	if in.focus != name.M3() {
		t.Fatal("focus did not move to the first invalid field")
	}

	// Editing the focused field clears its error and restores its own supporting
	// line instead of leaving the validation message behind.
	in.Char('A')
	if name.Error.Get() || name.Supporting.Get() != "Your name" {
		t.Fatalf("after edit: error=%v supporting=%q", name.Error.Get(), name.Supporting.Get())
	}
}

// TestFormSubmitValidRestoresFields: a passing submit clears every error and
// restores the original supporting lines; value reads the right cells.
func TestFormSubmitValidRestoresFields(t *testing.T) {
	in, win, form := formFixture(t)
	var submitted []bool
	form.OnSubmit(func(valid bool) { submitted = append(submitted, valid) })
	name := MustByID[*TextField](win, "name")
	email := MustByID[*TextField](win, "email")
	country := MustByID[*Select](win, "country")
	agree := MustByID[*Checkbox](win, "agree")

	if form.Submit() {
		t.Fatal("an empty form passed")
	}
	name.Text.Set("Ada")
	email.Text.Set("ada@example.com")
	country.SelectIndex(0)
	agree.Checked.Set(true)
	if form.Value("name") != "Ada" || form.Value("country") != "TR" || form.Value("agree") != "true" {
		t.Fatalf("values = %q %q %q", form.Value("name"), form.Value("country"), form.Value("agree"))
	}
	if !in.submitForm(form) {
		t.Fatal("a filled form did not pass")
	}
	if len(submitted) != 2 || submitted[0] || !submitted[1] {
		// First submit was the direct invalid one; the second must be valid.
		t.Fatalf("submitted = %v", submitted)
	}
	if len(form.Errors()) != 0 {
		t.Fatalf("errors left = %v", form.Errors())
	}
	if name.Error.Get() || name.Supporting.Get() != "Your name" {
		t.Fatalf("name not restored: error=%v supporting=%q", name.Error.Get(), name.Supporting.Get())
	}
	if email.Error.Get() || email.Supporting.Get() != "We never share it" {
		t.Fatalf("email not restored: error=%v supporting=%q", email.Error.Get(), email.Supporting.Get())
	}
}

// TestFormMissingFieldAndReset: a validator for an unknown id fails visibly in
// Errors, and Reset clears every saved error.
func TestFormMissingFieldAndReset(t *testing.T) {
	_, win, form := formFixture(t)
	name := MustByID[*TextField](win, "name")
	form.SetValidator("name", func(v string) string { return "Required" })
	if form.Submit() {
		t.Fatal("the empty form passed")
	}
	form.SetValidator("ghost", func(v string) string { return "Never" })
	if form.ValidateAll() {
		t.Fatal("a missing field passed validation")
	}
	if form.Errors()["ghost"] != "field not found" || form.FirstInvalid() != "name" {
		t.Fatalf("missing field state = %v first=%q", form.Errors(), form.FirstInvalid())
	}
	form.Reset()
	if len(form.Errors()) != 0 || name.Error.Get() || name.Supporting.Get() != "Your name" {
		t.Fatalf("reset: errors=%v error=%v supporting=%q", form.Errors(), name.Error.Get(), name.Supporting.Get())
	}
}
