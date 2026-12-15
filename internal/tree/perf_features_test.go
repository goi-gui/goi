package tree

import (
	"testing"
)

func perfTreeBuild(b *testing.B, src string) *Tree {
	b.Helper()
	tr, diag := BuildSource([]byte(src), nil)
	if !diag.Empty() {
		b.Fatalf("design: %v", diag)
	}
	return tr
}

func BenchmarkFeature_FormValidation(b *testing.B) {
	tr := perfTreeBuild(b, `Window { Form { id: form padding: 16 spacing: 12
		TextField { id: name label: "Name" width: 100% }
		TextField { id: email label: "Email" width: 100% }
		TextField { id: user label: "User" width: 100% }
		TextField { id: city label: "City" width: 100% }
		TextField { id: note label: "Note" width: 100% }
		TextField { id: code label: "Code" width: 100% }
	} }`)
	n, _ := tr.ByID("form")
	form := n.(*Form)
	form.SetValidator("name", func(v string) string {
		if v == "" {
			return "Name required"
		}
		return ""
	})
	form.SetValidator("email", func(v string) string {
		if v == "" {
			return "Email required"
		}
		return ""
	})
	for _, id := range []string{"user", "city", "note", "code"} {
		form.SetValidator(id, func(v string) string { return "" })
	}
	if win, ok := tr.ByID("name"); ok {
		win.(*TextField).Text.Set("Kaan")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			form.ValidateAll()
		} else {
			form.ValidateAll()
		}
	}
}

func BenchmarkFeature_RouterMatch(b *testing.B) {
	patterns := []string{"/", "/users/:id", "/files/*", "/settings/:tab/security"}
	paths := []string{"/", "/users/42", "/files/a/b/c.txt", "/settings/profile/security", "/nope"}
	b.ReportAllocs()
	b.ResetTimer()
	var ok bool
	var p map[string]string
	for i := 0; i < b.N; i++ {
		for j, pat := range patterns {
			path := paths[j%len(paths)]
			loc := cleanLocation(path)
			path, raw := splitLocation(loc)
			_ = parseQuery(raw)
			p, ok = matchRoute(pat, path)
			if ok && p != nil {
				_ = p
			}
		}
	}
	_ = ok
}

func BenchmarkFeature_DeepLinkRoute(b *testing.B) {
	tr := perfTreeBuild(b, `Window { Router { id: r path: "/" pageTransition: fade duration: 200ms
		Route { path: "/" Text { text: "Home" } }
		Route { path: "/users/:id" Text { text: "User" } }
		Route { path: "/settings/:tab" Text { text: "Settings" } }
	} }`)
	n, _ := tr.ByID("r")
	r := n.(*Router)
	r.Sync()
	urls := []string{"https://app.example/users/42?tab=profile", "myapp://settings/security?tab=keys", "https://app.example/users/7"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !r.OpenURL(urls[i%len(urls)]) {
			b.Fatal("url parse")
		}
		r.Back()
	}
}

func BenchmarkFeature_CommandPaletteFilter(b *testing.B) {
	tr := perfTreeBuild(b, `Window { Stack { width: 100% height: 100% CommandPalette { id: palette } } }`)
	n, _ := tr.ByID("palette")
	p := n.(*CommandPalette)
	cmds := make([]Command, 80)
	words := []string{"Save", "Open", "Settings", "Format", "Build", "Deploy", "Search", "Replace", "Theme", "Window"}
	for i := range cmds {
		cmds[i] = Command{
			ID: "cmd-" + words[i%len(words)] + "-" + string(rune('a'+i%26)), Label: words[i%len(words)] + " command " + string(rune('a'+i%26)),
			Detail: "workspace action detail", Keywords: "palette editor file",
		}
	}
	p.SetCommands(cmds...)
	queries := []string{"save file", "open settings", "format build"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.Text.Set(queries[i%len(queries)])
		_ = p.Filtered()
	}
}

func BenchmarkFeature_SpringCurve(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	var sum float64
	for i := 0; i < b.N; i++ {
		for j := 0; j < 64; j++ {
			sum += SpringCurve(float64(j) / 64)
		}
	}
	_ = sum
}
