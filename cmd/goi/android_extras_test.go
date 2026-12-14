//go:build !js && !wasip1

package main

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wellFormedXML(s string) error {
	dec := xml.NewDecoder(strings.NewReader(s))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAndroidShortcutsAndWidget(t *testing.T) {
	dir := t.TempDir()
	cfg := config{
		Name: "Reader", ID: "com.example.reader", Assets: "assets", Entrypoint: ".",
		Android: android{
			Shortcuts: []androidShortcut{
				{ID: "inbox", Label: "Inbox", Description: "Unread & <new>", URL: "reader://inbox?filter=unread&sort=new"},
				{ID: "search", Label: "Search"},
			},
			Widget:      true,
			WidgetLabel: "Reader <home>",
			WidgetText:  "Tap & read",
		},
	}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(project.dir, "app", "src", "main")
	res := filepath.Join(main, "res")
	java := filepath.Join(main, "java", "com", "example", "reader")
	xmlFiles := map[string]string{
		filepath.Join(res, "xml", "shortcuts.xml"):          readFileString(t, filepath.Join(res, "xml", "shortcuts.xml")),
		filepath.Join(res, "values", "goi_shortcuts.xml"):   readFileString(t, filepath.Join(res, "values", "goi_shortcuts.xml")),
		filepath.Join(res, "layout", "goi_widget.xml"):      readFileString(t, filepath.Join(res, "layout", "goi_widget.xml")),
		filepath.Join(res, "drawable", "goi_widget_bg.xml"): readFileString(t, filepath.Join(res, "drawable", "goi_widget_bg.xml")),
		filepath.Join(res, "xml", "goi_widget_info.xml"):    readFileString(t, filepath.Join(res, "xml", "goi_widget_info.xml")),
	}
	for path, content := range xmlFiles {
		if err := wellFormedXML(content); err != nil {
			t.Errorf("%s is not well-formed XML: %v\n%s", filepath.Base(path), err, content)
		}
	}
	shortcuts := xmlFiles[filepath.Join(res, "xml", "shortcuts.xml")]
	for _, want := range []string{
		`android:shortcutId="inbox"`,
		`android:shortcutId="search"`,
		`android:shortcutShortLabel="@string/goi_shortcut_inbox_short"`,
		`android:shortcutLongLabel="@string/goi_shortcut_inbox_long"`,
		`android:targetPackage="com.example.reader"`,
		`android:targetClass="com.example.reader.MainActivity"`,
		`android:data="reader://inbox?filter=unread&amp;sort=new"`,
		`android:data="reader://shortcuts/search"`,
	} {
		if !strings.Contains(shortcuts, want) {
			t.Errorf("shortcuts.xml is missing %s:\n%s", want, shortcuts)
		}
	}
	stringsXML := xmlFiles[filepath.Join(res, "values", "goi_shortcuts.xml")]
	for _, want := range []string{
		`<string name="goi_shortcut_inbox_short">Inbox</string>`,
		`<string name="goi_shortcut_inbox_long">Unread &amp; &lt;new&gt;</string>`,
		`<string name="goi_shortcut_search_long">Search</string>`,
	} {
		if !strings.Contains(stringsXML, want) {
			t.Errorf("goi_shortcuts.xml is missing %s:\n%s", want, stringsXML)
		}
	}
	layout := xmlFiles[filepath.Join(res, "layout", "goi_widget.xml")]
	for _, want := range []string{
		`android:text="Reader &lt;home&gt;"`,
		`android:text="Tap &amp; read"`,
		`android:background="@drawable/goi_widget_bg"`,
	} {
		if !strings.Contains(layout, want) {
			t.Errorf("widget layout is missing %s:\n%s", want, layout)
		}
	}
	provider := readFileString(t, filepath.Join(java, "GoiWidgetProvider.java"))
	for _, want := range []string{
		androidGeneratedMark,
		"package com.example.reader;",
		"public class GoiWidgetProvider extends AppWidgetProvider",
		"R.layout.goi_widget",
		"R.id.goi_widget_root",
		"MainActivity.class",
	} {
		if !strings.Contains(provider, want) {
			t.Errorf("widget provider is missing %s:\n%s", want, provider)
		}
	}
	manifestPath := filepath.Join(main, "AndroidManifest.xml")
	manifest := readFileString(t, manifestPath)
	for _, want := range []string{
		`android:name="android.app.shortcuts"`,
		`android:resource="@xml/shortcuts"`,
		`android:name=".GoiWidgetProvider"`,
		`<action android:name="android.appwidget.action.APPWIDGET_UPDATE" />`,
		`android:resource="@xml/goi_widget_info"`,
	} {
		if !strings.Contains(manifest, want) {
			t.Errorf("manifest is missing %s:\n%s", want, manifest)
		}
	}
	if n := strings.Count(manifest, "GoiWidgetProvider"); n != 1 {
		t.Errorf("manifest mentions GoiWidgetProvider %d times:\n%s", n, manifest)
	}
	if n := strings.Count(manifest, "android.app.shortcuts"); n != 1 {
		t.Errorf("manifest mentions shortcuts %d times:\n%s", n, manifest)
	}

	// Running again must not duplicate manifest blocks.
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, manifestPath); got != manifest {
		t.Errorf("second run changed the manifest:\nbefore:\n%s\nafter:\n%s", manifest, got)
	}

	// A hand-edited generated file is kept, and turning the feature off removes
	// only generated files and manifest blocks.
	customLayout := "<!-- custom widget layout -->\n"
	layoutPath := filepath.Join(res, "layout", "goi_widget.xml")
	if err := os.WriteFile(layoutPath, []byte(customLayout), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Android.Shortcuts = nil
	cfg.Android.Widget = false
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		t.Fatal(err)
	}
	for _, removed := range []string{
		filepath.Join(res, "xml", "shortcuts.xml"),
		filepath.Join(res, "values", "goi_shortcuts.xml"),
		filepath.Join(java, "GoiWidgetProvider.java"),
		filepath.Join(res, "drawable", "goi_widget_bg.xml"),
		filepath.Join(res, "xml", "goi_widget_info.xml"),
	} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Errorf("%s was not removed (err %v)", removed, err)
		}
	}
	if got := readFileString(t, layoutPath); got != customLayout {
		t.Errorf("hand-edited widget layout was overwritten: %q", got)
	}
	manifest = readFileString(t, manifestPath)
	for _, gone := range []string{"android.app.shortcuts", "GoiWidgetProvider", androidShortcutsStart, androidWidgetStart} {
		if strings.Contains(manifest, gone) {
			t.Errorf("manifest still contains %q after disabling:\n%s", gone, manifest)
		}
	}
	if err := wellFormedXML(manifest); err != nil {
		t.Fatalf("manifest is not well-formed XML: %v\n%s", err, manifest)
	}
}

