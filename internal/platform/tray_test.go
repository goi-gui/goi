//go:build !js && !wasip1

package platform

import "testing"

func TestTraySeparatorExpansion(t *testing.T) {
	items := []TrayItem{
		{ID: "a", Label: "Show"},
		{Separator: true},
		{ID: "sub", Label: "More", Submenu: []TrayItem{{ID: "b", Label: "B"}, {Separator: true}}},
	}
	got := ExpandTrayItems(items)
	if len(got) != 3 || got[1].Label == "" || !got[1].Disabled || got[1].ID != "" {
		t.Errorf("expanded = %+v", got)
	}
	if sub := got[2].Submenu; len(sub) != 2 || !sub[1].Disabled {
		t.Errorf("submenu = %+v", got[2].Submenu)
	}
}
