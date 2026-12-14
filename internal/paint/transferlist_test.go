package paint

import (
	"strings"
	"testing"
)

func TestTransferListPaint(t *testing.T) {
	l := list(t, `Window {
		TransferList {
			width:           360
			options:         ["Alpha", "Beta", "Gamma"]
			selectedIndices: [2]
			sourceLabel:     "From"
			targetLabel:     "To"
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
	for _, want := range []string{"From", "To", "Alpha", "Beta", "Gamma"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("text %q missing from %v", want, texts)
		}
	}
	if strings.Count(joined, "Gamma") != 1 {
		t.Fatalf("selected option painted %d times, want once: %v", strings.Count(joined, "Gamma"), texts)
	}
	iconJoined := strings.Join(icons, "|")
	if !strings.Contains(iconJoined, "arrow_forward") || !strings.Contains(iconJoined, "arrow_back") {
		t.Fatalf("icons = %v, want both arrows", icons)
	}
}
