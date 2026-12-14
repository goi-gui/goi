package tree

import (
	"reflect"
	"testing"
)

func TestSankeyChartAdoptsLinks(t *testing.T) {
	tr, diag := BuildSource([]byte(`Window {
		SankeyChart {
			id:     flow
			values: true
			SankeyLink { from: "Visit"  to: "Signup" value: 60 }
			SankeyLink { from: "Visit"  to: "Bounce" value: 40 }
			SankeyLink { from: "Signup" to: "Paid"   value: 25 }
		}
	}`), nil)
	if !diag.Empty() {
		t.Fatal(diag)
	}
	n, _ := tr.ByID("flow")
	sk := n.(*SankeyChart)
	if len(sk.Base().Kids()) != 0 {
		t.Fatalf("links were not detached: %d children left", len(sk.Base().Kids()))
	}
	want := []SankeyLinkData{
		{From: "Visit", To: "Signup", Value: 60},
		{From: "Visit", To: "Bounce", Value: 40},
		{From: "Signup", To: "Paid", Value: 25},
	}
	if !reflect.DeepEqual(sk.Data, want) {
		t.Fatalf("data = %+v, want %+v", sk.Data, want)
	}
	if !sk.Values.Get() {
		t.Fatal("values prop lost")
	}
	got := sk.Links()
	got[0].Value = 999
	if sk.Data[0].Value != 60 {
		t.Fatal("Links returned the internal slice")
	}
	var picked []int
	sk.OnLinkSelect(func(i int) { picked = append(picked, i) })
	sk.LinkSelect.Emit(2)
	if !reflect.DeepEqual(picked, []int{2}) {
		t.Fatalf("link select = %v", picked)
	}
	sk.SetLinks([]SankeyLinkData{{From: "A", To: "B", Value: 3}})
	if len(sk.Data) != 1 || sk.Data[0].From != "A" {
		t.Fatalf("SetLinks data = %+v", sk.Data)
	}
}
