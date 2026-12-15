package platform

import (
	"encoding/json"
	"sync"
)

// WidgetUpdate is a live home-screen widget state update queued for Android.
type WidgetUpdate struct {
	Label         string `json:"label"`
	Text          string `json:"text"`
	ActionLabel   string `json:"actionLabel,omitempty"`
	ActionURL     string `json:"actionURL,omitempty"`
	Dark          bool   `json:"dark,omitempty"`
	AccentColor   uint32 `json:"accentColor,omitempty"`
	SecondaryText string `json:"secondaryText,omitempty"`
}

var (
	widgetUpdateMu sync.Mutex
	widgetUpdates  []string
)

// QueueWidgetUpdateJSON queues a widget operation as raw JSON.
func QueueWidgetUpdateJSON(raw string) {
	widgetUpdateMu.Lock()
	widgetUpdates = append(widgetUpdates, raw)
	widgetUpdateMu.Unlock()
}

// EncodeWidgetUpdate turns a WidgetUpdate into the queue JSON.
func EncodeWidgetUpdate(u WidgetUpdate, clear bool) string {
	op := "update"
	if clear {
		op = "clear"
	}
	b, _ := json.Marshal(struct {
		Op string `json:"op"`
		WidgetUpdate
	}{Op: op, WidgetUpdate: u})
	return string(b)
}

// TakeWidgetUpdate returns the next queued widget update once, or "".
func TakeWidgetUpdate() string {
	widgetUpdateMu.Lock()
	defer widgetUpdateMu.Unlock()
	if len(widgetUpdates) == 0 {
		return ""
	}
	r := widgetUpdates[0]
	widgetUpdates = widgetUpdates[1:]
	return r
}
