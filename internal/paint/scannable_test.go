package paint

import (
	"strings"
	"testing"
)

func TestScannablePaint(t *testing.T) {
	l := list(t, `Window {
		QRCode {
			width:      200
			height:     200
			data:       "hello"
			foreground: #ff0000ff
		}
		Barcode {
			width:  320
			height: 80
			data:   "GOI-128"
		}
	}`, 400, 400)
	white, red := 0, 0
	for _, op := range l.Ops {
		if op.Kind != Fill {
			continue
		}
		switch op.Color {
		case 0xFFFFFFFF:
			white++
		case 0xFF0000FF:
			red++
		case 0x000000FF:
			// barcode bars use the default black foreground
		}
	}
	if white < 2 {
		t.Fatalf("white code backgrounds = %d, want 2", white)
	}
	if red < 50 {
		t.Fatalf("QR modules in red = %d, want the QR matrix", red)
	}
	// The barcode's start pattern plus bars produce several black runs.
	black := 0
	for _, op := range l.Ops {
		if op.Kind == Fill && op.Color == 0x000000FF {
			black++
		}
	}
	if black < 5 {
		t.Fatalf("barcode bar fills = %d, want several bars", black)
	}
}

func TestScannablePaintErrors(t *testing.T) {
	l := list(t, `Window {
		Column {
			QRCode { width: 200 height: 200 data: "`+strings.Repeat("a", 220)+`" }
			Barcode { width: 320 height: 80 data: "café" }
		}
	}`, 400, 400)
	var texts []string
	for _, op := range l.Ops {
		if op.Kind == Text && !op.Icon {
			texts = append(texts, op.Text)
		}
	}
	joined := strings.Join(texts, "|")
	if !strings.Contains(joined, "QR data too long") {
		t.Fatalf("missing QR error text in %v", texts)
	}
	if !strings.Contains(joined, "Barcode data must be printable ASCII") {
		t.Fatalf("missing barcode error text in %v", texts)
	}
}
