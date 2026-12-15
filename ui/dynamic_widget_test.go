package ui

import (
	"strings"
	"testing"
)

func TestDynamicShortcutsAndWidgetQueue(t *testing.T) {
	for {
		if _, _, ok := TakeShortcutClick(); !ok {
			break
		}
	}
	if err := SetDynamicShortcuts([]DynamicShortcut{
		{ID: "inbox", ShortLabel: "Inbox", URL: "myapp://inbox"},
		{ID: "search", ShortLabel: "Search", Description: "Find"},
	}); err != nil {
		t.Fatal(err)
	}
	req := TakeDynamicShortcutRequest()
	if !strings.Contains(req, `"op":"set"`) || !strings.Contains(req, `"url":"myapp://inbox"`) || !strings.Contains(req, `goi://shortcuts/search`) {
		t.Errorf("shortcut set request = %s", req)
	}
	if err := AddDynamicShortcut(DynamicShortcut{ID: "new", ShortLabel: "New", LongLabel: "Create", URL: "myapp://new", Icon: "ic_new"}); err != nil {
		t.Fatal(err)
	}
	if req := TakeDynamicShortcutRequest(); !strings.Contains(req, `"op":"add"`) || !strings.Contains(req, `"icon":"ic_new"`) {
		t.Errorf("shortcut add request = %s", req)
	}
	if err := RemoveDynamicShortcuts("inbox"); err != nil {
		t.Fatal(err)
	}
	if req := TakeDynamicShortcutRequest(); !strings.Contains(req, `"op":"remove"`) || !strings.Contains(req, `"ids":["inbox"]`) {
		t.Errorf("shortcut remove request = %s", req)
	}
	if err := ClearDynamicShortcuts(); err != nil {
		t.Fatal(err)
	}
	if req := TakeDynamicShortcutRequest(); !strings.Contains(req, `"op":"clear"`) {
		t.Errorf("shortcut clear request = %s", req)
	}
	if err := SetDynamicShortcuts([]DynamicShortcut{{ID: "x"}}); err == nil {
		t.Error("missing label accepted")
	}
	if err := SetDynamicShortcuts([]DynamicShortcut{{ID: "x", ShortLabel: "X", URL: "relative"}}); err == nil {
		t.Error("relative URL accepted")
	}
	if err := SetDynamicShortcuts([]DynamicShortcut{{ID: "a", ShortLabel: "A"}, {ID: "a", ShortLabel: "B"}}); err == nil {
		t.Error("duplicate shortcut ID accepted")
	}

	// Shortcut clicks either call the handler or route through the router.
	_, win, _ := inputFixture(t, routerUI, 320, 200)
	var gotID, gotURL string
	win.OnShortcutClick(func(id, url string) { gotID, gotURL = id, url })
	QueueShortcutClick("inbox", "myapp://inbox")
	if !win.app.dispatchShortcutClicks() {
		// handler path does not request a router navigation
	}
	if gotID != "inbox" || gotURL != "myapp://inbox" {
		t.Errorf("callback = %q %q", gotID, gotURL)
	}

	if err := UpdateWidget(WidgetUpdate{Label: "Mail", Text: "3 unread {time}", ActionLabel: "Open", ActionURL: "myapp://inbox", Dark: true, AccentColor: 0xFF0000FF}); err != nil {
		t.Fatal(err)
	}
	upd := TakeWidgetUpdate()
	if !strings.Contains(upd, `"op":"update"`) || !strings.Contains(upd, `"dark":true`) || !strings.Contains(upd, `"actionURL":"myapp://inbox"`) {
		t.Errorf("widget update = %s", upd)
	}
	if err := ClearWidget(); err != nil {
		t.Fatal(err)
	}
	if upd := TakeWidgetUpdate(); !strings.Contains(upd, `"op":"clear"`) {
		t.Errorf("widget clear = %s", upd)
	}
}
