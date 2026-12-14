package ui

import (
	"testing"
)

const routerNestedUI = `Window {
	Router {
		id:             pages
		path:           "/settings/profile"
		pageTransition: none

		Route { id: home path: "/" Text { id: homeText text: "Home" } }

		Route {
			id:   settings
			path: "/settings/*"

			Router {
				id:             tabs
				path:           "/"
				pageTransition: none

				Route { id: profile path: "/profile" Text { id: profileText text: "Profile" } }
				Route { id: about path: "/about" Text { id: aboutText text: "About" } }
				Route { id: detail path: "/profile/:id" Text { id: detailText text: "Detail" } }
			}
		}
	}
}`

// TestRouterNestedRemainder: an inner Router matches the outer route's *
// capture, and its own push composes the outer prefix into the root history.
func TestRouterNestedRemainder(t *testing.T) {
	_, win, _ := inputFixture(t, routerNestedUI, 320, 400)
	pages := MustByID[*Router](win, "pages")
	settings := MustByID[*Route](win, "settings")
	tabs := MustByID[*Router](win, "tabs")
	profile := MustByID[*Route](win, "profile")
	about := MustByID[*Route](win, "about")

	if !settings.Visible() || !profile.Visible() || about.Visible() {
		t.Fatalf("initial: settings=%v profile=%v about=%v",
			settings.Visible(), profile.Visible(), about.Visible())
	}

	var changed []string
	pages.Changed.On(func(path string) { changed = append(changed, path) })

	tabs.Push("/about")
	if got := pages.Path.Get(); got != "/settings/about" {
		t.Fatalf("path = %q, want the composed path", got)
	}
	if !settings.Visible() || !about.Visible() || profile.Visible() {
		t.Fatalf("after push: settings=%v about=%v profile=%v",
			settings.Visible(), about.Visible(), profile.Visible())
	}
	if !tabs.CanBack() || !pages.CanBack() {
		t.Fatal("the composed push did not reach the root history")
	}
	if len(changed) != 1 || changed[0] != "/settings/about" {
		t.Fatalf("changed = %v", changed)
	}

	tabs.Back()
	if got := pages.Path.Get(); got != "/settings/profile" {
		t.Fatalf("after back path = %q", got)
	}
	if !profile.Visible() || about.Visible() {
		t.Fatalf("after back: profile=%v about=%v", profile.Visible(), about.Visible())
	}
}

// TestRouterNestedDeepLink: a full location feeds both routers, and the inner
// params and query come from the shared location.
func TestRouterNestedDeepLink(t *testing.T) {
	_, win, _ := inputFixture(t, routerNestedUI, 320, 400)
	pages := MustByID[*Router](win, "pages")
	tabs := MustByID[*Router](win, "tabs")
	detail := MustByID[*Route](win, "detail")

	if !pages.OpenURL("demo://settings/profile/42") {
		t.Fatal("OpenURL failed")
	}
	if got := pages.Path.Get(); got != "/settings/profile/42" {
		t.Fatalf("path = %q", got)
	}
	if !detail.Visible() {
		t.Fatal("the nested detail route did not show")
	}
	if got := tabs.Param("id"); got != "42" {
		t.Fatalf("nested param = %q", got)
	}

	pages.Push("/settings/about?tab=notes")
	if got := tabs.Query("tab"); got != "notes" {
		t.Fatalf("nested query = %q", got)
	}
	if !MustByID[*Route](win, "about").Visible() {
		t.Fatal("the nested about route did not show")
	}
}

// TestRouterNestedKeepsState: when the outer page leaves, the inner router
// keeps the route it showed instead of re-matching in the background.
func TestRouterNestedKeepsState(t *testing.T) {
	_, win, _ := inputFixture(t, routerNestedUI, 320, 400)
	pages := MustByID[*Router](win, "pages")
	tabs := MustByID[*Router](win, "tabs")

	tabs.Push("/about")
	pages.Push("/")
	if !MustByID[*Route](win, "home").Visible() {
		t.Fatal("the home route did not show")
	}
	pages.Back()
	if got := pages.Path.Get(); got != "/settings/about" {
		t.Fatalf("path = %q", got)
	}
	if !MustByID[*Route](win, "about").Visible() {
		t.Fatal("the inner router lost its page while hidden")
	}
}
