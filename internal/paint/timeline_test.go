package paint

import (
	"strings"
	"testing"
)

func TestTimelinePaint(t *testing.T) {
	l := list(t, `Window {
		Timeline {
			width: 300
			TimelineItem { time: "09:00" label: "Build started" supporting: "main" }
			TimelineItem { label: "Tests failed" icon: "error" error: true }
			TimelineItem { label: "Deployed" color: #00aa00ff }
		}
	}`, 400, 300)
	var texts, icons []string
	for _, op := range l.Ops {
		if op.Kind != Text {
			continue
		}
		if op.Icon {
			icons = append(icons, op.Text)
		} else {
			texts = append(texts, op.Text)
		}
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"09:00", "Build started", "main", "Tests failed", "Deployed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("text %q missing from %q", want, joined)
		}
	}
	if !strings.Contains(strings.Join(icons, "|"), "error") {
		t.Fatalf("icon marker missing: %v", icons)
	}
}
