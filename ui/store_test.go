package ui

import "testing"

// TestGetStoreField covers the comma-ok read: a typed value, a missing field,
// and a value that cannot become T all report the second result correctly.
func TestGetStoreField(t *testing.T) {
	_, w := reloadApp(t, `store Counter {
	count int
	name  string
}
Window { Text { text: formatf("%d", store.Counter.count) } }`)
	s := w.Store("Counter")

	s.SetData("count", 7)
	if got, ok := s.Get[int]("count"); !ok || got != 7 {
		t.Fatalf("count = %d, %v", got, ok)
	}
	if got, ok := s.Get[float64]("count"); !ok || got != 7 {
		t.Fatalf("float count = %v, %v", got, ok)
	}
	if _, ok := s.Get[string]("count"); ok {
		t.Fatal("a number read as a string")
	}
	if _, ok := s.Get[int]("missing"); ok {
		t.Fatal("a missing field reported ok")
	}
	if _, ok := w.Store("Missing").Get[int]("count"); ok {
		t.Fatal("a missing store reported ok")
	}

	// The declared zero value is a design number; reading it as int converts.
	if got, ok := s.Get[string]("name"); !ok || got != "" {
		t.Fatalf("name zero = %v, %v", got, ok)
	}
}
