package setupcompile

import "testing"

// TestMultiNameVarSpecsAreClassifiedPositionally: one function initializer in a
// multi-name var spec must not mark its scalar siblings as functions.
func TestMultiNameVarSpecsAreClassifiedPositionally(t *testing.T) {
	code := `func helper() int { return 1 }
var a, b = helper, 1
var f, g = func() {}, "text"
`
	_, funcs, _ := NativeMetadata(code)
	isFunc := map[string]bool{}
	for _, f := range funcs {
		isFunc[f] = true
	}
	if !isFunc["a"] || isFunc["b"] || !isFunc["f"] || isFunc["g"] {
		t.Fatalf("NativeMetadata funcs = %v", funcs)
	}
	vals, err := FunctionValues(code)
	if err != nil {
		t.Fatal(err)
	}
	if !vals["a"] || vals["b"] || !vals["f"] || vals["g"] {
		t.Fatalf("FunctionValues = %v", vals)
	}
}
