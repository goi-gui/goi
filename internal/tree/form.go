package tree

import (
	"strconv"
	"strings"
)

// Form groups input fields and validates them on submit. Go registers one
// validator per field id; Submit reads each field's current value, paints the
// message through the field's error state and supporting line, and reports
// whether every field passed. A form lays its fields out as a Column.
type Form struct {
	Container
	// Submitted fires after every validation with whether the form is valid.
	Submitted Event[bool]

	validators []formValidator
	errors     map[string]string
	saved      map[string]formSaved
	first      string
}

type formValidator struct {
	id string
	fn func(value string) string
}

// formSaved is the field state before validation replaced its supporting line.
type formSaved struct {
	supporting string
	error      bool
}

// Kind implements Node.
func (*Form) Kind() string { return "Form" }

func (f *Form) namedProps() []NamedProp { return f.Container.namedProps() }

// SetValidator registers the validator for a field id, replacing an older one.
// A nil fn removes it. The fn returns an error message, or "" when the value is
// valid. Validators run in registration order.
func (f *Form) SetValidator(id string, fn func(value string) string) {
	if f == nil || id == "" {
		return
	}
	found := false
	for i := range f.validators {
		if f.validators[i].id != id {
			continue
		}
		found = true
		if fn == nil {
			f.validators = append(f.validators[:i], f.validators[i+1:]...)
			f.ClearError(id)
		} else {
			f.validators[i].fn = fn
		}
		break
	}
	if fn != nil && !found {
		f.validators = append(f.validators, formValidator{id: id, fn: fn})
	}
}

// OnSubmit subscribes to a form submission with its validity.
func (f *Form) OnSubmit(fn func(valid bool)) (off func()) {
	return f.Submitted.On(fn)
}

// Value returns a field's current value as the validators see it.
func (f *Form) Value(id string) string {
	n := f.field(id)
	if n == nil {
		return ""
	}
	return formFieldValue(n)
}

// Submit validates every field, emits Submitted with the result and reports it.
func (f *Form) Submit() bool {
	valid := f.ValidateAll()
	f.Submitted.Emit(valid)
	return valid
}

// ValidateAll runs every validator, updates field errors and reports whether
// the form is valid. FirstInvalid names the first failing field.
func (f *Form) ValidateAll() bool {
	if f == nil {
		return true
	}
	if f.errors == nil {
		f.errors = map[string]string{}
	}
	if f.saved == nil {
		f.saved = map[string]formSaved{}
	}
	f.first = ""
	valid := true
	seen := map[string]bool{}
	for _, v := range f.validators {
		if v.fn == nil {
			continue
		}
		seen[v.id] = true
		n := f.field(v.id)
		if n == nil {
			f.errors[v.id] = "field not found"
			if f.first == "" {
				f.first = v.id
			}
			valid = false
			continue
		}
		msg := strings.TrimSpace(v.fn(formFieldValue(n)))
		if msg != "" {
			f.setError(v.id, n, msg)
			if f.first == "" {
				f.first = v.id
			}
			valid = false
		} else {
			f.clearError(v.id)
		}
	}
	// A validator removed since the last submit leaves no stale error behind.
	var stale []string
	for id := range f.errors {
		if !seen[id] {
			stale = append(stale, id)
		}
	}
	for _, id := range stale {
		f.clearError(id)
	}
	return valid
}

// FirstInvalid returns the first failing field id, or "".
func (f *Form) FirstInvalid() string {
	if f == nil {
		return ""
	}
	return f.first
}

// Error returns a field's current message, or "".
func (f *Form) Error(id string) string {
	if f == nil {
		return ""
	}
	return f.errors[id]
}

// Errors returns a copy of the current field messages.
func (f *Form) Errors() map[string]string {
	out := map[string]string{}
	if f == nil {
		return out
	}
	for id, msg := range f.errors {
		out[id] = msg
	}
	return out
}

// ClearError drops one field's error and restores the supporting line it had.
func (f *Form) ClearError(id string) {
	if f == nil {
		return
	}
	f.clearError(id)
}

// Reset clears every field error and restores every supporting line.
func (f *Form) Reset() {
	if f == nil {
		return
	}
	for id := range f.errors {
		f.clearError(id)
	}
	f.first = ""
}

// field finds a field with id inside this form.
func (f *Form) field(id string) Node {
	if f == nil || f.Base() == nil || f.Base().TreeRef() == nil {
		return nil
	}
	n, ok := f.Base().TreeRef().ByID(id)
	if !ok {
		return nil
	}
	for p := n; p != nil; p = p.Base().Parent() {
		if p.Base() == f.Base() {
			return n
		}
	}
	return nil
}

// setError writes msg into the field and saves what its supporting line and
// error state held before the first form validation touched them.
func (f *Form) setError(id string, n Node, msg string) {
	f.errors[id] = msg
	c, ok := n.(interface{ M3() *Component })
	if !ok {
		return
	}
	comp := c.M3()
	if _, saved := f.saved[id]; !saved {
		f.saved[id] = formSaved{supporting: comp.Supporting.Get(), error: comp.Error.Get()}
	}
	comp.Error.Set(true)
	comp.Supporting.Set(msg)
}

// clearError restores the saved state for one field.
func (f *Form) clearError(id string) {
	if f == nil {
		return
	}
	delete(f.errors, id)
	saved, ok := f.saved[id]
	if !ok {
		return
	}
	delete(f.saved, id)
	if n := f.field(id); n != nil {
		if c, ok := n.(interface{ M3() *Component }); ok {
			c.M3().Error.Set(saved.error)
			c.M3().Supporting.Set(saved.supporting)
		}
	}
}

// formFieldValue is the value a validator receives: text for the text inputs,
// the selected option for a Select, and true/false for a toggle.
func formFieldValue(n Node) string {
	if n == nil {
		return ""
	}
	switch v := n.(type) {
	case *Select:
		if v.Multiple.Get() {
			return strings.Join(v.SelectedValues(), ", ")
		}
		return v.Selected()
	case *DateRangePicker:
		start, end := v.Start.Get(), v.End.Get()
		if start == "" {
			return ""
		}
		if end == "" {
			return start
		}
		return start + " – " + end
	}
	c, ok := n.(interface{ M3() *Component })
	if !ok {
		return ""
	}
	comp := c.M3()
	switch n.Kind() {
	case "Checkbox", "RadioButton", "Switch":
		return strconv.FormatBool(comp.Checked.Get())
	case "OTPField":
		if of, ok := n.(*OTPField); ok {
			return of.Value.Get()
		}
	}
	return comp.Text.Get()
}
