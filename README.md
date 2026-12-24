<p align="center">
  <img src="./goi-logo.svg" alt="goi logo" width="120">
</p>

<h1 align="center">goi</h1>

<p align="center">
  A declarative GUI framework for Go, rendered with WebGPU on Linux, Windows, macOS, Android, iOS and the web.
</p>

<p align="center">
  <a href="https://goi.kaanksc.com"><img src="https://img.shields.io/badge/docs-goi.kaanksc.com-6750A4" alt="Documentation"></a>
  <a href="https://pkg.go.dev/github.com/goi-gui/goi"><img src="https://pkg.go.dev/badge/github.com/goi-gui/goi.svg" alt="Go Reference"></a>
  <a href="https://github.com/goi-gui/goi/actions/workflows/ci.yml"><img src="https://github.com/goi-gui/goi/actions/workflows/ci.yml/badge.svg?branch=master" alt="CI status"></a>
  <a href="https://github.com/goi-gui/goi/releases/latest"><img src="https://img.shields.io/github/v/release/goi-gui/goi" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/goi-gui/goi" alt="MIT license"></a>
</p>

<p align="center">
  <a href="https://goi.kaanksc.com"><b>Documentation</b></a> ·
  <a href="https://github.com/goi-gui/examples">Examples</a> ·
  <a href="https://github.com/goi-gui/goi/releases">Releases</a>
</p>

