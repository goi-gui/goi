//go:build !js && !wasip1

package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeTestIcon(t *testing.T, dir string) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 4), G: uint8(y * 4), B: 180, A: 255})
		}
	}
	f, err := os.Create(filepath.Join(dir, "assets", "icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func writeFakeWasm(payload string) runFunc {
	return func(_ string, args []string, _, _ io.Writer, _ []string) error {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-o" {
				if err := os.MkdirAll(filepath.Dir(args[i+1]), 0o755); err != nil {
					return err
				}
				return os.WriteFile(args[i+1], []byte(payload), 0o644)
			}
		}
		return nil
	}
}

func TestBuildWebExportWritesPWA(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\nid: com.example.myapp\nicon: assets/icon.png\nversion: 1.2.3\n")
	writeTestIcon(t, dir)
	out, err := buildProject(dir, "js", "wasm", writeFakeWasm("wasm-one"), io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	webDir := filepath.Dir(out)
	if filepath.Base(out) != "myapp.wasm" {
		t.Fatalf("out = %q, want dist/js-wasm/myapp.wasm", out)
	}
	for _, name := range []string{
		"index.html", "manifest.webmanifest", "service-worker.js", "wasm_exec.js",
		"icon-192.png", "icon-512.png",
	} {
		fi, err := os.Stat(filepath.Join(webDir, name))
		if err != nil || fi.Size() == 0 {
			t.Errorf("%s missing or empty: %v", name, err)
		}
	}
	index, _ := os.ReadFile(filepath.Join(webDir, "index.html"))
	for _, want := range []string{
		`<title>myapp</title>`,
		`rel="manifest" href="./manifest.webmanifest"`,
		`navigator.serviceWorker.register("./service-worker.js")`,
		`WebAssembly.instantiateStreaming(fetch("./myapp.wasm"), go.importObject)`,
		`id="goi-loader"`,
		`src="./wasm_exec.js"`,
		`__goiPushClick`, `__goiPushSubscription`,
	} {
		if !strings.Contains(string(index), want) {
			t.Errorf("index.html lacks %q:\n%s", want, index)
		}
	}

	raw, _ := os.ReadFile(filepath.Join(webDir, "manifest.webmanifest"))
	var manifest webManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("manifest JSON: %v\n%s", err, raw)
	}
	if manifest.Name != "myapp" || manifest.ShortName != "myapp" || manifest.ID != "com.example.myapp" ||
		manifest.StartURL != "./" || manifest.Scope != "./" || manifest.Display != "standalone" ||
		len(manifest.Icons) != 2 {
		t.Fatalf("manifest = %+v", manifest)
	}
	if manifest.Icons[0].Src != "./icon-192.png" || manifest.Icons[0].Sizes != "192x192" ||
		manifest.Icons[1].Src != "./icon-512.png" || manifest.Icons[1].Sizes != "512x512" {
		t.Fatalf("manifest icons = %+v", manifest.Icons)
	}

	for _, size := range []int{192, 512} {
		f, err := os.Open(filepath.Join(webDir, "icon-"+strconv.Itoa(size)+".png"))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != size || cfg.Height != size {
			t.Fatalf("icon-%d = %dx%d err=%v", size, cfg.Width, cfg.Height, err)
		}
	}

	sw, _ := os.ReadFile(filepath.Join(webDir, "service-worker.js"))
	swText := string(sw)
	for _, want := range []string{
		`const CACHE = "goi-`,
		`"./index.html"`, `"./myapp.wasm"`, `"./wasm_exec.js"`, `"./manifest.webmanifest"`,
		`"./icon-192.png"`, `"./icon-512.png"`,
		`addEventListener("install"`, `addEventListener("activate"`, `addEventListener("fetch"`,
		`addEventListener("push"`, `addEventListener("notificationclick"`,
		`addEventListener("pushsubscriptionchange"`, `goi-push-click`, `goi-push-subscription`, `goi_push_route`,
		`showNotification(title, options)`, `const DEFAULT_TITLE = "myapp";`,
		`self.skipWaiting()`, `caches.match("./index.html")`,
	} {
		if !strings.Contains(swText, want) {
			t.Errorf("service-worker.js lacks %q:\n%s", want, swText)
		}
	}
	firstCache := strings.Split(swText, "\n")[0]

	// A different wasm changes the cache name so old cached code is replaced.
	if _, err := buildProject(dir, "js", "wasm", writeFakeWasm("wasm-two"), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	sw2, _ := os.ReadFile(filepath.Join(webDir, "service-worker.js"))
	secondCache := strings.Split(string(sw2), "\n")[0]
	if firstCache == secondCache {
		t.Fatalf("cache name did not change: %s", firstCache)
	}
}

func TestBuildWebExportFallsBackWithoutIcon(t *testing.T) {
	dir := buildProjectDir(t, "name: no icon app\n")
	out, err := buildProject(dir, "js", "wasm", writeFakeWasm("wasm"), io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	webDir := filepath.Dir(out)
	raw, _ := os.ReadFile(filepath.Join(webDir, "manifest.webmanifest"))
	var manifest webManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "no icon app" || manifest.ShortName != "no icon app" {
		t.Fatalf("manifest = %+v", manifest)
	}
	f, err := os.Open(filepath.Join(webDir, "icon-192.png"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width != 192 || cfg.Height != 192 {
		t.Fatalf("fallback icon = %+v err=%v", cfg, err)
	}
}

func TestBuildProjectForServeSkipsWebExport(t *testing.T) {
	dir := buildProjectDir(t, "name: myapp\n")
	out, err := buildProjectForServe(dir, "js", "wasm", writeFakeWasm("wasm"), io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("wasm missing: %v", err)
	}
	for _, name := range []string{"index.html", "manifest.webmanifest", "service-worker.js"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(out), name)); err == nil {
			t.Fatalf("serve build unexpectedly wrote %s", name)
		}
	}
}
