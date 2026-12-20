package syntax

import (
	"reflect"
	"testing"
)

// composite builds a value that nests one marker leaf inside every container
// WalkValue and CloneValue know about.
func composite(leaf Value) Value {
	return &List{Items: []Value{
		&Map{Entries: []MapEntry{{Key: "a", Value: leaf}}},
		&Modifier{Form: ModifierConditional, Entries: []ModifierEntry{{Key: "x", Cond: leaf, Value: leaf}}},
		&Effect{Name: "fade", Entries: []EffectEntry{{Key: "delay", Value: leaf}}},
		&Call{Name: "f", Callee: &Ref{ID: "id", Prop: "p"}, Args: []Value{leaf}},
		&Binary{Op: "+", Left: leaf, Right: &Unary{Op: "!", X: leaf}},
		&Ternary{Cond: leaf, Then: leaf, Else: leaf},
		&Index{Base: leaf, Key: leaf},
		&Shadow{Layers: []ShadowLayer{{Color: leaf}}},
	}}
}

func TestWalkValueVisitsEveryNestedValue(t *testing.T) {
	mark := &Ident{Val: "mark"}
	v := composite(mark)
	seen := 0
	total := 0
	WalkValue(v, func(x Value) {
		total++
		if x == Value(mark) {
			seen++
		}
	})
	// The marker in each container: map, modifier condition and value,
	// effect, call argument, binary left and unary operand, three ternary
	// arms, index base and key, shadow colour.
	if want := 13; seen != want {
		t.Fatalf("visited the marker %d times, want %d", seen, want)
	}
	if total <= seen {
		t.Fatalf("visited %d values total, want containers too", total)
	}
}

func TestWalkValueNil(t *testing.T) {
	called := false
	WalkValue(nil, func(Value) { called = true })
	if called {
		t.Fatal("walked a nil value")
	}
}

func TestCloneValueIsDeep(t *testing.T) {
	orig := composite(&Ref{ID: "a", Prop: "p", Path: []string{"x"}, Src: "s", Alpha: 5, HasAlpha: true})
	clone := CloneValue(orig)
	if !reflect.DeepEqual(orig, clone) {
		t.Fatalf("clone differs from the original:\n%#v\n%#v", orig, clone)
	}
	if clone == orig {
		t.Fatal("clone shares the top pointer")
	}
	oc, cc := orig.(*List), clone.(*List)
	oRef, cRef := oc.Items[0].(*Map).Entries[0].Value.(*Ref), cc.Items[0].(*Map).Entries[0].Value.(*Ref)
	if oRef == cRef {
		t.Fatal("nested value shares its pointer")
	}
	cRef.Path[0] = "changed"
	if oRef.Path[0] != "x" {
		t.Fatal("the path slice is shared")
	}
	cc.Items[1].(*Modifier).Entries[0].Cond.(*Ref).ID = "other"
	if oc.Items[1].(*Modifier).Entries[0].Cond.(*Ref).ID != "a" {
		t.Fatal("a modifier condition is shared")
	}
	cc.Items[7].(*Shadow).Layers[0].X = 9
	if oc.Items[7].(*Shadow).Layers[0].X != 0 {
		t.Fatal("the shadow layers slice is shared")
	}
}

func TestCloneValueCopiesCalleeAndEntries(t *testing.T) {
	call := &Call{Callee: &Ref{ID: "id", Prop: "p", Path: []string{"a"}}, Args: []Value{&Number{Val: 1}}}
	cc := CloneValue(call).(*Call)
	if cc.Callee == call.Callee {
		t.Fatal("the callee is shared")
	}
	cc.Callee.Path[0] = "b"
	if call.Callee.Path[0] != "a" {
		t.Fatal("the callee path slice is shared")
	}

	tr := &Transition{Entries: []TransitionEntry{{Property: "width"}}}
	ct := CloneValue(tr).(*Transition)
	ct.Entries[0].Property = "height"
	if tr.Entries[0].Property != "width" {
		t.Fatal("the transition entries slice is shared")
	}
}

func TestCloneValueScalars(t *testing.T) {
	if CloneValue(nil) != nil {
		t.Fatal("cloning nil gave a value")
	}
	values := []Value{
		&Ident{Val: "x"}, &String{Val: "s"}, &Number{Val: 1}, &Bool{Val: true},
		&Color{RGBA: 0xff}, &Percent{Val: 50}, &Nil{}, &SlotRef{Name: "$x"},
		&Duration{}, &Rotate{Angle: 90}, &Scale{X: 2}, &ThemeTransition{Name: "none"},
	}
	for _, v := range values {
		c := CloneValue(v)
		if c == v {
			t.Errorf("%T: clone shares the pointer", v)
		}
		if !reflect.DeepEqual(v, c) {
			t.Errorf("%T: clone %#v differs from %#v", v, c, v)
		}
	}
}
