//go:build !js && !wasip1

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
)

// webManifest is the PWA manifest written next to a browser build.
type webManifest struct {
	Name            string            `json:"name"`
	ShortName       string            `json:"short_name"`
	ID              string            `json:"id,omitempty"`
	StartURL        string            `json:"start_url"`
	Scope           string            `json:"scope"`
	Display         string            `json:"display"`
	BackgroundColor string            `json:"background_color"`
	ThemeColor      string            `json:"theme_color"`
	Icons           []webManifestIcon `json:"icons"`
}

type webManifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

// generateWebExport writes a complete installable, offline-capable site beside
// the wasm: index.html, wasm_exec.js, manifest.webmanifest, 192/512 icons and
// service-worker.js. It is only used for goi build, not the dev server.
func generateWebExport(projectDir string, cfg config, wasmPath string) error {
	outDir := filepath.Dir(wasmPath)
	wasmName := filepath.Base(wasmPath)
	wasm, err := os.ReadFile(wasmPath)
	if err != nil {
		return fmt.Errorf("read browser build: %w", err)
	}
	if err := copyWasmExec(outDir); err != nil {
		return err
	}
	icons, err := writeWebIcons(projectDir, cfg.Icon, outDir)
	if err != nil {
		return err
	}
	manifest := buildManifest(cfg)
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	manifestBytes = append(manifestBytes, '\n')
	if err := os.WriteFile(filepath.Join(outDir, "manifest.webmanifest"), manifestBytes, 0o644); err != nil {
		return err
	}
	index := buildWebIndex(cfg.Name, wasmName)
	if err := os.WriteFile(filepath.Join(outDir, "index.html"), []byte(index), 0o644); err != nil {
		return err
	}
	assets := []string{
		"./index.html",
		"./" + wasmName,
		"./wasm_exec.js",
		"./manifest.webmanifest",
		"./icon-192.png",
		"./icon-512.png",
	}
	version := webCacheVersion(wasm, manifestBytes, icons)
	appName := cfg.Name
	if appName == "" {
		appName = "goi app"
	}
	if err := os.WriteFile(filepath.Join(outDir, "service-worker.js"), []byte(buildServiceWorker(version, appName, assets)), 0o644); err != nil {
		return err
	}
	return nil
}

func webCacheVersion(wasm, manifest []byte, icons [][]byte) string {
	h := sha256.New()
	h.Write(wasm)
	h.Write(manifest)
	for _, icon := range icons {
		h.Write(icon)
	}
	return "goi-" + hex.EncodeToString(h.Sum(nil)[:8])
}

func buildManifest(cfg config) webManifest {
	name := cfg.Name
	if name == "" {
		name = "goi app"
	}
	short := []rune(name)
	if len(short) > 12 {
		short = short[:12]
	}
	return webManifest{
		Name:            name,
		ShortName:       string(short),
		ID:              cfg.ID,
		StartURL:        "./",
		Scope:           "./",
		Display:         "standalone",
		BackgroundColor: "#FEF7FF",
		ThemeColor:      "#6750A4",
		Icons: []webManifestIcon{
			{Src: "./icon-192.png", Sizes: "192x192", Type: "image/png", Purpose: "any"},
			{Src: "./icon-512.png", Sizes: "512x512", Type: "image/png", Purpose: "any maskable"},
		},
	}
}

