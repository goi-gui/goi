package ui

import (
	"testing"

	"github.com/goi-gui/goi/internal/layout"
)

const routerUI = `Window {
	Router {
		id:   pages
		path: "/"

		Route { id: homeRoute path: "/" Text { id: home text: "Home" } }
		Route { id: userRoute path: "/users/:id" Text { id: user text: "User" } }
		Route { id: filesRoute path: "/files/*" Text { id: files text: "Files" } }
	}
}`

// TestRouterShowsOneRoute: a push hides the old page, shows the matched one,
// captures its parameters, and back returns to the previous page.
func TestRouterShowsOneRoute(t *testing.T) {
	_, win, in := inputFixture(t, routerUI, 320, 200)
	pages := MustByID[*Router](win, "pages")
	home := MustByID[*Route](win, "homeRoute")
	user := MustByID[*Route](win, "userRoute")
	files := MustByID[*Route](win, "filesRoute")

	if !home.Visible() || user.Visible() || files.Visible() {
		t.Fatalf("initial: home=%v user=%v files=%v", home.Visible(), user.Visible(), files.Visible())
	}

	pages.Push("/users/42")
	layout.New(textMeasurer{}).Layout(win.tree.Root, 320, 200)
	if home.Visible() || !user.Visible() {
		t.Fatalf("after push: home=%v user=%v", home.Visible(), user.Visible())
	}
	if got := pages.Param("id"); got != "42" {
		t.Fatalf("param = %q, want 42", got)
	}

	in.back()
	if !home.Visible() || user.Visible() {
		t.Fatalf("after back: home=%v user=%v", home.Visible(), user.Visible())
	}
	if pages.CanBack() {
		t.Fatal("can back at the first entry")
	}
}

// TestRouterQueryAndURL: the query is readable and a custom-scheme link routes
// to its host and path.
func TestRouterQueryAndURL(t *testing.T) {
	_, win, _ := inputFixture(t, routerUI, 320, 200)
	pages := MustByID[*Router](win, "pages")

	pages.Push("/users/7?tab=posts")
	if got := pages.Query("tab"); got != "posts" {
		t.Fatalf("query = %q", got)
	}
	if got := pages.Path.Get(); got != "/users/7?tab=posts" {
		t.Fatalf("path = %q", got)
	}

	if !pages.OpenURL("myapp://files/a/b") {
		t.Fatal("OpenURL failed")
	}
	if got := pages.Path.Get(); got != "/files/a/b" {
		t.Fatalf("path = %q, want the custom scheme route", got)
	}
	if !MustByID[*Route](win, "filesRoute").Visible() {
		t.Fatal("the wildcard route did not show")
	}

	pages.OpenURL("https://example.com/users/9?tab=likes")
	if got := pages.Param("id"); got != "9" {
		t.Fatalf("param = %q", got)
	}
	if got := pages.Query("tab"); got != "likes" {
		t.Fatalf("query = %q", got)
	}
}

// TestRouterBackButton: with no field focused, the phone's back button leaves
// the page before it closes the app.
func TestRouterBackButton(t *testing.T) {
	_, win, in := inputFixture(t, routerUI, 320, 200)
	pages := MustByID[*Router](win, "pages")

	pages.Push("/users/1")
	pages.Push("/users/2")
	in.back()
	if got := pages.Path.Get(); got != "/users/1" {
		t.Fatalf("after first back path = %q", got)
	}
	in.back()
	if !MustByID[*Route](win, "homeRoute").Visible() {
		t.Fatal("back did not return home")
	}
}
