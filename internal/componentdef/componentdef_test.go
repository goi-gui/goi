package componentdef

import "testing"

// TestKindsAndPropsAreUnique keeps lookup tables honest: a duplicate kind
// silently drops the first entry, and a duplicate property is easy to miss
// when a line carries twenty names.
func TestKindsAndPropsAreUnique(t *testing.T) {
	kinds := make(map[string]bool, len(Kinds))
	for _, k := range Kinds {
		if kinds[k.Name] {
			t.Errorf("duplicate kind %q", k.Name)
		}
		kinds[k.Name] = true
		props := make(map[string]bool)
		for _, p := range Props(k.Name) {
			if props[p] {
				t.Errorf("%s: duplicate property %q", k.Name, p)
			}
			props[p] = true
		}
	}
	for kind := range props {
		if !kinds[kind] {
			t.Errorf("property table for unknown kind %q", kind)
		}
	}
}

// TestKindDefaultsBelongToTheirKind stops a renamed property from leaving a
// default behind that no design can read.
func TestKindDefaultsBelongToTheirKind(t *testing.T) {
	for kind, defaults := range kindDefaults {
		props := make(map[string]bool)
		for _, p := range Props(kind) {
			props[p] = true
		}
		for name := range defaults {
			if !props[name] {
				t.Errorf("default for %s.%s, which is not a property of %s", kind, name, kind)
			}
		}
		for _, name := range Slots(kind) {
			if name == "" {
				t.Errorf("%s declares an empty slot name", kind)
			}
		}
	}
}
