package tree

import (
	"reflect"
	"strings"
	"testing"
)

type concreteResultError struct{ msg string }

func (e concreteResultError) Error() string { return e.msg }

// TestCallReflectConcreteError: a result type that implements error but is a
// struct must be returned as the error, not panic on reflect.Value.IsNil.
func TestCallReflectConcreteError(t *testing.T) {
	fn := func() (string, concreteResultError) { return "x", concreteResultError{"boom"} }
	_, err := callReflect(reflect.ValueOf(fn), nil, "test")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want the concrete error", err)
	}
}

// A nil pointer error is not an error result.
func TestCallReflectNilPointerError(t *testing.T) {
	fn := func() (string, *concreteResultError) { return "x", nil }
	v, err := callReflect(reflect.ValueOf(fn), nil, "test")
	if err != nil || v != "x" {
		t.Fatalf("v, err = %v, %v", v, err)
	}
}
