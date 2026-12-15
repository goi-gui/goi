package ui

import (
	"fmt"
	"strings"

	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// DynamicShortcut is a launcher long-press shortcut created or updated at
// runtime on Android. URL defaults to goi://shortcuts/<id> when empty; a tap
// opens the app with ACTION_VIEW(url), and if no OnShortcutClick handler is
// set the window's Router navigates to the URL path automatically.
type DynamicShortcut struct {
	ID          string
	ShortLabel  string
	LongLabel   string
	Description string
	URL         string
	Icon        string // optional drawable/mipmap resource name; default app icon
}

func (s DynamicShortcut) normalise() (platform.DynamicShortcut, error) {
	id := strings.TrimSpace(s.ID)
	if id == "" || strings.ContainsAny(id, " \t\r\n/") {
		return platform.DynamicShortcut{}, fmt.Errorf("ui: shortcut id %q is invalid", s.ID)
	}
	shortLabel := strings.TrimSpace(s.ShortLabel)
	if shortLabel == "" {
		return platform.DynamicShortcut{}, fmt.Errorf("ui: shortcut %q needs ShortLabel", id)
	}
	longLabel := strings.TrimSpace(s.LongLabel)
	if longLabel == "" {
		longLabel = shortLabel
	}
	desc := strings.TrimSpace(s.Description)
	if desc == "" {
		desc = longLabel
	}
	url := strings.TrimSpace(s.URL)
	if url == "" {
		url = "goi://shortcuts/" + id
	}
	if !strings.Contains(url, "://") {
		return platform.DynamicShortcut{}, fmt.Errorf("ui: shortcut %q url must be absolute", id)
	}
	return platform.DynamicShortcut{
		ID: id, ShortLabel: shortLabel, LongLabel: longLabel,
		Description: desc, URL: url, Icon: strings.TrimSpace(s.Icon),
	}, nil
}

// SetDynamicShortcuts replaces the app's runtime launcher shortcuts (Android
// limits this to the launcher's max, usually five). On other platforms it is
// recorded but has no system shortcut UI.
func SetDynamicShortcuts(list []DynamicShortcut) error {
	out := make([]platform.DynamicShortcut, 0, len(list))
	seen := map[string]bool{}
	for _, sc := range list {
		n, err := sc.normalise()
		if err != nil {
			return err
		}
		if seen[n.ID] {
			return fmt.Errorf("ui: duplicate shortcut id %q", n.ID)
		}
		seen[n.ID] = true
		out = append(out, n)
	}
	platform.QueueDynamicShortcutRequest(platform.DynamicShortcutRequest{Op: "set", Shortcuts: out})
	return nil
}

// AddDynamicShortcut adds or replaces one runtime shortcut (ShortcutManager
// pushDynamicShortcut when available). Label/icon changes update the existing ID.
func AddDynamicShortcut(sc DynamicShortcut) error {
	n, err := sc.normalise()
	if err != nil {
		return err
	}
	platform.QueueDynamicShortcutRequest(platform.DynamicShortcutRequest{Op: "add", Shortcuts: []platform.DynamicShortcut{n}})
	return nil
}

// RemoveDynamicShortcuts removes shortcuts by ID.
func RemoveDynamicShortcuts(ids ...string) error {
	clean := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return nil
	}
	platform.QueueDynamicShortcutRequest(platform.DynamicShortcutRequest{Op: "remove", IDs: clean})
	return nil
}

// ClearDynamicShortcuts removes all runtime shortcuts.
func ClearDynamicShortcuts() error {
	platform.QueueDynamicShortcutRequest(platform.DynamicShortcutRequest{Op: "clear"})
	return nil
}

// TakeDynamicShortcutRequest returns the next queued Android ShortcutManager
// operation as JSON, or "". Apps have no reason to call it.
func TakeDynamicShortcutRequest() string { return platform.TakeDynamicShortcutRequest() }

// QueueShortcutClick is called by the generated Android entry when a dynamic
// shortcut intent arrives. Apps have no reason to call it.
func QueueShortcutClick(id, url string) { platform.QueueShortcutClick(id, url) }

// TakeShortcutClick returns the next dynamic shortcut tap once.
func TakeShortcutClick() (id, url string, ok bool) { return platform.TakeShortcutClick() }

func (a *App) dispatchShortcutClicks() bool {
	if a == nil {
		return false
	}
	changed := false
	for {
		id, url, ok := platform.TakeShortcutClick()
		if !ok {
			break
		}
		root := a.rootOrSelf()
		if root != nil && root.win != nil {
			if root.win.shortcutClick != nil {
				root.win.shortcutClick(id, url)
			} else if r := root.win.Router(); r != nil && url != "" {
				r.OpenURL(url)
				changed = true
			}
		}
	}
	return changed
}

// OnShortcutClick installs a handler for dynamic/static launcher shortcut taps.
// Without one the window's Router opens the shortcut URL directly. Register it
// in Bind; a reload replaces it.
func (w *Window) OnShortcutClick(fn func(id, url string)) {
	if w != nil {
		w.shortcutClick = fn
	}
}

var _ = tree.Router{}
