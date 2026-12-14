package ui

import (
	"encoding/json"
	"testing"

	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

func TestFieldAutofillSync(t *testing.T) {
	_, win, in := inputFixture(t, `Window {
		Column {
			TextField { id: user label: "Email" autofill: username text: "ada" width: 200 height: 56 }
			TextField { id: pass label: "Password" obscureText: true width: 200 height: 56 }
			TextField { id: plain placeholder: "Notes" autofill: off width: 200 height: 56 }
		}
	}`, 400, 300)
	sync := func(id string) platform.AutofillInfo {
		t.Helper()
		n, ok := win.tree.ByID(id)
		if !ok {
			t.Fatalf("missing %s", id)
		}
		f := n.(*tree.TextField)
		in.syncAutofill(&f.Component, n)
		raw := platform.TextAutofill()
		if raw == "" {
			return platform.AutofillInfo{}
		}
		var info platform.AutofillInfo
		if err := json.Unmarshal([]byte(raw), &info); err != nil {
			t.Fatal(err)
		}
		return info
	}

	user := sync("user")
	if user.Hint != "username" || user.Label != "Email" || user.Value != "ada" || user.ID == 0 {
		t.Fatalf("user autofill = %+v", user)
	}
	if user.X != 0 || user.Y != 0 || user.W != 200 || user.H != 56 {
		t.Fatalf("user bounds = %+v", user)
	}
	pass := sync("pass")
	if pass.Hint != "password" || pass.Label != "Password" {
		t.Fatalf("obscured default autofill = %+v", pass)
	}
	if plain := sync("plain"); plain.Hint != "" {
		t.Fatalf("off hint was published: %+v", plain)
	}
	if platform.TextAutofill() != "" {
		t.Fatal("off field did not clear autofill state")
	}
}
