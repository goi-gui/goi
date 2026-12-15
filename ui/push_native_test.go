package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
	"github.com/goi-gui/goi/internal/platform"
)

func TestPushDispatchHandlersAndRoute(t *testing.T) {
	platform.QueuePushClick("myapp://users/42")
	a, _, _ := inputFixture(t, routerUI, 320, 200)
	if !a.dispatchPush() {
		t.Fatal("push click route did not request a frame")
	}
	pages := MustByID[*Router](a.win, "pages")
	if got := pages.Param("id"); got != "42" {
		t.Fatalf("router param = %q, want 42", got)
	}

	var gotMsg PushMessage
	OnPush(func(m PushMessage) { gotMsg = m })
	platform.QueuePushMessageJSON(`{"title":"Hi","body":"There","route":"/inbox"}`)
	a.dispatchPush()
	if gotMsg.Title != "Hi" || gotMsg.Body != "There" || gotMsg.Route != "/inbox" {
		t.Fatalf("OnPush got %+v", gotMsg)
	}
	OnPush(nil)

	var clicked string
	OnPushClick(func(route string) { clicked = route })
	platform.QueuePushClick("/inbox")
	a.dispatchPush()
	if clicked != "/inbox" {
		t.Fatalf("OnPushClick = %q", clicked)
	}
	OnPushClick(nil)

	var token string
	platform.QueuePushToken("fcm-token-1")
	OnPushToken(func(tok string) { token = tok })
	if token != "fcm-token-1" {
		t.Fatalf("OnPushToken immediate = %q", token)
	}
	platform.QueuePushToken("fcm-token-2")
	OnPushToken(func(tok string) { token = tok })
	a.dispatchPush()
	if token != "fcm-token-2" {
		t.Fatalf("OnPushToken update = %q", token)
	}
	OnPushToken(nil)
	_ = layout.New
}
