package tree

import (
	"math"
	"testing"
)

func TestVirtualSizeAtFallsBackToEstimate(t *testing.T) {
	v := &virtualEach{est: 24}
	v.ensure(3)
	v.sizes[1], v.known[1] = 40, true
	if got := v.sizeAt(0); got != 24 {
		t.Fatalf("unknown item = %v, want the estimate", got)
	}
	if got := v.sizeAt(1); got != 40 {
		t.Fatalf("measured item = %v, want 40", got)
	}
	// A zero-size row cannot move the window, so it counts as one pixel.
	v.sizes[2], v.known[2] = 0, true
	if got := v.sizeAt(2); got != 1 {
		t.Fatalf("empty item = %v, want 1", got)
	}
	if got := v.sizeAt(99); got != 24 {
		t.Fatalf("out of range item = %v, want the estimate", got)
	}
}

func TestVirtualEnsureKeepsMeasuredSizes(t *testing.T) {
	v := &virtualEach{est: 10, first: 4, last: 8}
	v.ensure(5)
	if v.last != 5 {
		t.Fatalf("window %d..%d, want the end clamped to 5", v.first, v.last)
	}
	v.sizes[2], v.known[2] = 30, true
	v.ensure(10)
	if len(v.sizes) != 10 || !v.known[2] || v.sizes[2] != 30 {
		t.Fatalf("measured size lost: sizes=%v known=%v", v.sizes, v.known)
	}
	if v.first != 4 || v.last != 5 {
		t.Fatalf("window moved to %d..%d", v.first, v.last)
	}
	v.ensure(3)
	if v.first != 3 || v.last != 3 {
		t.Fatalf("window %d..%d, want it clamped to the count", v.first, v.last)
	}
}

func TestVirtualFenwickMatchesPrefixSums(t *testing.T) {
	v := &virtualEach{est: 10, gap: 2}
	v.ensure(6)
	v.sizes[3], v.known[3] = 100, true
	v.buildBit(6)
	for i := 1; i <= 6; i++ {
		want := 0.0
		for j := 0; j < i; j++ {
			want += v.sizeAt(j) + v.gap
		}
		if got := v.bitSum(i); math.Abs(got-want) > 1e-9 {
			t.Fatalf("bitSum(%d) = %v, want %v", i, got, want)
		}
	}
	before := v.pos(4)
	v.bitAdd(1, 8)
	if got, want := v.pos(4), before+8; math.Abs(got-want) > 1e-9 {
		t.Fatalf("pos(4) = %v after growing item 1, want %v", got, want)
	}
	if v.bitAdd(1, 0); v.pos(4) != before+8 {
		t.Fatal("a zero delta moved the tree")
	}
	if got := v.pos(-1); got != 0 {
		t.Fatalf("pos(-1) = %v", got)
	}
	if got := v.pos(99); got != 0 {
		t.Fatalf("pos(99) = %v, want 0 for an index past the model", got)
	}
}

func TestSeqOfSlicesMapsAndNumbers(t *testing.T) {
	seq, ok := seqOf([]string{"a", "b"})
	if !ok || seq.n != 2 {
		t.Fatalf("slice = %v, %v", seq, ok)
	}
	if p := seq.at(1); p.key != float64(1) || p.value != "b" {
		t.Fatalf("slice at 1 = %#v", p)
	}
	if p := seq.at(2); p.key != nil || p.value != nil {
		t.Fatalf("out of range = %#v, want the zero pair", p)
	}

	seq, ok = seqOf(map[string]int{"b": 2, "a": 1})
	if !ok || seq.n != 2 {
		t.Fatalf("map = %v, %v", seq, ok)
	}
	if p := seq.at(0); p.key != "a" || p.value != 1 {
		t.Fatalf("map at 0 = %#v, want the sorted first key", p)
	}

	seq, ok = seqOf(3)
	if !ok || seq.n != 3 || !seq.number {
		t.Fatalf("number = %v, %v", seq, ok)
	}
	if p := seq.at(2); p.key != float64(2) || p.value != float64(2) {
		t.Fatalf("number at 2 = %#v", p)
	}

	n := 4
	if seq, ok := seqOf(&n); !ok || seq.n != 4 {
		t.Fatalf("pointer = %v, %v", seq, ok)
	}
	var nilPtr *int
	if _, ok := seqOf(nilPtr); ok {
		t.Fatal("a nil pointer was ranged")
	}
	if _, ok := seqOf(nil); ok {
		t.Fatal("nil was ranged")
	}
	if _, ok := seqOf(map[int]string{1: "a"}); ok {
		t.Fatal("a non-string-keyed map was ranged")
	}
	if seq, ok := seqOf(-5); !ok || seq.n != 0 {
		t.Fatalf("negative count = %v, %v; want an empty sequence", seq, ok)
	}
}