func TestAndroidShortcutValidation(t *testing.T) {
	cfg := config{ID: "com.example.auth"}
	for i := 0; i < 6; i++ {
		cfg.Android.Shortcuts = append(cfg.Android.Shortcuts, androidShortcut{
			ID: "s" + string(rune('a'+i)), Label: "Shortcut",
		})
	}
	if _, err := resolveAndroidShortcuts(cfg); err == nil || !strings.Contains(err.Error(), "at most 5") {
		t.Errorf("six shortcuts = %v, want limit error", err)
	}
	cases := []androidShortcut{
		{ID: "Upper", Label: "Bad id"},
		{ID: "ok", Label: ""},
		{ID: "ok", Label: "Bad URL", URL: "not a url"},
		{ID: "ok", Label: "Space URL", URL: "auth://x/y z"},
	}
	for _, sc := range cases {
		cfg.Android.Shortcuts = []androidShortcut{sc}
		if _, err := resolveAndroidShortcuts(cfg); err == nil {
			t.Errorf("shortcut %+v was accepted", sc)
		}
	}
	cfg.Android.Shortcuts = []androidShortcut{{ID: "ok", Label: "OK"}}
	got, err := resolveAndroidShortcuts(cfg)
	if err != nil || len(got) != 1 || got[0].url != "auth://shortcuts/ok" || got[0].description != "OK" {
		t.Errorf("defaults = %+v, err %v", got, err)
	}
	cfg.Android.Shortcuts = []androidShortcut{
		{ID: "ok", Label: "OK"},
		{ID: "ok", Label: "Duplicate"},
	}
	if _, err := resolveAndroidShortcuts(cfg); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("duplicate id = %v, want duplicate error", err)
	}
}
