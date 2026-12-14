package ui

import "testing"

func TestStepperClickAndLinear(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
		Stepper {
			id:     steps
			width:  300
			active: 1
			Step { id: s0 label: "One" }
			Step { id: s1 label: "Two" }
			Step { id: s2 label: "Three" }
		}
	}`, 400, 300)
	st := MustByID[*Stepper](win, "steps")
	var picked []int
	st.OnSelect(func(i int) { picked = append(picked, i) })
	click := func(id string) {
		n, _ := win.tree.ByID(id)
		b := absoluteRect(n)
		in.MouseDown(b.X+b.W/2, b.Y+b.H/2, 0, false)
		in.MouseUp(b.X+b.W/2, b.Y+b.H/2, 0)
	}
	// Linear blocks a future step.
	click("s2")
	if st.Current() != 1 || len(picked) != 0 {
		t.Fatalf("future step accepted: active=%d picked=%v", st.Current(), picked)
	}
	// A previous step is clickable and becomes active.
	click("s0")
	if st.Current() != 0 || len(picked) != 1 || picked[0] != 0 {
		t.Fatalf("previous step: active=%d picked=%v", st.Current(), picked)
	}
	// Non-linear lets a later step be picked.
	st.Linear.Set(false)
	click("s2")
	if st.Current() != 2 || len(picked) != 2 || picked[1] != 2 {
		t.Fatalf("non-linear: active=%d picked=%v", st.Current(), picked)
	}
}
