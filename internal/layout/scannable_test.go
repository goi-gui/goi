package layout_test

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/tree"
)

func TestScannableLayout(t *testing.T) {
	tr, diag := tree.BuildSource([]byte(`Window {
		Column {
			padding: 10
			QRCode { id: qrDefault data: "x" }
			QRCode { id: qrWidth width: 120 data: "x" }
			QRCode { id: qrHeight height: 80 data: "x" }
			Barcode { id: barDefault data: "x" }
			Barcode { id: barSized width: 400 height: 60 data: "x" }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	layout.New(nil).Layout(tr.Root, 600, 1000)
	get := func(id string) tree.Rect {
		n, _ := tr.ByID(id)
		return n.Base().Bounds()
	}
	for _, tc := range []struct {
		id string
		w  float64
		h  float64
	}{
		{"qrDefault", 200, 200},
		{"qrWidth", 120, 120},
		{"qrHeight", 80, 80},
		{"barDefault", 320, 80},
		{"barSized", 400, 60},
	} {
		r := get(tc.id)
		if r.W != tc.w || r.H != tc.h {
			t.Errorf("%s = %vx%v, want %vx%v", tc.id, r.W, r.H, tc.w, tc.h)
		}
	}
}
