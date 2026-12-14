//go:build !js

package platform

import "testing"

func TestEventQueueRoutesByWindow(t *testing.T) {
	w1 := &Window{id: 101}
	w2 := &Window{id: 102}
	registerWindow(w1)
	registerWindow(w2)
	defer unregisterWindow(w1)
	defer unregisterWindow(w2)
	enqueueEvent(rawEvent{kind: evKey, window: 101})
	enqueueEvent(rawEvent{kind: evMotion, window: 102})
	enqueueEvent(rawEvent{kind: evTheme})
	evMu.Lock()
	q1 := append([]rawEvent(nil), evQueues[101]...)
	q2 := append([]rawEvent(nil), evQueues[102]...)
	evMu.Unlock()
	if len(q1) != 2 || q1[0].kind != evKey || q1[1].kind != evTheme {
		t.Fatalf("window 101 queue = %+v", q1)
	}
	if len(q2) != 2 || q2[0].kind != evMotion || q2[1].kind != evTheme {
		t.Fatalf("window 102 queue = %+v", q2)
	}
	unregisterWindow(w1)
	evMu.Lock()
	_, still := evQueues[101]
	evMu.Unlock()
	if still {
		t.Fatal("unregister left a queue behind")
	}
}
