package ui

// SubmitForm validates a form from Go and returns whether it passed. On a live
// window it also focuses and scrolls the first failing field, the same way
// Enter inside a field does. Call it from the UI goroutine.
func (w *Window) SubmitForm(f *Form) bool {
	if f == nil {
		return true
	}
	if w != nil && w.app != nil {
		if d, ok := w.app.driver.(*gpuDriver); ok && d.input != nil {
			return d.input.submitForm(f)
		}
	}
	return f.Submit()
}
