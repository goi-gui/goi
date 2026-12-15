package platform

import (
	"testing"
)

func TestPushQueues(t *testing.T) {
	QueuePushToken("tok-1")
	if tok := CurrentPushToken(); tok != "tok-1" {
		t.Fatalf("CurrentPushToken = %q", tok)
	}
	if tok, ok := TakePushToken(); !ok || tok != "tok-1" {
		t.Fatalf("TakePushToken = %q,%v", tok, ok)
	}
	if _, ok := TakePushToken(); ok {
		t.Fatal("token returned twice")
	}
	QueuePushMessageJSON(`{"title":"Build","body":"Done","data":{"url":"/builds/7"}}`)
	msg, ok := TakePushMessage()
	if !ok || msg.Title != "Build" || msg.Body != "Done" || msg.Route != "/builds/7" {
		t.Fatalf("message = %+v ok=%v", msg, ok)
	}
	QueuePushMessageJSON("not json")
	if _, ok := TakePushMessage(); ok {
		t.Fatal("invalid JSON queued a message")
	}
	QueuePushClick("myapp://users/42")
	QueuePushClick("")
	if route, ok := TakePushClick(); !ok || route != "myapp://users/42" {
		t.Fatalf("click = %q,%v", route, ok)
	}
	if _, ok := TakePushClick(); ok {
		t.Fatal("click returned twice")
	}
}