goi describes a window in `.goi` files: elements, properties, ids, `if`/`else`
and `for … range`. Go supplies the state and the handlers through typed,
named stores. One design runs on Linux (Wayland and X11), Windows, macOS, Android, iOS
and the browser (WebAssembly), drawn with WebGPU and hot-reloaded while you edit.
The component set follows
[Material 3 Expressive](https://m3.material.io/blog/building-with-m3-expressive):
expressive colour, type, shape and motion, with light and dark schemes built
from a seed colour.

## Example

One `.goi` file and a small Go entry point: a rail of categories that becomes a
bottom bar on a phone, a picture column that reflows from a row into a column,
size and colour pickers, and a review card. Three colour swatches rebuild both
schemes from their seed, and `themeTransition: wipe` carries each change in.

| Desktop, 1000 × 1000 | Phone, 500 × 1000 |
| --- | --- |
| <img src="https://raw.githubusercontent.com/goi-gui/examples/main/images/shopping-desktop.gif" alt="shopping on a desktop, dark then light scheme" width="430"> | <img src="https://raw.githubusercontent.com/goi-gui/examples/main/images/shopping-mobile.gif" alt="shopping on a phone, dark then light scheme" width="215"> |

Source and build instructions: [examples/shopping](https://github.com/goi-gui/examples/tree/main/shopping).

## Quick start

```sh
go install github.com/goi-gui/goi/cmd/goi@latest
goi setup
mkdir hello && cd hello
goi init --name hello --id com.example.hello --module example.com/hello
goi run
```

`goi setup` installs the CLI, the language server and the formatter. `goi init`
writes the module, `cmd/main.go`, `goi.yaml` and the design under `assets/`.
`goi run` starts it with hot reload on; `goi serve` does the same for the browser
build; `goi build` embeds a compiled design and native setup code, so release
binaries need neither a parser nor an interpreter at startup. The
[CLI guide](https://goi.kaanksc.com/guide/cli/) covers the flags, build tags and
project layout.

## A design file

```goi
// assets/ui/Main.goi

store App {
	onSayHello func()
}

Window {
	title: "Hello"

	Column {
		padding: 24
		gap:     12

		Text {
			text: "Hello, goi"
			role: headlineMedium
		}

		Button {
			label:   "Say hello"
			onClick: store.App.onSayHello
		}
	}
}
```

Go supplies `onSayHello` with `w.Store("App").SetHandler` and finds the elements
it needs by id. Hot reload updates the open window as the file changes; the
[language guide](https://goi.kaanksc.com/syntax/) covers the rest.

## What you get

- **Declarative designs.** Elements, properties, ids, `if`/`else`,
  `for … range`, imports and fragments, with diagnostics at `file:line:col`.
  Any value can follow the window width, store data or hover/press/focus and
  control state, and those modifiers nest. Supported `setup { … }` blocks and
  inline Go handlers compile into native Go packages for release builds;
  development runs use the interpreter.
- **Go state and events.** Named stores with typed fields and handlers,
  `w.Store`, `Store.SetData`, `Store.SetHandler`, `Store.Get[T]`, `Prop[T]`,
  `Event[E]` and `ByID[T]`; state survives hot reload. Events also have typed Go
  subscriptions.
- **Material 3 Expressive.** The M3 component set, charts and data displays,
  light and dark schemes, seed themes, the M3 type scale, Material Symbols and
  automatic readable foreground contrast when a colour is left unset.
- **Layout and media.** Flex layout, responsive breakpoints, scrolling and
  snapping, shaped and bidirectional text, PNG, JPEG, WebP, JPEG XL, GIF/APNG
  and SVG, HDR images, plus Markdown and Mermaid behind their feature tags.
- **Native shell and platform APIs.** Custom window chrome, file dialogs,
  notifications, tray and menus, secure credential storage, camera, sensors,
  location, background jobs, push and desktop updates, and an ANSI terminal
  component that takes a tty from Go. The WebGPU renderer uses Vulkan,
  Direct3D 12, Metal or browser WebGPU; desktop and browser builds stay cgo-free
  with no GPU SDK.
- **Accessibility and localisation.** Semantic roles, names and states from
  every control, `ui.AccessibilityTree`, screen-reader announcements,
  high-contrast and reduced-motion themes, keyboard focus and JSON translation
  catalogues.
- **Tooling.** `goipls` adds diagnostics, completion, hover docs, an outline and
  formatting on save; `goifmt` formats from the CLI; `goicheck -layout` catches
  collapsed nodes. In a development build (`goi run`), press `Ctrl+Shift+I` on
  Windows/Linux or `Cmd+Shift+I` on macOS to toggle the visual inspector
  overlay; release builds omit the shortcut. The
  [Zed extension](https://github.com/goi-gui/zed-goi) and the
  [VS Code extension](https://marketplace.visualstudio.com/items?itemName=ksckaan1.goi)
  wire the language server into the editor.
- **Packaging.** `goi pack` writes a Linux AppImage, macOS `.app`, Windows
  installer or Android APK/AAB with the `goi.yaml` identity and icon and the
  SDL3 runtime bundled, or an iOS Simulator `.app` / device `.ipa`; `goi install`
  builds and installs for the current user (or a phone with `-d`), and `goi
  uninstall` removes it; `goi doctor`
  reports the packagers a machine still needs. `goi build --os js --arch wasm`
  produces the browser target. `goi run -d ios` builds, installs and runs on the
  iOS Simulator with the same hot reload as the desktop targets.

## Requirements

Go 1.27.3 or newer. Desktop and browser builds are **cgo-free**: purego loads
SDL3 at run time, so there is no C toolchain, SDL development package or
`pkg-config` to install. Linux, Windows and macOS need the SDL3 runtime library;
the browser target needs a WebGPU-capable browser. Android development and
packaging use the Android SDK, NDK, Gradle and a JDK; the generated package
bundles SDL3.

iOS builds use **Xcode** on macOS: the Go side is compiled as a c-archive with
cgo (Go's iOS port requires it), the generated `ios/` Xcode project links an
embedded `SDL3.framework`, and Xcode's iOS SDK builds the app. Install Xcode,
select it with `xcode-select`, install the iOS platform/runtime and Xcode's
Metal toolchain (`xcodebuild -downloadComponent MetalToolchain`). No physical
device is needed for the default Simulator target:

```sh
goi run -d ios      # build, install and hot reload on the iOS Simulator
goi pack --os ios   # write dist/ios-arm64/<name>.app for the Simulator
```

A physical-device run or `.ipa` additionally needs an Apple Developer team
(`ios.team` in `goi.yaml`) and a connected, trusted iPhone. Push notifications
use APNs (`ios.push: true`) and cannot receive a device token on the Simulator;
local notifications and `simctl`-injected payloads still work there. `goi
doctor` reports Xcode, the iOS SDK, available simulators, cached
`SDL3.framework` builds and signing identities. iOS has no home-screen widget
equivalent to Android's; Dynamic Shortcuts use `UIApplicationShortcutItem`, and
a share target would be a separate Share Extension target. The supported
library build and desktop commands remain cgo-free:

```sh
CGO_ENABLED=0 go build -tags "nofakecgo all" ./...
```

Optional features (`emoji`, `svg`, `markdown`, `code`, `mermaid`, `net`,
`terminal`, `webview`, `setup`) are opt-in; `all` enables every one.
`setup` adds the development interpreter used by `goi run`; supported setup
blocks compile natively into release builds. File dialogs and `Notify` need no
tag. See [Requirements](https://goi.kaanksc.com/guide/requirements/) for each
platform's development and build prerequisites, and
[Building](https://goi.kaanksc.com/guide/build/) for the SDL3 package names per
platform, the tag table and the memory knobs.

## Built with

goi is small because these libraries do the heavy lifting. Thank you to their
authors and maintainers, and to everyone who reports a bug or sends a patch
upstream:

| Library | Used for |
| --- | --- |
| [gogpu/wgpu](https://github.com/gogpu/wgpu), [gogpu/gputypes](https://github.com/gogpu/gputypes) | WebGPU rendering and GPU types |
| [Zyko0/go-sdl3](https://github.com/Zyko0/go-sdl3), [ebitengine/purego](https://github.com/ebitengine/purego) | SDL3 window, input and platform bindings without cgo |
| [go-text/typesetting](https://github.com/go-text/typesetting) | Shaping and laying out bidirectional text |
| [golang.org/x/text](https://pkg.go.dev/golang.org/x/text), [golang.org/x/image](https://pkg.go.dev/golang.org/x/image) | Unicode data, font parsing and image formats |
| [srwiley/oksvg](https://github.com/srwiley/oksvg), [srwiley/rasterx](https://github.com/srwiley/rasterx) | SVG parsing and rasterisation |
| [yuin/goldmark](https://github.com/yuin/goldmark) | Markdown documents |
| [alecthomas/chroma](https://github.com/alecthomas/chroma) | Code block highlighting |
| [Broderick-Westrope/pele-go](https://github.com/Broderick-Westrope/pele-go), [tetratelabs/wazero](https://github.com/tetratelabs/wazero) | Mermaid diagrams in a WebAssembly runtime |
| [SeriousBug/webp-go-pure](https://github.com/SeriousBug/webp-go-pure), [gen2brain/jxl](https://github.com/gen2brain/jxl), [kettek/apng](https://github.com/kettek/apng) | WebP, JPEG XL and APNG decoding |
| [ncruces/zenity](https://github.com/ncruces/zenity), [godbus/dbus](https://github.com/godbus/dbus), [gen2brain/beeep](https://github.com/gen2brain/beeep), [zalando/go-keyring](https://github.com/zalando/go-keyring) | Native file dialogs, desktop notifications and credential storage |
| [spf13/cobra](https://github.com/spf13/cobra), [charmbracelet/huh](https://github.com/charmbracelet/huh), [charmbracelet/lipgloss](https://github.com/charmbracelet/lipgloss) | The `goi` command, its prompts and the doctor table |
| [fsnotify/fsnotify](https://github.com/fsnotify/fsnotify) | Hot reload |
| [ksckaan1/logger](https://github.com/ksckaan1/logger) | Structured logging |
| [gopkg.in/yaml.v3](https://pkg.go.dev/gopkg.in/yaml.v3) | Reading `goi.yaml` |
| [traefik/yaegi](https://github.com/traefik/yaegi) | Development-time setup interpreter (release setup is compiled natively) |

## Examples

The [examples repository](https://github.com/goi-gui/examples) has a full
component gallery, the example above, a counter, a map, charts, media, a
table and more. The gallery is the visual reference for every component and the
manual test bed for input.

## Contributing

Open an issue or a pull request. Keep changes focused, match the surrounding
style, and run `make test` and `make vet`.

## License

[MIT](LICENSE) © ksckaan1
