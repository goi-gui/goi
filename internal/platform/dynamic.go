package platform

import (
	"encoding/json"
	"sync"
)

// DynamicShortcutRequest is one queued ShortcutManager operation for the
// generated Android activity.
type DynamicShortcutRequest struct {
	Op        string            `json:"op"` // set, add, remove, clear
	Shortcuts []DynamicShortcut `json:"shortcuts,omitempty"`
	IDs       []string          `json:"ids,omitempty"`
}

// DynamicShortcut describes a runtime launcher shortcut.
type DynamicShortcut struct {
	ID          string `json:"id"`
	ShortLabel  string `json:"shortLabel"`
	LongLabel   string `json:"longLabel,omitempty"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url"`
	Icon        string `json:"icon,omitempty"`
}

var (
	shortcutReqMu   sync.Mutex
	shortcutReqs    []string
	shortcutClickMu sync.Mutex
	shortcutClicks  []shortcutClick
)

type shortcutClick struct {
	ID  string
	URL string
}

// QueueDynamicShortcutRequest appends a ShortcutManager operation.
func QueueDynamicShortcutRequest(req DynamicShortcutRequest) {
	b, _ := json.Marshal(req)
	raw := string(b)
	shortcutReqMu.Lock()
	shortcutReqs = append(shortcutReqs, raw)
	shortcutReqMu.Unlock()
	if applyDynamicShortcuts != nil {
		applyDynamicShortcuts(raw)
	}
}

// applyDynamicShortcuts presents shortcuts directly where the platform does
// not wait for an activity poll; Android leaves it nil.
var applyDynamicShortcuts func(string)

// TakeDynamicShortcutRequest returns the next queued operation once, or "".
func TakeDynamicShortcutRequest() string {
	shortcutReqMu.Lock()
	defer shortcutReqMu.Unlock()
	if len(shortcutReqs) == 0 {
		return ""
	}
	r := shortcutReqs[0]
	shortcutReqs = shortcutReqs[1:]
	return r
}

// ConfigureAllowDynamicShortcuts should be called periodically from Java; kept
// for API parity with platforms that gate dynamic shortcuts.
func QueueShortcutClick(id, url string) {
	shortcutClickMu.Lock()
	shortcutClicks = append(shortcutClicks, shortcutClick{ID: id, URL: url})
	shortcutClickMu.Unlock()
}

// TakeShortcutClick returns the oldest dynamic shortcut tap once.
func TakeShortcutClick() (id, url string, ok bool) {
	shortcutClickMu.Lock()
	defer shortcutClickMu.Unlock()
	if len(shortcutClicks) == 0 {
		return "", "", false
	}
	c := shortcutClicks[0]
	shortcutClicks = shortcutClicks[1:]
	return c.ID, c.URL, true
}
