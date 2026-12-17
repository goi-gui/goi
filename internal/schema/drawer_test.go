package schema

import (
	"fmt"
	"testing"
)

func TestDrawerWrapperSlotsAndProps(t *testing.T) {
	for _, mode := range []string{"overlay", "push", "resize"} {
		good := fmt.Sprintf(`Window {
	DrawerWrapper {
		open: true
		reverse: true
		mode: %s
		scrim: false
		swipeDisabled: true
		$leading { Column { } }
		$trailing { Column { } }
		Column { }
	}
}`, mode)
		if _, diag := validate(t, good); !diag.Empty() {
			t.Fatalf("valid drawer wrapper (%s) rejected: %v", mode, diag)
		}
	}
	if _, diag := validate(t, `Window { DrawerWrapper { mode: slide } }`); diag.Empty() {
		t.Fatal("an unknown drawer mode was accepted")
	}
	bad := []string{
		`Window { Column { $leading { } } }`,
		`Window { DrawerWrapper { $drawer { } } }`,
		`Window { DrawerWrapper { $leading { width: 10 } } }`,
	}
	for _, src := range bad {
		if _, diag := validate(t, src); diag.Empty() {
			t.Errorf("accepted %s", src)
		}
	}
	events := `store App {
	onAny func(value bool)
	onLeading func(value bool)
	onTrailing func(value bool)
}
Window {
	DrawerWrapper {
		onToggle: store.App.onAny
		onToggleLeading: store.App.onLeading
		onToggleTrailing: store.App.onTrailing
	}
}`
	if _, diag := validate(t, events); !diag.Empty() {
		t.Fatalf("drawer events rejected: %v", diag)
	}
}
