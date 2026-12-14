package schema

import "testing"

func TestSankeyChildRules(t *testing.T) {
	src := `Window {
		SankeyChart {
			SankeyLink { from: "Visit" to: "Signup" value: 60 }
		}
	}`
	if _, diag := validate(t, src); !diag.Empty() {
		t.Fatalf("valid SankeyChart rejected: %v", diag)
	}
	if _, diag := validate(t, `Window { SankeyLink { from: "A" to: "B" value: 1 } }`); diag.Empty() {
		t.Fatal("SankeyLink outside SankeyChart accepted")
	}
	if _, diag := validate(t, `Window { SankeyChart { Text { text: "x" } } }`); diag.Empty() {
		t.Fatal("non-SankeyLink child accepted")
	}
}
