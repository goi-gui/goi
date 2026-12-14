package paint

import (
	"strings"
	"testing"
)

func TestStepperPaintStates(t *testing.T) {
	l := list(t, `Window {
		Stepper {
			width:  300
			active: 1
			Step { label: "Account" }
			Step { label: "Profile" supporting: "Name and photo" }
			Step { label: "Done" error: true }
		}
	}`, 400, 300)
	var text, icons []string
	for _, op := range l.Ops {
		if op.Kind != Text {
			continue
		}
		if op.Icon {
			icons = append(icons, op.Text)
		} else {
			text = append(text, op.Text)
		}
	}
	dump := l.Dump()
	for _, want := range []string{"Account", "Profile", "Name and photo", "Done"} {
		if !strings.Contains(strings.Join(text, "|"), want) {
			t.Fatalf("label %q missing from %v\n%s", want, text, dump)
		}
	}
	if !strings.Contains(strings.Join(icons, "|"), "check") ||
		!strings.Contains(strings.Join(icons, "|"), "priority_high") {
		t.Fatalf("icons = %v, want check and error mark", icons)
	}
}