func buildWebIndex(name, wasmName string) string {
	title := html.EscapeString(name)
	wasmURL := "./" + wasmName
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="theme-color" content="#6750A4">
<meta name="mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-capable" content="yes">
<title>%s</title>
<link rel="manifest" href="./manifest.webmanifest">
<link rel="icon" type="image/png" href="./icon-192.png">
<link rel="apple-touch-icon" href="./icon-192.png">
<style>
	html, body { margin: 0; height: 100%%; overflow: hidden; background: #FEF7FF; }
	canvas { width: 100%%; height: 100%%; display: block; touch-action: none; outline: none; }
	#goi-loader { position: fixed; inset: 0; display: grid; place-items: center; align-content: center; gap: 16px; background: #FEF7FF; color: #1D1B20; font: 500 16px/1.4 system-ui, sans-serif; transition: opacity .2s ease; pointer-events: none; }
	#goi-loader.done { opacity: 0; }
	#goi-spinner { width: 40px; height: 40px; border-radius: 50%%; border: 4px solid #E8DEF8; border-top-color: #6750A4; animation: goi-spin .9s linear infinite; }
	@keyframes goi-spin { to { transform: rotate(360deg); } }
	@media (prefers-reduced-motion: reduce) { #goi-spinner { animation: none; } }
</style>
</head>
<body>
<div id="goi-loader" role="status" aria-live="polite"><div id="goi-spinner" aria-hidden="true"></div><span>%s</span></div>
<canvas></canvas>
<script src="./wasm_exec.js"></script>
<script>
(() => {
	const loader = document.getElementById("goi-loader");
	document.addEventListener("goi-ready", () => {
		if (loader) { loader.classList.add("done"); loader.setAttribute("aria-hidden", "true"); }
	}, { once: true });
	if ("serviceWorker" in navigator) {
		navigator.serviceWorker.addEventListener("message", (event) => {
			const msg = event && event.data;
			if (!msg) return;
			if (msg.type === "goi-push-click" && typeof window.__goiPushClick === "function") {
				window.__goiPushClick(msg.route || "");
			} else if (msg.type === "goi-push-subscription" && typeof window.__goiPushSubscription === "function") {
				window.__goiPushSubscription(msg.subscription || "");
			}
		});
		window.addEventListener("load", () => {
			navigator.serviceWorker.register("./service-worker.js").catch(() => {});
		});
	}
	const go = new Go();
	WebAssembly.instantiateStreaming(fetch(%q), go.importObject)
		.then((result) => go.run(result.instance))
		.catch((err) => {
			if (!loader) return;
			loader.innerHTML = "";
			const msg = document.createElement("span");
			msg.textContent = "goi: " + err;
			loader.appendChild(msg);
		});
})();
</script>
</body>
</html>
`, title, title, wasmURL)
}

func buildServiceWorker(version, appName string, assets []string) string {
	list, _ := json.Marshal(assets)
	title, _ := json.Marshal(appName)
	return fmt.Sprintf(`const CACHE = %q;
const ASSETS = %s;
const DEFAULT_TITLE = %s;

self.addEventListener("install", (event) => {
	event.waitUntil(
		caches.open(CACHE)
			.then((cache) => cache.addAll(ASSETS))
			.then(() => self.skipWaiting())
	);
});

self.addEventListener("activate", (event) => {
	event.waitUntil(
		caches.keys()
			.then((keys) => Promise.all(keys.filter((key) => key !== CACHE).map((key) => caches.delete(key))))
			.then(() => self.clients.claim())
	);
});

self.addEventListener("fetch", (event) => {
	const request = event.request;
	if (request.method !== "GET") return;
	const url = new URL(request.url);
	if (url.origin !== self.location.origin) return;
	if (request.mode === "navigate") {
		event.respondWith(
			fetch(request)
				.then((response) => {
					if (response && response.ok) {
						const copy = response.clone();
						caches.open(CACHE).then((cache) => cache.put("./index.html", copy));
					}
					return response;
				})
				.catch(() => caches.match("./index.html"))
		);
		return;
	}
	event.respondWith(
		caches.match(request).then((cached) => {
			if (cached) return cached;
			return fetch(request).then((response) => {
				if (response && response.ok && response.type === "basic") {
					const copy = response.clone();
					caches.open(CACHE).then((cache) => cache.put(request, copy));
				}
				return response;
			});
		})
	);
});

self.addEventListener("push", (event) => {
	let payload = {};
	if (event.data) {
		try {
			payload = event.data.json();
		} catch (_) {
			payload = { body: event.data.text() };
		}
	}
	if (!payload || typeof payload !== "object") payload = {};
	const title = typeof payload.title === "string" && payload.title ? payload.title : DEFAULT_TITLE;
	const options = {
		body: typeof payload.body === "string" ? payload.body : "",
		icon: "./icon-192.png",
		badge: "./icon-192.png",
	};
	if (typeof payload.tag === "string" && payload.tag) options.tag = payload.tag;
	let route = "";
	if (typeof payload.route === "string") route = payload.route;
	else if (typeof payload.url === "string") route = payload.url;
	if (route) options.data = { route };
	event.waitUntil(self.registration.showNotification(title, options));
});

self.addEventListener("notificationclick", (event) => {
	const data = event.notification.data || {};
	const route = typeof data.route === "string" ? data.route : "";
	event.notification.close();
	event.waitUntil(
		self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((clients) => {
			for (const client of clients) {
				if ("focus" in client) {
					if (typeof client.postMessage === "function") {
						client.postMessage({ type: "goi-push-click", route });
					}
					return client.focus();
				}
			}
			if (self.clients.openWindow) {
				const url = route ? "./?goi_push_route=" + encodeURIComponent(route) : "./";
				return self.clients.openWindow(url);
			}
		})
	);
});

self.addEventListener("pushsubscriptionchange", (event) => {
	const old = event.oldSubscription;
	if (!old || !old.options) return;
	event.waitUntil(
		self.registration.pushManager.subscribe(old.options).then((sub) => {
			const json = typeof sub.toJSON === "function" ? sub.toJSON() : sub;
			return self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((clients) => {
				for (const client of clients) {
					if (typeof client.postMessage === "function") {
						client.postMessage({ type: "goi-push-subscription", subscription: json });
					}
				}
			});
		})
	);
});
`, version, list, title)
}

// writeWebIcons decodes the project's configured icon and writes 192px and
// 512px PNGs, falling back to a simple generated mark when none is available.
func writeWebIcons(projectDir, iconRel, outDir string) ([][]byte, error) {
	var src image.Image
	if iconRel != "" {
		if f, err := os.Open(resolvePath(projectDir, iconRel)); err == nil {
			img, _, decErr := image.Decode(f)
			f.Close()
			if decErr == nil {
				src = img
			}
		}
	}
	if src == nil {
		src = fallbackWebIcon(512)
	}
	var out [][]byte
	for _, size := range []int{192, 512} {
		dst := image.NewNRGBA(image.Rect(0, 0, size, size))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			return nil, err
		}
		name := fmt.Sprintf("icon-%d.png", size)
		if err := os.WriteFile(filepath.Join(outDir, name), buf.Bytes(), 0o644); err != nil {
			return nil, err
		}
		out = append(out, buf.Bytes())
	}
	return out, nil
}

func fallbackWebIcon(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg := color.NRGBA{R: 0x67, G: 0x50, B: 0xA4, A: 0xFF}
	fg := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	cx, cy := float64(size)/2, float64(size)/2
	outer := float64(size) * 0.30
	inner := float64(size) * 0.15
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := dx*dx + dy*dy
			switch {
			case d <= inner*inner:
				img.SetNRGBA(x, y, bg)
			case d <= outer*outer:
				img.SetNRGBA(x, y, fg)
			default:
				img.SetNRGBA(x, y, bg)
			}
		}
	}
	return img
}
