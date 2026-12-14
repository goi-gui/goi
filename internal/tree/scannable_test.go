package tree

import (
	"strings"
	"testing"
)

func TestQRCodeAndBarcodeProps(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		QRCode {
			id:              qr
			data:            "hello"
			errorCorrection: high
			foreground:      #112233ff
		}
		Barcode {
			id:   bar
			data: "GOI-128"
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("qr")
	q := n.(*QRCode)
	if q.Data.Get() != "hello" || q.ErrorCorrection.Get() != "high" {
		t.Fatalf("qr props = %q/%q", q.Data.Get(), q.ErrorCorrection.Get())
	}
	if q.Foreground.Get() != 0x112233FF {
		t.Fatalf("foreground = %#x, want 0x112233ff", q.Foreground.Get())
	}
	m1, err := q.Matrix()
	if err != nil || len(m1) != 21 {
		t.Fatalf("matrix = %dx%d err=%v, want 21x21", len(m1), len(m1[0]), err)
	}
	m2, _ := q.Matrix()
	if &m1[0][0] != &m2[0][0] {
		t.Fatal("matrix cache missed for unchanged props")
	}
	if sem, ok := q.Base().Semantic(); !ok || sem.Role != "image" || sem.Label != "hello" {
		t.Fatalf("qr semantic = %+v ok=%v", sem, ok)
	}

	q.Data.Set(strings.Repeat("a", 214))
	if _, err := q.Matrix(); err == nil {
		t.Fatal("medium QR accepted 214 bytes; version 10 holds 213")
	}

	nb, _ := tr.ByID("bar")
	b := nb.(*Barcode)
	if b.Data.Get() != "GOI-128" {
		t.Fatalf("barcode data = %q", b.Data.Get())
	}
	if sem, ok := b.Base().Semantic(); !ok || sem.Role != "image" || sem.Label != "GOI-128" {
		t.Fatalf("barcode semantic = %+v ok=%v", sem, ok)
	}
}
