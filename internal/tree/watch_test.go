package tree

import (
	"strings"
	"testing"
)

// TestWatchFieldFiresOncePerFrame: a write queues the field, the drain runs the
// watcher once, and a second write of the same value does not fire again.
func TestWatchFieldFiresOncePerFrame(t *testing.T) {
	tr, diag := BuildSource([]byte(eachUI), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	calls := 0
	tr.WatchField("Test.count", func() { calls++ })

	tr.SetStoreData("Test", "count", 1.0)
	if calls != 0 {
		t.Fatalf("the watcher ran inside the write: %d", calls)
	}
	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("a drain with nothing pending fired the watcher: %d", calls)
	}

	tr.SetStoreData("Test", "count", 1.0)
	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("the same value fired the watcher: %d", calls)
	}

	tr.SetStoreData("Test", "count", 2.0)
	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("a new value did not fire: %d", calls)
	}
}

// TestWatchFieldBatchesWrites: three writes in one frame call the watcher once,
// and each field has its own watcher.
func TestWatchFieldBatchesWrites(t *testing.T) {
	tr, diag := BuildSource([]byte(eachUI), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	countCalls, loadingCalls := 0, 0
	tr.WatchField("Test.count", func() { countCalls++ })
	tr.WatchField("Test.loading", func() { loadingCalls++ })

	tr.SetStoreData("Test", "count", 1.0)
	tr.SetStoreData("Test", "count", 2.0)
	tr.SetStoreData("Test", "count", 3.0)
	tr.SetStoreData("Test", "loading", true)
	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if countCalls != 1 || loadingCalls != 1 {
		t.Fatalf("count=%d loading=%d, want 1 and 1", countCalls, loadingCalls)
	}
}

// TestWatchFieldRunsInRegistrationOrder, because a watcher may set up state the
// next one reads.
func TestWatchFieldRunsInRegistrationOrder(t *testing.T) {
	tr, diag := BuildSource([]byte(eachUI), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	var order []string
	tr.WatchField("Test.count", func() { order = append(order, "first") })
	tr.WatchField("Test.count", func() { order = append(order, "second") })
	tr.SetStoreData("Test", "count", 1.0)
	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "first,second" {
		t.Fatalf("order = %v", order)
	}
}

// TestUnwatchRemovesTheWatcher: the returned function stops the calls, and a
// second call is harmless.
func TestUnwatchRemovesTheWatcher(t *testing.T) {
	tr, diag := BuildSource([]byte(eachUI), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	calls := 0
	unwatch := tr.WatchField("Test.count", func() { calls++ })
	unwatch()
	unwatch()
	tr.SetStoreData("Test", "count", 1.0)
	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("a removed watcher ran: %d", calls)
	}
	if tr.WatchCount("Test.count") != 0 {
		t.Fatalf("the watcher is still registered")
	}
}

// TestWatchChainedValueLandsInTheSameDrain: a watcher that writes another
// watched field runs that field's watcher in the same frame.
func TestWatchChainedValueLandsInTheSameDrain(t *testing.T) {
	tr, diag := BuildSource([]byte(eachUI), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	var seen float64
	tr.WatchField("Test.count", func() {
		if v, ok := tr.vars["Test.loading"]; !ok || v != true {
			tr.SetStoreData("Test", "loading", true)
		}
	})
	tr.WatchField("Test.loading", func() {
		if v, ok := tr.vars["Test.count"]; ok {
			seen, _ = v.(float64)
		}
	})
	tr.SetStoreData("Test", "count", 7.0)
	if err := tr.DrainWatch(); err != nil {
		t.Fatal(err)
	}
	if seen != 7.0 {
		t.Fatalf("the chained watcher saw %v, want 7", seen)
	}
}

// TestWatchRoundLimit: two watchers that keep changing each other's fields are
// stopped with an error instead of hanging the frame.
func TestWatchRoundLimit(t *testing.T) {
	tr, diag := BuildSource([]byte(eachUI), nil)
	if !diag.Empty() {
		t.Fatalf("%v", diag)
	}
	tr.WatchField("Test.count", func() {
		v, _ := tr.vars["Test.count"].(float64)
		tr.SetStoreData("Test", "count", v+1)
	})
	tr.SetStoreData("Test", "count", 1.0)
	if err := tr.DrainWatch(); err == nil {
		t.Fatal("a watcher that changes its own field was not reported")
	}
}
