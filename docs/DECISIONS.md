# Decisions

One entry per phase: what was decided, what else was considered, why.

## Phase 0 — tech freeze

**WebGPU bindings: `github.com/gogpu/wgpu` v0.34.5 (pure Go).**

Evaluated:
- `cogentcore/webgpu` — unmaintained, its README points elsewhere. Rejected.
- `go-webgpu/webgpu` — works, but crashes: `wgpu-native` panics with
  `invalid callback` in `wgpuInstanceRequestAdapter`. The callback-passing path
  (goffi callbacks reconstructed from the wrong ABI) is broken in v0.5.5 +
  goffi v0.6.7 on linux/amd64. Reproduced with `RequestAdapter(nil)` alone, so
  it is not our surface code.
- `gogpu/wgpu` — same author's successor: pure Go HAL (Vulkan/Metal/DX12/GLES)
  with WebGPU-shaped API, no `wgpu-native` .so needed, no callback FFI.
  Instances, adapters and device creation are direct calls. Chosen.

Consequence: `wgpu.Init()` does not exist; `CreateInstance(nil)` is enough.

**Linking: `-ldflags=-linkmode=internal` on Linux when any cgo package is
present.** GLFW is cgo, which forces the external linker by default, and the
external linker rejects goffi's `//go:cgo_import_dynamic` relocations
(`unhandled relocation ... SDYNIMPORT`, upstream goffi#72). Internal linking is
the documented workaround. Keep it in the example build commands and later in
`make` targets; the framework itself must not require it once the GLFW package
is separated. Also `CGO_ENABLED=0` + `-tags nofakecgo` is the pure-Go path if it
is ever needed.

**Surface formats: pick a non-sRGB unorm format** (`BGRA8Unorm`, else
`RGBA8Unorm`). sRGB formats darken/mute authored hex colors unless the shader
converts, and a UI toolkit wants raw literal fidelity. Verified visually at 1x
and simulated 2x.

**Surface creation:** Linux uses `CreateSurfaceUnsafe` with an explicit
`SurfaceTargetFromWaylandSurface` / `SurfaceTargetFromXlibWindow` built from
GLFW's native handles. Wayland is the default build; X11 is `-tags x11`. Do not
rely on `CreateSurface`'s environment sniffing — it guesses from `XDG_SESSION_TYPE`.

**HiDPI:** framebuffer size drives the surface, `GetContentScale` compensates.
The whole layout is in logical pixels; the viewport uniform carries the scale so
the fragment shader can widen AA by `0.5/scale`.

**Rendering approach:** instanced quads (6 vertices, one instance per rect) with
an SDF fragment shader doing per-corner radii, borders and AA. One draw call per
batch. This is what the display list will feed.

**Known issues / unverified:**
- darwin/arm64 and windows/amd64 were not built here (no machine). The pure-Go
  HAL supports them per its CI, but treat as unverified until someone builds.
- Wayland surface must be created *after* the window is shown; creating it on a
  hidden window yields a nil `wl_surface` under GLFW.
- `wgpu-native`-style `SurfaceTexture.Release` does not exist; the surface owns
  it (nothing to release per frame).

## Design decisions locked before Phase 1

- **Single source of truth for validation output:** semantic validation returns
  diagnostics only. There is no second "validated AST" type; instantiation reads
  the syntax AST and asks the schema for default values.
- **Hot reload keeps app state in the app, not the framework.** `Bind` re-runs
  after every reload, so app state must be declared outside it. The framework
  only carries widget-internal state (focus, TextInput value/caret, scroll
  offset) and Go-set property values whose `.goi` literal did not change.
- **Widgets in v1:** Text, Button, TextInput. `Image` is still deferred.
  (Superseded: the whole component set and `Image` exist now; this records what
  the first milestone shipped.)
- **`opacity` deferred** — it needs offscreen layers to be correct.
- **Numbers are `float64`**, colors are `uint32` (0xRRGGBBAA).
- **`visible: false`** removes the node from layout and hit-testing entirely.

## Phase 1–3 — parser, schema, tree

- **No newline tokens.** The parser distinguishes `name: value` from
  `Name { ... }` with two-token lookahead. Fewer token kinds, and one-line
  elements work.
- **Validation returns diagnostics only**, plus a map of element → id. No
  "validated AST": instantiation reads the syntax AST and asks the schema for
  defaults, so there is one model, not two.
- **`Prop[T comparable]`** so `Set` can skip no-ops; numbers are all `float64`,
  colors are `uint32` (0xRRGGBBAA).
- **Per-node concrete fields, not a `map[string]any`.** A `[]NamedProp` table
  (name, dirty kind, boxed getter, literal setter, CopyFrom) is built once and
  only when something asks for it — that is what hot reload and the builder use.
- **`ui.Window` is a handle, not a node**; the root node is `ui.WindowNode`. The
  handle is what `Bind` receives, so `ByID` takes the handle and the node type is
  a separate generic parameter.
- **`Container` is shared** by Column/Row/Stack, with thin named types so
  `ByID[*ui.Column]` is type-checked.

## Phase 4 — layout

- **Own flexbox-lite.** No cgo Yoga, no dependency. Padding and border are
  applied once per node in `children()`, which fixed a class of double-inset bugs.
- **Auto-sized containers measure their children**; only `Window` fills its
  parent. Everything else with no declared size is "hug content".
- **A child of the root fills the client area** when it declares no size, which
  is what makes `flex: 1` on a top-level Column behave as expected.
- Layout is pure and takes a `Measurer`; tests use `FakeMeasurer`, the app passes
  a real one backed by the text library.

## Phase 5–8 — paint, render, text

- **One rectangle pipeline, one text pipeline, one draw call each.** Fills are
  instanced quads with an SDF fragment shader (per-corner radius, border, AA
  widened by `0.5/scale`). Text is textured quads over one `R8Unorm` atlas.
- **Colors are converted to 0..1 floats at upload time.** (A first cut passed
  0..255 floats and every fill rendered white — worth remembering.)
- **Non-sRGB surface format**, so authored hex colors are exact.
- **Grayscale atlas, not SDF.** Rasterizer is a small scanline fill with 4x
  vertical supersampling.
- **The glyph atlas never drops a glyph.** It starts at 2048². When the shelves
  run out it compacts to the current frame's working set (a per-frame stamp
  decides what is live), and if that set alone does not fit it grows, up to
  4096², telling the renderer to recreate the texture and rebuild its bind
  group. A frame therefore runs in two passes: `prepare` shapes every text op
  and resolves slots, then `emit` appends the quads in display-list order. That
  ordering is what makes a rebuild safe — nothing already emitted can point at a
  moved glyph. The image atlas follows the same rule (2048², grows to 4096²,
  downscale only at the cap).
- **Clipping is recorded per op and applied in the shader.** Each instance
  carries its clip rectangle and the fragment shader discards outside it (see
  the later note that replaced a batched `SetScissorRect` attempt).
- **Text is measured by the real shaper** in the app and by `FakeMeasurer` in
  layout tests, so layout tests stay headless and font-free.

## Phase 6–7 — input and dirty rendering

- The loop is: poll, frame, then block in `WaitEvents` only when nothing is
  pending. That is what keeps an idle window at ~0% CPU (measured 0 frames while
  idle).
- Hit-testing walks children last-first with the inherited clip rect, and press
  and release must land on the same node.
- Layout dirt propagates to ancestors; a layout-dirty frame repaints everything.

## Phase 9 — widgets

- **Text, Button, TextInput only in v1.** Checkbox, Scroll and Image are
  deferred; the schema and paint layer are ready for them.
- `TextInput` caret arithmetic is byte-based on rune boundaries, so Turkish
  characters do not split and shift the caret correctly.
- Text editing (insert, backspace, delete, arrows, home/end, Enter) is
  implemented; selection, clipboard and IME commits were added later (see the
  text-field notes near the end of this file).
- `hoverBackground` is a property; the input layer only sets the hover flag.

## Phase 10 — hot reload

- The watcher watches the **directory**, not the file, so editors that save by
  rename keep working. 80ms debounce.
- Parsing and validation run on the watcher goroutine; only the swap is posted.
- On errors the last good tree stays and `App.OnError` (or stderr) gets a
  `file:line:col` diagnostic.
- **`Bind` runs again after every reload**; app state lives outside it. The
  framework carries by id: focus, `TextInput` text and caret, and every property
  Go wrote whose `.goi` literal did not change. This is covered by
  `TestCounterSurvivesReload`.

## Phase 11 — docs and CI

- CI is a native build matrix (ubuntu/macos/windows), not a cross-compile check:
  GLFW is cgo, so "compiles for" is not "works on".
- Known unverified: no macOS or Windows machine was available while building
  this, so those two are exercised only by CI.

## Phase 11 — post-review fixes

- **Clipping moved into the fragment shader, not the scissor.** The first attempt
  batched ops by clip and used `SetScissorRect` with `FirstInstance`, which
  requires the `IndirectFirstInstance` feature and failed validation on Vulkan.
  Each instance now carries its clip rectangle and the shader discards fragments
  outside it: one draw call per pipeline, no per-run state, same visual result.
  A WGSL `any(vec < vec)` comparison also failed in naga's SPIR-V backend, so the
  test is written as four scalar comparisons. Both are worth remembering.
- **Colors are uploaded as 0..1 floats.** An earlier version passed 0..255 and
  every fill drew white; `rgba()` divides by 255 in one place.

## Phase 12 — Material 3 components

- **Components are core elements, not a package.** The 40 component kinds are
  built-in .goi elements (`Button`, `Chip`, `Dialog`, …) so a file needs no
  imports and `ByID` stays type-checked (`*ui.Button`). `internal/componentdef`
  is the single list of kinds and their property subsets; `schema` validates
  against it and `tree` builds prop tables from it, so they cannot drift.
  `internal/schema/components_test.go` writes every kind into a file and fails if
  one does not validate.
- **One shared `Component` state, per-kind props.** All components embed
  `tree.Component` (label, icon, variant, checked, value, events, interaction
  state). Each kind exposes only its own subset through `propsFor`, keeping the
  "unknown property" diagnostics honest.
- **Bundled Roboto 400/500/700 and Material Symbols Outlined, not system fonts.**
  M3's metrics and icon names depend on them. Both are fetched from the Google
  Fonts CDN as `woff` (which go-text parses) and embedded; Roboto covers all
  Turkish glyphs, Material Symbols is looked up by ligature (`home`, `add`, …),
  so no icon-name table is needed. Atlas keys now include the font tag, because
  three Roboto weights and the icon font share one atlas.
- **Theme tokens live in `internal/m3`.** Baseline light and dark schemes, the
  full type scale, the shape scale and elevation constants. Every painter reads
  those, so a window's `theme: dark` swaps the whole scheme. Custom/dynamic
  palettes are not exposed.
- **Display list grew `Shadow`, `Circle` and `Arc`.** The shader kind now
  distinguishes filled circle, ring/arc and shadow, instead of treating every
  non-rect as a ring. Shadows grow the quad by the blur radius and evaluate the
  SDF against the original shape, so the falloff reaches zero at the quad edge
  and the shape drawn on top hides the solid middle.
- **Container components reuse the Row/Column layout.** `ButtonGroup`, `Toolbar`,
  `Carousel`, `Tabs`, `NavigationBar` run their children horizontally;
  `NavigationRail` and `NavigationDrawer` vertically; `Tabs` and `NavigationBar`
  split the width equally. This kept the layout engine at one algorithm instead
  of a second widget layout system. `internal/layout` decides horizontal flow
  from the kind, and intrinsic size sums children for a row and maximises for a
  column.
- **Text gets an M3 role.** `Text.role` selects a type-scale step; `fontSize` and
  `weight` still override it, so existing files keep working. Buttons and other
  components measure their labels with the same style they paint.
- **Vertical centering uses font metrics, not a guessed baseline.** A line box is
  centred when its baseline sits at `box centre + (ascent - descent) / 2`; for
  the bundled fonts that is 0.342em for Roboto and 0.5em for Material Symbols.
  Every label and icon goes through `textIn`/`iconIn`, so the same rule applies
  to buttons, fields, list items, tabs and pickers. Icons are glyphs of an icon
  font, so their ink lands in the same centred line box as text.
- **A navigation destination's arrangement comes from its parent kind, not its
  width.** Bar and rail items stack the icon over the label; drawer items put
  them in a row. Width was a proxy that broke as soon as a bar was wide enough
  for its equal-width items to look like a drawer.
- **A border is its own anti-aliased band.** The fill and the border are
  disjoint coverages blended in premultiplied space and converted back to
  straight alpha, so the shared edge is not darkened twice. The band uses its
  own signed distance (`abs(d + bw/2) - bw/2`) rather than being the leftover of
  the fill coverage: with the leftover, a 1dp border loses half its coverage
  along curves and turns into a dotted line at some radii.
- **Shape edges snap to whole device pixels in the renderer.** A 1dp border on
  a box at `y = 113.2` covers two rows at 90% and 10%, which reads as a broken,
  ragged line, and a 1dp divider turns into a two-row grey smear. `snapRect`
  rounds both edges to the device grid (half a logical pixel at 2x), so a border,
  divider or outline lands on whole rows. Neighbouring boxes snap from their
  absolute edges, so they stay flush.
- **Text rasterizes at device resolution and each glyph snaps to that grid.**
  Covering a fractional box centres a run at a fractional baseline; the linear
  sampler then smears every stem over two columns, and small or light text goes
  grey (measured: darkest pixel 73 instead of 28 on the same label). The face is
  created at `size * scale`, and the pen origin, each glyph's x and the baseline
  are rounded in device pixels, so a glyph covers exactly the texels the atlas
  holds. Advance widths keep the shaper's spacing; each glyph moves by at most
  half a device pixel.
- **Interaction stays in the input layer.** Hover/pressed/focused are plain
  fields on `Component`; painters draw the state layer (8/10/10% of the
  foreground), and `disabled` applies M3's 38%/12% treatment.
- **Scrolling is a common `scroll: true` property, not a Scroll element.** A
  `Row` scrolls horizontally and every other element vertically, so the axis
  follows the container's flow instead of a second `axis` property; the offset
  lives on `NodeBase` (`SetScrollOffset`/`ScrollOffset`) and paint/hit-testing
  shift children by the same amount. The content clips to the content box,
  which is what makes the container look scrollable. The layout does not grow a
  scroll container: it still asks for a bounded main-axis size (`flex: 1` or
  `height`), like Flutter, and a flex child now gives space back when its
  content overflows, so `flex: 1` bounds the page instead of growing to fit it. `ScrollOffset` clamps on read rather than on write,
  so an offset set before a relayout comes back when the content grows again.
  Wheel and drag both scroll the nearest scrollable ancestor of the pointer;
  a drag past 4dp cancels the click it started on.
- **Ripples are driven by the frame clock, not by the painter.** `startRipple`
  records the press point, `tick(dt)` advances a 0.45s life (expand to 60%,
  then fade) on the UI goroutine, and the state layer maps the progress to a
  disc. The disc is clipped to the component's own box, not only to its
  ancestors (the page), and carries `ClipRadius` so it is rounded to the pill or
  card it sits in; without either, the disc spills past the button while it
  expands or shows a square edge at the corners.
  The clock is wall time clamped to 0.1s per frame, so an idle app does not
  burn frames and a stall does not skip the animation.
- **Text selection is a pair of byte offsets on `Component`.** `Caret` is the
  moving end and `SelAnchor` the fixed one (-1 when nothing is selected); both
  snap to rune boundaries, so Turkish characters cannot be split. The painter
  draws the band in the value box, the caret from the same shaped advances, and
  input maps pointer x by measuring prefix widths with the same measurer, so
  clicks land between the glyphs they follow. Click places the caret,
  shift-click and shift+arrows extend, drag extends from the press, double click
  selects a rune class (word, number, punctuation) and triple click selects all.
- **Clipboard goes through the platform, not a framework cache.** Ctrl+C/X/V
  copy, cut and paste the selected range (paste replaces it); the platform layer
  already wraps GLFW's clipboard. Paste flattens newlines to spaces because a
  TextField is one line. Copy with no selection is a no-op, and the interactor
  takes get/put hooks so tests do not touch the real clipboard.
- **IME: commits are supported, composition preview is not.** GLFW on Linux
  delivers only committed text (through the char callback), so the framework
  treats every committed rune as insertion at the caret over the selection;
  dead keys and composed characters therefore arrive as normal text. Preedit,
  the underlined composing run and the candidate window need a native
  text-input bridge (Wayland `zwp_text_input_v3`, XIM on X11) that GLFW does not
  expose; a long value also does not scroll horizontally inside its field yet.
- **Wrap and Grid are layout containers, not new components.** `Wrap` uses the
  existing `spacing` for the gap inside a run and between runs, so there is no
  second knob; `align` places shorter children inside their run (`stretch`
  fills it). `Grid` takes a
  `columns` count (default 2) and makes each cell tight in width like
  `GridView`, while a row is as tall as its tallest child (no fixed aspect
  ratio). Unlike Material components they have no intrinsic width in a Row
  beyond the sum of their cells. Their height depends on the width they actually
  receive, so the layout recomputes it after the cross size is known rather than
  trusting the parent's available width.
- **Positioned is a Stack child, not a layout of its own.** Like Flutter, the
  box anchors to the Stack's content edges (`left`/`top`/`right`/`bottom`, `-1`
  meaning auto), stretches between two opposite edges only when it has no
  declared size, and otherwise hugs its child or follows the Stack's `align` on
  an unanchored axis. It is a real element rather than parent data on the child,
  because `.goi` has no slot for parent-owned attributes; the validator enforces
  that it sits directly in a Stack. Positioned children still contribute their
  anchored extent to a Stack's auto size, unlike Flutter, so a stack made only
  of positioned children does not collapse to zero inside a Column. It does not
  clip, so shadows inside a positioned box paint.
- **Responsive properties are maps, applied by the frame loop.** A property may
  be `{ base: ..., sm: ..., md: ..., lg: ..., xl: ... }` on Tailwind's min-width
  scale (640/768/1024/1280 logical px). The builder records the map and applies
  `base` immediately, so a headless tree and the initial window size are
  sensible; `Tree.ApplyBreakpoints(width)` then picks the largest tier at or
  below the width and marks the node dirty only when the value actually changes.
  `id` stays scalar, maps do not nest, and the node's pre-map value (its
  constructor or schema default) is the fallback when `base` is absent. The file
  owns a responsive property: `Prop.Set` cannot win, because the next frame
  rewrites it. Maps are syntax, not a new property type, so every existing
  element accepts them without schema changes.
- **Expressions are re-evaluated on each layout, not wired as observers.** A
  numeric property may be a reference (`id.prop`), arithmetic (`+ - * /`,
  parentheses) or a percentage. A reference reads the target's property cell,
  so `abc.width / 2` follows a Go `Set` or a resize on the next frame without a
  binding registry or subscription lifetime to manage; a cycle simply fails to
  evaluate and leaves the previous value. Percentages are parsed as their own
  literal and resolved during layout, because the parent's content box is only
  known then; the validator limits them to `width`/`height` and rejects a
  reference to a percentage-valued property, which would depend on a different
  parent. Expressions and responsive maps share one write path: the selected
  value is stored and applied only when it changes, so a breakpoint can switch
  between a number and an expression without leaving both active.
- **Visibility is a common property, not a per-component flag.** `visible` is a
  `Prop[bool]` on `NodeBase`, so every element and Material component accepts
  `visible: false` and breakpoint maps, and Go can call `SetVisible` on any node.
  Layout, paint, hit-testing and scroll extent read the same cell, so a hidden
  component is fully absent rather than merely painted transparent.
- **Only surfaces clip their children, not layout flow.** `NodeBase.ClipsChildren`
  is true for scroll viewports, `Window`, `Stack` and painted components; `Column`,
  `Row`, `Toolbar` and `ButtonGroup` let content spill. Clipping every node to its
  content box cut the shadow of any elevated component in a content-sized row
  and the focus ring at the edge of the column it sat in. A scrolling column
  still clips its viewport, so content that needs shadow room keeps a padding
  (the gallery columns use 16dp).
- **Split button is two segments, not one pill with a divider.** M3 Expressive
  uses a 2dp gap, a 48dp menu segment and different corner radii per segment:
  full at the outer ends and 4dp at the gap. Each segment gets its own fill,
  shadow and state layer; the trailing segment shows `arrow_drop_down`. Hover
  and press only move the state layer, never the radii. Both segments share one
  `Click`, so pressing either runs the same handler.
- **Slider follows the Expressive XS geometry.** The 16dp track is split by a
  6dp gap on each side of the handle, with full radius at the outer ends and 2dp
  at the gap. The handle is a 4x44dp pill that narrows to 2dp while pressed or
  focused, and the inactive end carries the 4dp stop dot. Pointer values map
  across the handle-centre range, not the old 10dp inset.
- **Segmented buttons are one group per contiguous run of siblings.** The
  default is multi-select: each segment toggles, so a second click clears it.
  `variant: single` gives radio behaviour: picking a segment clears the others,
  and the selected segment cannot be cleared by clicking it again. The group
  rounds only the run's outer ends, so a label next to a group does not break
  the shape.
- **Overlays are painted in display-list order, not by pipeline.** Shapes and
  glyphs used to go to two separate pipelines and were drawn shapes-then-text, so
  every label in the window landed on top of a later drawer or dialog. Glyph
  quads now share the shape instance buffer as kind 4 with the atlas bound once,
  which keeps the window at one draw call and makes tree order the paint order.
- **A modal navigation drawer is app state plus three plain elements.** The
  `.goi` file holds a `Positioned` drawer and a scrim `Rectangle` with
  `visible: false`; Go toggles `SetVisible`. Any node now carries `OnClick`, so
  the scrim and the app-bar icon are hit areas without becoming components, and
  `win.OnKey` closes the drawer on Escape even when nothing is focused.
  `NavigationDrawer` itself stays a painted panel: the framework does not own
  open/closed state.
- **SearchBar edits like a TextField.** It shares the field hit-testing, focus,
  caret mapping and selection, but starts its text 52dp in (after the search
  icon) and paints the selection band on the same 20dp line box as the caret.
  The mapping lives once in `fieldTextStart`, so pointer and paint cannot
  disagree. Search has no floating label band, so the caret is vertically
  centred instead of sitting in the value row of a TextField.
- **Text fields scroll their value instead of overflowing.** `Component.TextScroll`
  is the horizontal shift paint computes each frame so the caret stays inside
  the text box; glyphs and the selection band are clipped to that box, and
  `fieldTextStart` subtracts the same shift, so a click maps to the character
  actually under the pointer. Unfocused fields show the start of the value.
  SearchBar uses the same rule with its own 52dp inset.
- **Dragging a selection past the edge auto-scrolls.** While a text selection
  drag is live, `tick` keeps moving the x used for caret mapping at 600dp/s
  when the pointer is outside the field's text box, so text that started
  off-screen can be selected without releasing. Only that mapping x moves, not
  the pointer, so releasing still selects what it points at. The field's own
  text box comes from `fieldTextBox`, shared with the caret mapping.
- **Word editing follows the Linux convention.** Ctrl+Left/Right move the caret
  by word; Ctrl+Backspace and Ctrl+Delete remove one word plus its separator
  per press, and Alt works as the second word-delete modifier. A live selection
  still wins over the modifier, so Ctrl+A then delete behaves like any editor.
- **IME composition is a separate field, not part of the value.** `Component.Preedit`
  and `PreeditCaret` hold text the input method has not committed; paint draws
  it at the caret with an underline, the caret sits inside it, and the
  caret-follow scroll counts its width. It only enters `Text` on commit, so a
  cancelled composition leaves no trace and nothing downstream sees half-chosen
  characters. `DeleteSurrounding` is implemented because an IME corrects text it
  already committed.
- **The IME connection is bound on GLFW's own Wayland display.** `zwp_text_input_v3`
  is a second client on the display GLFW already owns, so there is no extra
  connection or event loop. The caret rectangle is pushed on focus and after
  every edit so the candidate window sits next to the text. `internal/platform/ti3.c`
  is wayland-scanner output with one change: the core `wl_surface`/`wl_seat`
  interface pointers are resolved with `dlsym` at runtime, because Go's internal
  linker cannot resolve those data relocations and this project needs internal
  linking for WebGPU. Other platforms get a no-op.
- **Text wrap is greedy word breaking, shared by layout and paint.** `wrap: true`
  breaks the value at spaces against the element's width (or the parent's when
  no width is declared), and a single word wider than the column is broken
  between runes. `text.WrapLines` is the one implementation: layout asks it for
  the line count to reserve height, paint asks it for the lines to draw, so the
  block never clips its own last line. Runs of spaces collapse to one, which is
  right for UI copy and not for preformatted text.
- **Weights snap to a loaded face.** The library carries Roboto 300, 400, 500,
  700 and 900; `text.NearestWeight` picks the closest for any declared value, and
  both the measurer and the painter call it, so a `weight: 600` measures and
  draws with bold instead of measuring regular and drawing bold.
- **Glyph fill is nonzero winding, not even-odd.** TrueType outlines overlap
  themselves: the stem and crossbar of a "t" are separate contours that cross,
  and a bowl meets its stem. An even-odd fill counts the overlap as a hole, so
  every place two strokes meet showed a white gap. The rasterizer now tracks the
  winding direction of each scanline crossing and fills where the winding is
  nonzero; counters still carve because they are wound the opposite way. Two
  tests cover it: an artificial overlap must be solid, and a rasterized "t" must
  have no transparent pixel enclosed by ink.
- **A design is a set of files loaded from an `io/fs.FS`.** `App.LoadWindow(fsys,
  path)` replaces the old path-only loader: `ui.DirFS` gives hot-reloadable files,
  an `embed.FS` gives a single executable. Expansion happens in `internal/asset`
  *before* the schema, validator and tree builder run, so none of them knows what
  a fragment is — they see one ordinary tree.
- **Imports are structural, props are values.** `import X "./x.goi"` replaces
  `X { ... }` with the fragment's root element, so the fragment owns its layout and
  the instance places it like any child. A prop always has a default or the type's
  zero value, so an instance never has to pass one; `props.name` is replaced
  before validation. (This entry predates the rename: it used `param`/`$name`; see
  the props entry at the end for why the spelling changed.)
- **An instance property is a prop or an override.** Props win by name; every
  other property is written onto the fragment root, replacing its own value
  instead of duplicating it, which is what makes `Sidebar { width: 300 }` work.
- **Fragments may share nothing.** Two instances of one fragment get separate AST
  copies, so ids collide exactly as they would if the markup were written twice,
  and the error names the duplicate. Namespacing by instance id was considered and
  left out: it needs every `ByID` to learn a new path syntax.
- **Only an entry point must be a Window.** `schema.Validate` accepts any root;
  `ValidateEntry` adds the Window rule and rejects an unbound `props.name` (nothing
  can fill it in the file a program opens). A file with props is a fragment, which
  is how `goicheck` reports it.
- **Hot reload watches directories, not the entry file.** A design is several
  files, so any `.goi` write in any directory the design used reloads the whole
  tree; the import graph is recomputed, and the watch set is rebuilt in case a
  reload added a directory.
- **Navigation destinations are a radio group keyed by their own `selected`.**
  `NavigationItem` is now interactive: a click selects it, clears the contiguous
  run of destinations and emits the container's `Select` with the index. Clicking
  the active destination does nothing, so a page cannot reload itself. The
  navigation bar and rail draw their indicator from the destination's flag rather
  than a shared index, so a rail, a bar and a drawer showing the same selection
  stay in sync no matter which one the user touched.
- **The gallery is one design, one page at a time.** Each category is its own
  scrolling column; Go flips `visible` and rewrites the app-bar label. The
  navigation surface follows the M3 size classes: a bottom bar below `sm`, a rail
  from `sm` up, and the app-bar menu opens a modal drawer with the same
  categories. The drawer's hit area is measured from the app bar, not the window,
  because the rail moves the bar's left edge.
- **The page behind the components is the theme surface, not a literal.** The
  renderer's clear colour now comes from the list's theme, so switching the theme
  recolours the whole window without the window painting a full-size fill every
  frame. A `.goi` root that declares `background` still wins, which is why the
  gallery dropped its hard-coded `#FEF7FF`: a fixed light literal cannot follow a
  dark scheme. Content colours follow the same rule, so the positioned example uses
  a `Card` as its plate instead of a lavender `Rectangle`.
- **Keyboard focus is a first-class input path.** `Tab` and `Shift+Tab` walk the
  visible, enabled controls in document order, `Enter`/`Space` press the focused
  one through the same `activate` path as a click, and focus is drawn as a 2dp
  Primary outline offset by 3dp. Text fields still own character focus; landing
  on one with Tab also gives it the caret, so typing works immediately. Focus
  follows a click too, so Enter presses the last-touched control, but the click
  path does not set `FocusRing`: the ring is an M3 keyboard affordance and a
  mouse user does not need to see it. Slider arrow keys are not wired yet.
- **Selectable text is opt-in per node.** `Text { selectable: true }` lets the
  pointer drag a range, paints the M3 selection highlight under the glyphs, and
  Ctrl+C copies it; Escape clears it. Only Ctrl+C and Escape are wired because
  the text is read-only: selection is a reading aid, not a second TextField. The
  highlight maps a line back to byte offsets through the same wrap pass the
  painter uses, so a wrapped paragraph selects per line and copy gets the
  original source range; a drag across lines keeps one range from the anchor to
  the pointer. The anchor is measured with `absoluteRect`, so a scrolled page
  does not shift the selection by its offset. Plain labels stay
  pointer-transparent, so a card's caption does not steal a click from the card.
- **The pointer shape follows the target.** Over a text field or a selectable
  `Text` it is an I-beam, over anything clickable the pointing hand, and the
  arrow everywhere else. GLFW standard cursors are cached by kind and set only
  when the shape changes, so a mouse move costs no cursor churn. A disabled
  field keeps the arrow, since it takes no input.
- **Edge insets are a fallback chain, not four props.** `padding`/`margin` set
  all sides; `paddingLeft` and friends override one edge. An unset side stores
  `-1` and reads the base value, so a declaration can change one edge without
  repeating the other three, and `NodeBase.ContentBox` is the one place that
  turns the pair into a rectangle. Layout, paint, hit-testing and scroll extent
  all go through it now; before, four copies of `padding + border` disagreed the
  moment a side differed. `gap` is a second name for `spacing` on the same cell,
  because both spellings are what people reach for.
- **A drawer slides with `translateX`.** `Positioned.left` reserves `-1` for
  "auto", so it cannot carry a negative slide. `translateX`/`translateY` shift
  the anchored box and exist for enter/exit motion: the gallery's drawer tweens
  the translate from `-width` to 0 on open and back on close, flipping
  visibility only at the ends so a half-open sheet keeps drawing. A second press
  mid-slide continues from the current offset.
- **Themes are registered by name, and `app.dark` is a mood.** `theme` used to be
  an enum of `light`/`dark` and the driver compared the string to pick a scheme.
  Now it is a plain string resolved against `App.themes`: the two baseline
  schemes are always present, `ui.WithTheme(name, t)` adds more, and a name the
  app did not register keeps the window drawing in light and reports through
  `App.OnError` instead of silently ignoring the design. `Tree.SetDark` stores the
  resolved scheme's `Dark` flag, because a custom "midnight" theme is still a
  dark theme for `app.dark`; before the driver resolves one, the tree falls back
  to the old name convention so a bare `tree.BuildSource` test still works.
  `ui.Theme`/`ui.Colors` are aliases and `ui.M3LightTheme()`/`ui.M3DarkTheme()` are
  the public entry points, so the `internal/m3` package stays internal.
- **A theme is defined on the window, after it loads.** `ui.WithTheme` had to run
  before `LoadWindow`, which put the scheme's name in Go and its value in options
  while the design had a third spelling. `Window.DefineTheme` reads the name from
  `Theme.Name`, so registration happens after the window exists (inside `Bind`)
  and redefining the same name replaces the scheme in place. That moves the
  unknown-name check from load time to the first drawn frame: warning at load
  would fire for a scheme the app was about to define. A name that is still
  unknown when the frame draws logs once and falls back to light.
- **A seed palette is CIELCh, not HCT.** `NewThemeFromSeed` needs a full scheme
  from one colour, and CAM16/HCT would be a large amount of code for a result a
  designer tunes anyway. Tones are L*, the seed's hue drives primary, tertiary is
  +60°, and chroma is clamped per palette and lowered until the colour fits sRGB,
  so every role stays in gamut and the text pairs keep their contrast. The fixed
  names `lightFromSeed`/`darkFromSeed` mean a design can select a seed scheme
  without the app passing a string through.
- **One name per enum, one cell per property.** `variant` and `size` were
  spelled twice: the schema validated against `componentdef.EnumValues`, while
  `Component.one` had its own shorter lists, so `Divider { variant: vertical }`
  passed validation and then failed to build. Both now read componentdef, and
  `TestEveryComponentPropHasItsOwnCell` sets each declared property and fails if
  any other property moved with it, which is how a name that fell through to the
  `label` fallback would be caught. `TestComponentDocsExamplesValidate` validates
  the `.goi` example on every component page, so a doc cannot drift from the
  language.
- **A navigation index counts destinations, not children.** A rail can hold a
  header, a spacer and an action of its own (the gallery's theme switch), so
  `Select` reports the position among `NavigationItem`s. Counting raw children
  made the switch shift every page by one.
- **The project is `goi`, and designs are `.goi`.** The module path, the
  command and the file extension all read `goi` (go + gui). The Go package you
  import stays `ui` (`import "github.com/goi-gui/goi/ui"`): it names the
  layer, not the project, and every example in this repo and in the docs uses
  `ui.MustByID`, so renaming the import path would churn every snippet without
  making anything clearer. The design-language pages and the component pages
  use the new extension.
- **Components have one page each.** `docs/components.md` is the grouped index
  and `docs/components/*.md` is one page per element: a `.goi` example, the
  property table and a Go example. It is generated from a script outside the
  repo (the tables mirror `internal/componentdef`), so the check that keeps it
  honest is a compile-only test of every Go snippet, run while writing the
  pages rather than committed. The index is the entry point a reader reaches
  from the README; the syntax reference still owns the language itself.
- **The frame-rate overlay is opt-in.** `app.ShowFPS(true)` draws the paint rate
  in the top-right corner; it is off by default and meant for development, so it
  lives on `App`, not in the `.goi` syntax. Only painted frames count, over a
  500ms window, so the number reports real paint cost rather than event-loop
  wakeups and it reacts while a stutter is still visible. While it is on the app
  keeps painting, because a rate can only be measured from painted frames; that
  cost is why the overlay is off by default. The gallery exposes it as `-fps`.
- **Text advances are memoized per face.** `Face.Shape` is the expensive step
  (HarfBuzz), and a wrapped paragraph measures a growing prefix for every
  candidate break, so a full relayout re-shaped the same prefixes every frame:
  about 27ms per animated frame, which read as a stutter in the Motion demo. The
  advance of a run is now cached on the face (reset past 8k entries to bound
  memory), which brings the same layout to well under a millisecond. Glyph
  drawing still shapes once per text op, so output is unchanged.
- **The rail owns the theme switch, and it is its own surface.** The gallery's
  theme control moved out of the app bar into the bottom of the navigation rail,
  where M3 puts a rail's own actions: a spacer takes the free height and the
  switch sits above the bottom edge. The app bar now has one action (the compact
  drawer). The rail paints `SurfaceContainer` like the bottom bar plus a 1dp
  `OutlineVariant` hairline on its right edge; the container alone is only a few
  units off `Surface`, so the hairline is what makes the rail read as a separate
  surface in both the light and dark schemes. `selectChildren` counts only
  `NavigationItem`s, so the switch below the destinations does not shift the
  selected index.
- **The hamburger is a compact-only affordance.** The top app bar drops the
  leading icon when `icon` is empty, and the title then starts at the 16dp M3
  inset instead of leaving a gap. The gallery expresses that as
  `icon: { base: menu, sm: "" }`, because at sm and up the navigation rail is
  already on screen and a second way into the drawer is noise; the app-bar click
  handler checks `Icon` before opening the drawer.
- **Expressions are values, evaluated every frame.** The old numeric-only
  expression path grew comparisons, `&& || !`, a conditional, string concat and
  two reserved globals (`app.theme`/`app.dark`, `window.width`/`height`). The
  evaluator returns `any` and writes back through the property's literal path, so
  a conditional can pick a role, an enum, a bool or a string. It runs once per
  tick before the frame check and marks a node only when the result changed; the
  alternative, dependency tracking on every `Prop.Set`, needs a graph and a
  generation counter for no visible gain at this tree size. `tonumber`-style
  coercion is deliberately absent: a mismatch leaves the old value, and the
  validator type-checks a bare reference at parse time.
- **A design names colors by role, not by hex.** `background: surfaceContainerHigh`
  stores the role name on the node and a resolver rewrites the cell from the
  current scheme once per tick, so a role follows a theme switch with no per
  component work and no stale paint. Hex still works and wins: a literal is a
  deliberate fixed color, which is what a scrim wants. The role list lives in
  `m3.Colors.Role`, a test reflects over `Colors` so a new field cannot be
  forgotten, and the validator suggests the nearest role on a typo.
- **Theme has two entry points and one owner.** The gallery exposes it as the
  app-bar trailing icon and as a `Switch` on the Layout page; both call one
  function that writes `Window.theme`, so they cannot disagree, and the state
  lives outside `Bind` so a hot reload keeps it.
- **What is intentionally shallow for now:** DatePicker and TimePicker render a
  month grid and a clock dial but do not edit a date; FABMenu renders the FAB and
  leaves its expanded item list to app content; Slider drags but has no keyboard
  handling. Slider arrow keys are still missing.
- **Images are packed, not bound per image.** `Image` decodes once per path in
  the ui layer (which owns the asset fs) and the renderer packs every bitmap into
  one 2048x2048 RGBA atlas with a shelf packer, drawing it as kind 5 in the same
  instance buffer as glyphs. One draw call survives, paint order holds, and
  `cover` crops by UV while `contain` shrinks the quad. The atlas has no
  eviction: past its budget images are halved and then skipped, which is the
  shortcut to revisit before an app shows many large photos.
- **Text is split into bidirectional runs.** The shaper used to force Latin LTR,
  so Arabic and Hebrew drew unjoined and mirrored. A line is now cut with
  `x/text/unicode/bidi`, each run is shaped with its own direction and script
  (from the first strong rune), and a right-to-left paragraph reverses the run
  order. A pure RTL line is one run and fully correct; caret mapping inside RTL
  text still assumes LTR prefixes. Fonts are Roboto + Material Symbols, so CJK or
  Arabic still needs `RegisterFont`; the layout now knows the difference.
- **A hidden template plus `Instantiate` is the list story.** `.goi` has no loops
  by design, and building a row by hand in Go means duplicating the design. A
  template declared `visible: false` is copied per item; ids stay on the copy for
  `Descendant` but are not registered, so copies cannot collide. `Remove` is the
  inverse. Expressions inside a template that reference a sibling by id still
  point at the template's node, which is the documented limit.
- **A reload re-runs Bind, it does not restore app state.** Node state the
  framework owns (text, caret, Go-set properties including the root's theme) is
  carried over by id, and copies made with `Instantiate` are remade when Bind
  runs again; anything else an app holds lives in a closure outside Bind and is
  re-applied there. There is deliberately no second mechanism: a generic state
  snapshot would have to know which properties an app considers state, and Bind
  already runs at exactly the right moment.
- **Motion is a tween list, not a property system.** `App.Tween`/`App.Animate`
  run an eased function on the UI goroutine; they tick before the frame check and
  keep the loop awake only while running. A full animation DSL was not needed:
  the tick loop already existed for ripples, and a tween that writes a `Prop` is
  enough for a page fade or a sheet slide. Page transitions stay out until a
  design asks for one.
- **Scrollbars are drawn, not overlays.** A scrolling node paints the M3 thumb
  last, over its content, 4dp wide with a 32dp minimum and no track. That is also
  what made wheel scrolling verifiable: the offset was always right, the demo had
  no cue. A wheel step also sets a velocity and the offset coasts with
  exponential friction, stopping at an edge or below a threshold, so the loop can
  sleep again. Dragging still does not fling.
- **`goicheck -layout` catches what syntax cannot.** It lays the design out with
  the real font library and reports a visible container with children and no size,
  or a leaf with a surface or label and no area — the class of bug behind a Stack
  that silently collapsed to nothing.
- **Not in v1 still:** full accessibility. IME
  composition now shows as underlined preedit on Wayland; per-clause styling of
  the composition (the protocol's cursor range) is drawn as one run. The previous
  phase notes that say "Checkbox deferred" are superseded: Checkbox,
  RadioButton, Switch and the rest of the component set now exist.
- **`goipls` is the runtime's own parser and schema behind a stdio server.** The
  language server (`cmd/goipls`, features in `internal/lsp`) imports `syntax`,
  `asset` and `schema` instead of re-deriving the vocabulary, so a design that
  draws also type-checks; there is no second list to keep in sync. Validation
  goes through `asset.Load` over an overlay FS: the buffer being edited is
  served from memory, its imports still resolve from disk, and each diagnostic
  keeps the `Src` it was produced with, so a typo in a fragment is published on
  the fragment. The protocol loop is single-threaded, syncs whole documents
  (a design file is small) and converts byte offsets to UTF-16 columns through
  one line index, because a Turkish label or an emoji makes the two disagree.
  Deliberately absent: code actions, rename, formatting and semantic tokens.
  Formatting would need to rewrite a file the parser keeps verbatim, and the
  editor already has the grammar.
- **The icon list is read from the font, not vendored.** Material Symbols stores
  each icon name as a ligature, so `text.IconNames` walks the GSUB table of the
  embedded woff, maps every component glyph back through the cmap and spells the
  name (4300+ of them, ~20 ms once). A checked-in list would drift the moment the
  font is updated and would need a human to re-copy it; the walk keeps
  completion honest by construction. Names are lowercase ASCII, so they insert
  as bare identifiers; the handful that start with a digit (`10k`) get quotes
  because `icon: 10k` would lex as a number followed by a word. The list is
  capped per response (200, `isIncomplete`) so one keystroke does not ship every
  name to the editor.
- **A custom title bar is opt-in per design, and it is just a Row plus a drag
  region.** `Window { titleBar: custom }` hides the platform decorations when
  the window is created; `system` stays the default so existing designs do not
  move. The design draws its own bar with `TitleBar`, which behaves exactly like
  `Row` in layout, paint and scrolling — no second layout path — but answers
  `DragRegion()`. The input layer starts a window drag only when the press is
  not on a clickable node or a text field, so the minimize/maximize/close
  `IconButton`s keep their clicks while the empty bar drags. The OS split is
  plain `app.os` (`runtime.GOOS`), not build tags, so one design file can hold
  both bars and `visible: app.os == "darwin"` picks one at runtime.
- **Window dragging moves the window by the pointer delta.** GLFW has no
  client-side drag request, so `platform.Window` remembers the window position
  and the pointer's screen position at press and calls `SetPos` with the delta on
  every cursor move. Wayland forbids client window positioning (`xdg-shell`
  exposes no request for it), so `StartDrag` returns false there and the press
  falls through to normal input; X11, macOS and Windows work. The controls
  (`Minimize`, `ToggleMaximize`, `Maximized`, `Close`) mirror the platform
  buttons through `Iconify`, `Maximize`/`Restore`, `GetAttrib` and
  `SetShouldClose`, so a design never needs platform code of its own.
- **The window layer is SDL3, not GLFW.** GLFW has no way to ask the compositor
  to move a window: on Wayland `SetWindowPos` is a no-op and `xdg_toplevel` is
  private to GLFW, so a design-drawn title bar could not drag. SDL3 exposes
  `SDL_SetWindowHitTest`, which it turns into `xdg_toplevel_move`/`resize` with
  the implicit-grab serial it already owns, and swallows the press so the drag
  never reaches the app; the same callback gives frameless resize on every
  platform. It also replaces ~1400 lines of our own `zwp_text_input_v3` binding
  (`ti3.c`, `textinput_wayland.go`) with `SDL_EVENT_TEXT_EDITING`, and picks
  Wayland or X11 at runtime, so `-tags x11` is gone.
- **`internal/platform` is the tree's only cgo, and it is deliberately small.**
  SDL3 has a Go binding (`Zyko0/go-sdl3`), but it uses purego's
  `cgo_import_dynamic` loader, which collides with the renderer's goffi FFI
  (`_cgo_init` defined twice with `CGO_ENABLED=0`, `SDYNIMPORT` relocations
  unhandled with cgo + internal linker). A shim over `sdl3` via pkg-config keeps
  the cgo confined to one file, keeps the SDL version the system's, and leaves
  the renderer's FFI path untouched. The event union is flattened to a small C
  struct in `sdl_shim.c`, so Go never mirrors `SDL_Event`'s layout.
- **The window is moved by the compositor, so the drag has no client state.**
  The input layer answers a hit test (`platform.HitTest`) for every pointer
  position: a `TitleBar` region reports drag, the outer 6dp reports a resize
  edge, everything else is a normal press. SDL calls that from its pointer
  handler and keeps the press out of the event queue, which means no
  `pressed` node, no mouse-up pairing, and no delta arithmetic to get lost.
  `titleBar: custom` creates a `WINDOW_BORDERLESS` window, which is what makes
  the design own both the drag region and the resize edges.
- **An expose during an interactive resize must schedule a frame.** SDL defers
  the wayland configure while a resize grab is active: it holds the ack until
  the next frame callback and sends `SDL_EVENT_WINDOW_EXPOSED` only to ask the
  client for a buffer. A client that renders only on its own dirt never commits
  one, so the compositor keeps the old size until the button is released and the
  window appears to jump at the end of the drag. `platform` therefore forwards
  the expose to `Input.Expose`, which sets `needsFrame` without touching the
  tree: the same display list is repainted, that frame completes the ack, and
  the resize follows the pointer.
- **One window, four native surfaces, no build tags.** `platform.SurfaceHandles`
  asks SDL which video driver it got and returns the handle pair the renderer
  needs: `wl_display`/`wl_surface`, X11 `Display*`/`Window`, Win32
  `HINSTANCE`/`HWND` or a `CAMetalLayer`. `render.NewGPU` then picks
  `SurfaceTargetFromWaylandSurface`, `FromXlibWindow`, `FromWindowsHWND` or
  `FromMetalLayer`. The alternative — build tags per platform — would mean four
  copies of the driver loop and a binary that cannot be cross-compiled at all;
  everything above `platform` is pure Go, so only this one package needs a
  compiler. The Metal view is created once and destroyed before its window,
  because SDL attaches it to the window and does not own its lifetime.
- **A Wayland session gets SDL's Wayland driver, not its XWayland fallback.**
  SDL 3.4 keeps the Wayland driver only when the compositor offers `fifo-v1`;
  without it (niri does not) it prefers X11 and connects through XWayland. There
  the window is redrawn by the X server between buffers, so an interactive
  resize shows the window black for a frame at a time and only settles when the
  drag ends; a borderless window also loses its hit-test resize and move edges,
  because XWayland has no client-side drag. `platform.Init` therefore sets
  `SDL_HINT_VIDEO_DRIVER=wayland` before `SDL_Init` when `WAYLAND_DISPLAY` is
  set, as SDL's own fallback message suggests. An explicit `SDL_VIDEODRIVER`
  still wins. The frame pacing the hint trades away is what the renderer's FIFO
  present already gives, so nothing is lost.
- **The language server completes the reserved globals too.** `app.os` was
  added to the expression layer with the custom title bar, and discovering a
  global by reading the docs is not the same as getting it from the editor. The
  set is closed and tiny (`app.theme`, `app.dark`, `app.os`, `window.width`,
  `window.height`), so `globalItems` lists it directly rather than deriving it
  from the validator: the validator knows how to reject an unknown name, not
  what it means. Everything else in the server already came from the shared
  schema, which is why `TitleBar` and `Window.titleBar` needed no new code —
  only a test to prove they reached the editor, since the stale installed binary
  was the real reason Zed flagged them.
- **A chip's label box is its padding minus its icons, and selecting one is a
  layout change.** The width said 32 + 18 for a leading icon, but the paint path
  only reserved 8dp for that icon and then asked for a label box that subtracted
  a further 8dp on the trailing side, so a selected or icon-bearing chip gave the
  text less room than it needs and the run spilled past the pill. Both sides now
  agree on the same numbers (16dp clear, or 8 + 18 + 8 with an icon) and the
  `selected` property is `DirtyLayout` because it swaps the leading icon for a
  check, which changes the width to a size that was never laid out.
- **A switch toggle is animated by the ui layer, not by a property.** Adding a
  numeric "position" property would put a frame-rate concern into the design
  language, so `Component` carries `TogglePos`/`TogglePosed` as UI state next to
  the hover and ripple fields; `ui`'s per-frame tick advances it and paint reads
  it. The motion eases toward the target every tick instead of running from a
  start time (`switchTau` 45 ms, about 150 ms to settle at 60 Hz), so flipping
  the switch again mid-travel reverses it rather than restarting, and the handle
  snaps onto the exact end state so an idle window stops asking for frames. The
  first tick adopts the design's `checked` as the settled position, so a page
  load or a hot reload does not slide every switch on. Paint falls back to
  reading `checked` directly when `TogglePosed` is false, which keeps the
  headless paint tests (and anything that builds a tree without `ui`) drawing the
  end state.
- **A remote image is fetched off the UI goroutine and painted before it
  arrives.** Blocking the tree build on the network would freeze the window on a
  slow host — the very case the feature is for. So `loadImages` reads local files
  as before but only marks a remote `src` as loading and starts a request keyed
  by URL; the node lays out at its declared size and paints a faint breathing
  wash (`Image.Phase`, advanced by the frame tick like the ripple). The request
  is capped (32 MiB, 20 s) and the decode runs on the fetch goroutine, with the
  result posted back; the arriving bitmap is matched to nodes by `src` on the
  current tree, so a fetch that outlives a hot reload still lands. Loading state
  and phase live on the node as UI state, not as properties, for the same reason
  the switch handle does: the design language stays free of frame-rate concerns.
- **The theme's type scale is a package-level value, not something `Light()`
  rebuilds.** `RoleStyle` is called for every text measurement, and it used to
read the scale off a freshly allocated `Theme`; on the gallery page that was
  ~21 MB of garbage per relayout and 620 allocations per frame. The scale does
  not vary between light and dark, so `typeScale` is one value and both schemes
  point at it.
- **`layout.Engine` keeps one scratch `m3.ComponentView`.** The view exists to
  keep `m3` free of a `tree` import, so it cannot be replaced by reading the
  component directly; filling it in place instead of allocating one per call
  removed the other 75% of the layout garbage. The rule is that the pointer is
  only valid until the next `componentOf`, which the four call sites already
  satisfy because they use it for one `MetricsFor` call.
- **`Tree.Walk` exists because `Tree.All` allocates.** A hover update, the switch
  tick and the image-load tick all scan the whole tree, and doing that with a
  fresh slice every pointer move or frame is pure garbage. `All` stays for tests
  and one-off work; anything on the frame path uses `Walk`.
- **`text.Library` remembers its last face lookup.** A page uses a handful of
  sizes and asks for each hundreds of times per layout, so one cached key in
  front of the map lookup removes most of the lock-and-hash cost of measuring.
- **Shaping is cached per face and string.** Every repaint walks the display list
  and calls `Shape` for each text run, and a short line costs ~20 µs to shape;
  a page with a few dozen runs therefore paid a millisecond per repaint just to
  re-shape strings that had not changed. `Face.shaped` keeps the whole `shaping.Output`
  (glyphs included) for up to 512 distinct runs per face, dropping the map when
  it fills. The outputs are read-only to every caller — `shapeOp` reads `Advance`
  and the glyph slice — so the cache is safe to share. A distinct run is still
  ~30 µs, which is why the map is per face (size and weight) rather than global:
  the key is the string alone.
- **Layout memoizes per pass, and the pass boundary is the only invalidation.**
  A parent asks a child for its natural size while measuring itself and again
  while placing it, and each ask recursed into the whole subtree, so a deep tree
  was measured once per level; a component's metrics were recomputed for the same
  reason. `Engine.memo`, `Engine.metrics` are cleared at the top of every
  `Layout`, which is where a property change lands, so nothing stale survives.
  Only subtrees are cached: a leaf is cheaper to measure than to look up, and a
  wide row of 10k children made the map lookup a net loss. `TestPassCacheIsPerPass`
  grows and shrinks a text and a chip across two calls to prove the boundary.
- **`containerOf` returns a shared zero `Container` for nodes that have none.**
  It used to allocate one per call, which happened for every component in the
  tree. Nothing writes through it; `Spacing.Get()` on the zero cell is 0 and
  `Align.Get()` is "", which is exactly what a non-container should answer.
- **`text.Library` keeps a four-slot direct-mapped face cache.** The single
  "last face" slot missed almost every time because a page alternates between
  sizes (11, 12, 14, 16, 22), so the map hash and the lock were paid per
  measurement. Four slots keyed by the size absorb that pattern.
- **A FAB menu is laid out by the layout pass, not by the painter.** It was
  drawn as a single 56dp box with its actions placed at the parent's origin,
  which is why `expanded` did nothing visible. Now a closed menu is just the FAB
  and its actions get zero bounds (so neither paint nor hit testing sees them),
  and an open one is the FAB at the bottom with the actions stacked above it,
  right-aligned, the last declared action nearest the FAB. `expanded` inherited
  `DirtyLayout` from the component definition, so the switch already relaid out.
- **A node with no area draws nothing of its own.** A collapsed FAB menu left its
  action glyphs on the parent's origin: the icon of a zero-size node was still
  emitted at that point. `walk` and `walkOffset` now skip a node's own visuals
  when its box has no width or height, while still walking its children, so a
  zero-size Stack can keep holding anchored content.
- **A floating Toolbar hugs its actions.** `isContainer` made every container
  stretch on the cross axis, and a Toolbar was in that list, so a pill meant to
  wrap five icon buttons spanned the whole page. It no longer stretches; a design
  that wants a full-width bar can set `width: 100%` or put it in a Row.
- **The viewport uniform is only written when it changes.** It was uploaded every
  frame, and wgpu's Vulkan backend drains the queue (`waitForGPU`) on every
  `Queue.WriteBuffer`. That drain was invisible in the median but showed up as
  3–21 ms spikes whenever it landed near the end of a frame, which is what made
  the FPS counter dip to ~50. `GPU.uniformWritten` now guards the write. The
  remaining per-frame instance upload drains the same way and is an upstream
  limitation; measured at ~0.5% dropped frames on the gallery, so it stays.
- **Vsync can be turned off, and `MaxFPS` caps what that exposes.** The paint
  rate was pinned to the panel: Fifo present mode blocks in `acquire`, so a
  60 Hz display always reads 60 and the overlay could not show headroom. With
  `VSync(false)` the surface switches to mailbox and a frame is presented as
  soon as it is ready (measured: ~1500 fps on the gallery, same panel), which is
  useful for benchmarking and useless for a shipped app. `MaxFPS(120)` is the
  companion: the loop sleeps to an absolute deadline, one period per frame, so a
  late frame is not made up by a burst. `presentModeFor` rejects an unsupported
  mode, so a surface without mailbox falls back to Fifo and reports the error;
  the default stays vsync-on, and idle apps still block in `WaitEvents`.
- **The pickers draw their cells themselves, and input reads the same
  geometry back.** A month grid and a clock dial have no nodes per cell, so
  `paint.DateLayoutOf`/`TimeLayoutOf` are pure functions of the box and the
  input layer calls them to map a click; the painter and the hit test cannot
  drift. The value is the component's `text` (`YYYY-MM-DD`, `HH:MM`) and a pick
  emits `Submit`, so an app stores the result without a new event type. The
  month arrows move `PickerMonth` and leave the value alone, and the time dial
  hands over from hours to minutes after the first click, which is how M3 asks
  for it. Before this the pickers were fixed pictures: a click did nothing and
  the date was hard-coded to the 12th.
- **The time picker is 24-hour, with two rings.** A 12-hour dial cannot express
  13-23, and the value format was already `HH:MM`. The outer ring is 1-12 and
  the inner one 13-00, so a click's distance from the centre picks the half of
  the day and its angle picks the hour; `DialInner` decides which ring gets the
  filled circle. Midnight lives on the inner ring (00, at the top), which is why
  the test pins `00:30` there.
- **`Code` is a tokenizer, not a parser.** A block needs to read as code without
  a language server: line and block comments, quoted strings, numbers and a
  keyword set per language are enough, and every byte of the source is covered
  by exactly one span so no run is dropped. Lines break only on `\n` because a
  code block that reflows is unreadable; a long line is clipped. Tabs expand to
  four spaces here rather than in the font, since a tab has no advance.
- **`TextArea` wraps with its own `text.WrapEdit`, not the label `WrapRanges`.**
  A label may collapse whitespace and drop offsets; a caret cannot, so the edit
  wrapper keeps every byte and gives exact ranges. It is a separate exported
  function for that reason, and paint and input both call it. Enter inserts a
  newline in a TextArea and still submits in a TextField, which is the split
  users expect from every toolkit.
- **Selectable text and fields share the click-count logic, separately.** A
  double click selects the word and a triple click the paragraph between
  newlines; after a multi-click the drag is disabled, so the selection does not
  collapse the moment the pointer moves. That is the desktop convention, and it
  lives in `pressTextNode` because a static Text is not a field.
- **A row's intrinsic width includes its children's margins.** Placement already
  laid a child out inside its margins, so a Toolbar measured without them came
  out 52dp narrower than what it drew and the last action hung past the pill. A
  Toolbar also gained 12dp of content inset, since its 40dp actions were touching
  a 64dp rounded box.
- **`m3.ComponentView` carries `Spacing` and `Align`.** A component keeps them in
  its own cells while `Container` keeps separate ones, so the layout engine was
  reading 0 spacing and "start" alignment for every Toolbar, List and Drawer.
- **Code highlighting is Chroma's, not ours.** The hand-written tokenizer only
  knew six languages and only the ones someone remembered to add. Chroma ships
  ~300 lexers behind a stable `Tokenise` API, and this package only maps its
  token types onto the theme's six color roles. Cost: `go build` grows by about
  4MB, because the lexer registry embeds every grammar; that is the price of
  "any language works" and it is paid once per binary. `internal/highlight` is a
  new leaf package so `paint` never sees a Chroma type.
- **A Code block's selection indexes the drawn text, tabs expanded.** The font
  gives a tab no advance, so the block draws tabs as four spaces; the selection
  and the copy button use that same string, which makes "what you see is what
  you copy" true. `Code.Spans()` caches the lexer run and re-runs only when the
  text or the language changes, because a still block is repainted every frame.
- **Selection helpers take a `tree.Node`, not a `*tree.Text`.** Code needed the
  same drag, double-click-word and Ctrl+C path as selectable prose, and the
  alternative was a second copy of the geometry. `selectableAt`, `selText`,
  `selRange`, `selIndexAt` are the seam; a new selectable kind only adds a case.
- **ClipRRect clips by rounding the ops its subtree emitted.** The clip rect was
  already narrowed by `ClipsChildren`; the corner radius is applied to the ops in
  the subtree's range rather than threading a second rectangle through every
  painter. A nested ClipRRect has already rounded its own range to its own
  radius, so the outer pass overwrites it with the outer radius — which is what
  a real clip stack would produce, since the outer cut is the smaller one.
- **A wheel notch scrolls one step; only a touchpad coasts.** `Scroll` used to
  start a fling for every wheel event, so one click of the wheel travelled 48px
  and then coasted: with the old 8000px/s cap and a friction of 6 that is another
  1300px, which is why scrolling felt like it ran away. A touchpad and a notched
  wheel are told apart by the delta itself (libinput reports a notch as a whole
  step and a touchpad as a fraction of one), the coast is capped at
  `flingMaxSpeed/flingFriction` ≈ 430px, and a notch cancels a coast in progress.
  `TestWheelNotchDoesNotFling`, `TestWheelSpinStaysLinear` and
  `TestTouchpadFlingIsCapped` pin all three.
- **A rounded clip follows the box, not the visible intersection.** The ops a
  `ClipRRect` covers carry `ClipBox`, the box the component declared, next to
  `Clip`, the intersection of every clip above it. Rounding `Clip` put a corner
  wherever the viewport happened to cut the card: a `ClipRRect` scrolled half out
  of its page still drew rounded top corners at the cut. The shader rounds
  `ClipBox` and lets the hard clip cut the rest, so the only rounded corners are
  the ones the component actually has. `TestClipRRectRoundsItsOwnBoxWhenScrolled`
  pins it.
- **The clip radius travels in `misc.z`, because `misc.y` is a UV.** Glyph and
  bitmap instances store their atlas far corner in `misc.xy`, so reading the
  radius from `misc.y` rounded every clipped glyph and bitmap by a sub-pixel
  fraction of the atlas — harmless-looking, but it meant an image inside a
  `ClipRRect` was clipped square. Shapes, glyphs and `image.go` now put the clip
  radius in `misc.z`.
- **`language` gets its own completion list.** It is a plain string in the schema
  (an unknown lexer must still draw), so the editor had no values at all for it.
  The list comes from `internal/highlight.Languages` plus the short aliases, is
  filtered by prefix and capped, and quotes names such as `c++` that are not bare
  `.goi` identifiers.
- **A scroll gesture continues into the page when a child is at its end.**
  `Scroll` used to move only the nearest scrollable ancestor, so a `TextArea`
  that fits, or a list already at its end, swallowed the wheel and the page
  behind it looked frozen under the pointer. The gesture is now applied in
  pixels from the nearest scrollable node upwards: each node takes what it can
  and passes the rest on. A touchpad coast that reaches an edge is handed on the
  same way, so a flick does not die at the inner end. `scrollChain` is the one
  implementation, shared by the wheel and `tickFling`;
  `TestWheelChainsFromInnerToPage`,
  `TestWheelPassesThroughAnInnerThatCannotScroll` and
  `TestTouchpadFlingChainsToThePage` pin it.
- **A scroll gesture only moves the axis it was made on.** A vertical wheel used
  to be pressed into service for a horizontal area under the pointer, so
  scrolling a page down through a sideways row dragged that row along. The
  wheel is now axial: a notched wheel is vertical, **Shift swaps the axes** (so
  it reaches a sideways area, and a sideways wheel becomes vertical), and a
  touchpad's real dx/dy are kept apart, so a two-finger sideways swipe scrolls
  a row without Shift. `scrollChain` takes both pixel amounts and each node
  consumes the one for its own axis, which also means a diagonal swipe scrolls
  the row sideways and the page vertically at once. Drag-to-scroll follows the
  same rule and the same chain, moving by the step between two pointer
  positions instead of an absolute offset.
  `TestWheelKeepsItsAxisOverAHorizontalRow`, `TestShiftWheelScrollsTheHorizontalRow`,
  `TestTouchpadKeepsBothAxes`, `TestDragScrollChainsAndKeepsItsAxis`,
  `TestDragKeepsItsAxisOverAHorizontalRow` and `TestDragScrollsTheHorizontalRow`
  pin it.

- **Fragment children are a `$children` slot, expanded in the caller's file.**
  A fragment that takes children writes `$children` where they should appear;
  an instance passes ordinary child elements. Expansion substitutes them before
  validation, so the schema and the tree builder still see one plain tree. The
  children are expanded with the *caller's* aliases, because their imports
  belong to the file they were written in; passing children to a fragment with
  no slot is an error reported in the caller. A file that writes a slot is a
  fragment even without params (`File.IsFragment`), so opening it in the editor
  does not demand a `Window` root and previewing it simply leaves the slot
  empty. `TestChildrenLandAtTheSlot`, `TestChildrenWithoutASlotIsAnError`,
  `TestSlotWithoutChildrenDrawsNothing` and `TestChildrenSlotIsAFragment` pin
  it.
- **Touchpad x is not the wheel's x.** SDL's wheel y is positive away from the
  user while its x is already a scroll direction (positive to the right), so
  the vertical delta flips and the horizontal does not: `panX = +dx`. A
  notched wheel is vertical, and Shift swaps the axes as `dx, dy = -dy, dx`, so
  Shift + wheel-up scrolls left, matching a browser. With the old `-dx`, a
  two-finger horizontal swipe moved the content against the fingers, which is
  what natural scrolling must not do. `TestTouchpadKeepsBothAxes` pins it.

- **A row prototype is `template: true`, and `ui.Fill` rebuilds the list.** The
  old recipe (hidden template + a clear loop + `Instantiate` per item + a `Set`
  per field) had two traps: forget the clear and a refresh stacked duplicates,
  and the template id was repeated in Go and in the file. `template: true` hides
  the marked row when the tree is built and lets `Fill` find it; `Fill` removes
  the other children, instantiates one copy per item and hands each copy to the
  caller. Copies drop the marker, because a copy is a row and not a prototype,
  so a second `Fill` starts from the same prototype. `Instantiate`/`Remove`
  remain for a row added or removed one at a time. A `repeat` in `.goi` was
  rejected: it needs field access and an untyped `$item` scope, which neither
  the schema nor the LSP can check, trading the design file's compile-time
  validation for a little less Go. `TestFillRebuildsFromTheTemplate` and
  `TestFillNeedsATemplateChild` pin the behaviour.

- **The language server documents both new pieces.** `$children` is offered
  after `$` in a container body (not in a leaf, and not twice), hovers as a slot,
  and `template` hovers with the `ui.Fill` explanation instead of the generic
  common-property line. Since `$children` only survives parsing and is gone by
  the time the schema sees the tree, none of this needed a new diagnostic path:
  the editor reads the AST. A fragment instance marked `template: true` works as
  a template row, so a row's design can live in its own `.goi` file.
  `TestCompletionOffersChildrenSlot`, `TestHoverExplainsTheSlotAndTemplate` and
  `TestFragmentInstanceCanBeATemplateRow` pin it.

- **`{#if}` is a visibility switch on flat arms, not a node.** `.goi` needed a
  way to switch part of a design on the state the app already has. Two shapes
  were possible: a container node wrapping each arm, or builds every arm as an
  ordinary child of the enclosing element and toggles `visible`. The second
  wins: layout already skips an invisible subtree, so a hidden arm costs nothing
  after the build, and a `Row` keeps laying the shown arm out as a row item
  instead of wrapping it in a foreign box. The chain semantics are Svelte's: an
  arm shows when it is the first condition that holds, and the `{:else}` arm
  shows when none does; nested blocks multiply with their outer arm. The
  conditions ride the existing expression engine (`app.dark`,
  `window.width > 900`, `id.checked`) and are re-evaluated in
  `ApplyExpressions`, so a Go `Set` reaches them with no new mechanism. Cost of
  the flat shape: every arm is built even when hidden, and the arms cannot
  declare the same id. `{#each}` waits until the data story is designed; the
  parser says so instead of failing to parse.
  `TestIfBlockTogglesItsArm`, `TestNestedIfBlockNeedsItsOuterArm`,
  `TestIfBlockAddsNoContainerNode`, `TestParseIfBlockErrors` and
  `TestIfBlockValidation` pin it.

- **`{#each}` repeats a design body from a declared list, and Go sets the
  list.** A design could already borrow Go for a row (`template: true` plus
  `ui.Fill`), but the row's markup lived in Go's head and the template id was a
  string in two places. `{#each data.rows as row}` keeps the row in the design
  and needs one call to fill it. The data is *declared* (`data ticket { … }`)
  rather than inferred, because only a declaration keeps the design
  self-checking: every `row.field` is verified against the shape, and every field
  is verified against the property it feeds, at build time and in the editor.
  Values reach the tree by `ui.SetData`, whose slice is read with reflection
  (`json` tag, then field name) so an app passes its own structs unchanged; that
  is the one place the framework guesses, and a mismatch shows up as an empty
  value, not a crash. A list rebuild replaces the block's nodes only, and
  registrations (`exprNodes`, `conds`, `eachs`, ids) are pruned with the nodes, so
  a refresh cannot grow the tree or leave a loop pointing at a dead parent.
  Row ids stay on the nodes but are not registered, like an `Instantiate` copy,
  because every row would collide; the `{:else}` arm is built once and registers
  normally. `{#each}` is deliberately not a general for-loop: no index range, no
  filtering, no sorting — those belong in Go, which supplies the slice already in
  the order the design shows. `TestEachBuildsOneRowPerItem`,
  `TestEachRowsGetTheirOwnScope`, `TestEachOnEachHooksEveryRebuiltRow`,
  `TestEachPrunesStaleRegistrations`, `TestNestedEachWalksTheInnerList`,
  `TestDataValidation`, `TestParseDataAndEach` and
  `TestDataAndEachAreKnownToTheEditor` pin it.

- **Alignment is two axes, named after Flutter's.** One `align` on a container
  was ambiguous: on a `Column` it meant "where across", on a `Row` it meant the
  same thing but read as if it were vertical, and there was no way to say "push
  the run to the end" or "spread the children apart" at all. `crossAxisAlign`
  (across the flow: sideways in a `Column`, up and down in a `Row`) and
  `mainAxisAlign` (along it, on the leftover space) replace it, with Flutter's
  six main values: `start`, `center`, `end`, `spaceBetween`, `spaceAround`,
  `spaceEvenly`. One `distribute` helper splits the leftover into a leading
  offset and an extra gap, so a `Row`, a `Column`, each `Wrap` run and a `Grid`'s
  rows all read the same six names. A `Stack` and a `ClipRRect` overlay a single
  box, so they accept the four geometric values on the main axis instead and
  borrow the `Column` convention (main runs down). `align` stays only on `Text`,
  where it means what it says: how the glyphs sit inside their own box.
  `alignSelf` is unchanged and still overrides the parent's `crossAxisAlign` for
  one child. `TestMainAxisAlignment`, `TestMainAxisAlignmentIgnoresAFullRun`,
  `TestColumnAxisNames`, `TestWrapMainAxisAlignPerRun` and
  `TestAlignmentAxesAreSeparate` pin it.
- **The Zed extension ships the current grammar.** `{#if}`, `{#each}`, `data`
  and `$children` were in the language but not in the tree-sitter grammar, so the
  highlighter parsed blocks as errors. The grammar now has `data_block`,
  `data_shape`, `data_field`, `if_block`, `each_block` and `children_slot`,
  generated with the `tree-sitter` CLI at ABI 14 (the version the shipped
  `parser.c` already used), and `highlights.scm` colours the block tags as
  keywords, the row variable as a variable and a declared shape as a type.
  `outline.scm` nests blocks and shapes, `indents.scm` indents a block body.
  Generating the parser needs the CLI, which is not on this machine's PATH:
  `npx tree-sitter-cli` downloads its binary on install, and its `install.js`
  has to be run once (`node install.js`) before `tree-sitter generate` works.

- **The theme mood is a `light`/`dark` value, not only a bool.** `app.dark` could
  answer a yes/no question, but a design that wanted to *feed* the mood to a
  property (an icon, a label, a scheme name) had no value to pass, and
  `app.theme` reports the scheme's name, which for a registered `brand` theme
  says nothing about light or dark. `app.mode` is that value, backed by
  `tree.Mode` on the Go side (`ui.Mode`, `Window.Mode()`), and `app.dark` stays as
  the bool shorthand so existing files keep working. The desktop preference is
  `app.systemMode`, read through `SDL_GetSystemTheme` and refreshed on
  `SDL_EVENT_SYSTEM_THEME_CHANGED`, which means `theme: app.systemMode` gives an
  app that follows the OS with no Go code and no polling. `ModeUnknown` exists
  only for that desktop value, because a platform may not report one; a window
  always resolves to light or dark. The language server completes both globals
  with the `light | dark` detail. `TestModeFollowsTheResolvedScheme`,
  `TestModeFallsBackToTheThemeName`, `TestSystemModeIsWhatTheDesktopSaid`,
  `TestWindowModeReachesGo`, `TestAppModeGlobals` and
  `TestCompletionOffersModeGlobals` pin it.

- **A Go write takes the property back from its expression.** `theme: app.systemMode`
  made the window follow the desktop, but the gallery's switch then did nothing:
  `Prop.Set` changed the value and `ApplyExpressions` put `app.systemMode` back on
  the next frame, because the expression owned the cell forever. The alternative
  was a gallery-only workaround (drop the expression, copy `SystemMode` in Bind),
  which leaves the trap for every app that documents the same pattern. Instead
  `applyExpressions` skips a property with `GoSet` set, so the precedence is
  "Go wins until reload", the same rule hot reload already carried Go-set values
  by (`LiteralChanged`), with `CopyFrom` marking a carried value as Go's so a
  reload without a file edit does not hand it back. It applies to every expression, which is what the rest
  of the framework wants anyway: typing in a `TextField` whose `text` came from
  an expression, or dragging a `Slider` whose `value` did, must not be reverted
  either. Costs: the expression stays recorded but idle, and Go cannot hand the
  property back without a reload (a changed .goi literal reclaims it). The gallery
  tracks `themeChosen`, so a fresh run keeps following the desktop until the
  switch is used; `TestGoSetTakesThePropertyFromItsExpression` pins both halves.

## Phase 13 — fragments as components

- **An instance's id namespaces the ids its fragment declares.** A fragment with
  an id inside it used to be usable once: two instances collided, so a design
  with behaviour could not reuse its own part. `Card { id: first }` now makes
  `Card.goi`'s `title` id `first.title`; the pattern allows dotted segments, the
  tree registers the full name, and `ui.ByID` needs no new syntax. References
  inside the fragment are rewritten with the same prefix, so `side.width` points
  at that copy's `side`. Scoping runs before the caller's children land in a slot
  and before the caller's properties are written onto the root, because those
  belong to the caller's file. An instance without an `id` scopes nothing, so the
  old behaviour (and the old duplicate-id error) stands. Two side effects:
  `copyValue` now clones leaves, since rewriting an `*Ident` or `*Ref` in place
  would edit the cached fragment file and double a prefix on the second
  instance; and `ui.Descendant` inside a scoped instance needs the prefixed name.

- **Any `$name` in member position is a slot.** `$children` was hard-coded in the
  parser and the expansion, so a card could not have a header and a body. A bare
  `$header` in a fragment body is a slot marker and still makes the file a
  fragment; the same name with a body is how an instance fills it:
  `Card { $header { Text { ... } } }`. Plain children keep going to `$children`.
  Passing a slot the fragment does not declare is a diagnostic in the caller, and
  an empty `$header { }` counts as filled, which is how a conditional header is
  written. The cost is that the parser can no longer reject `$params`, so a typo
  in a slot name now shows up as "unknown slot" from the expansion instead.

- **`data` declarations merge across the design.** A fragment's `data { ... }`
  block and its shapes used to be parsed and dropped: `instantiateFile` copied
  only the entry file's declarations, so a fragment that drew its own `{#each}`
  failed validation and could not be fed. `Load` now appends every imported
  file's declarations after the entry's, which matches how `SetData` works (one
  name, app-wide) and lets a fragment own the shape it repeats. A name declared
  in two files is a duplicate-variable error from the validator, not silent
  shadowing.

- **`goicheck -layout` previews a fragment with its param defaults.** A fragment
  has no Window root, so the checker used to validate it and stop, which left
  the one class of bug it exists for — a component that collapses to zero size —
  untested in exactly the files a design reuses. `asset.Preview` fills the
  params with their defaults (the same replacement an import does) and the
  checker wraps the root in a synthetic Window. It is deliberately not part of
  `Load`: the validator still sees `$param` and can point a wrong param type at
  the param line.

- **`bridge` is `data` plus handlers.** A design can now declare handlers next
  to its values (`bridge { onOpen: func(id: string) }`) and call them from event
  properties (`onClick: bridge.onOpen(row.id)`). `bridge` and `type` parse into
  the same structures as `data <name>`, so every existing file keeps working and
  the validator, tree and language server share one path. The call is deliberately
  not an expression: it is only legal as the whole value of an event property,
  because its arguments must be evaluated when the event fires, not every frame;
  that is what makes `row.id` read the row that exists at click time. Handlers
  live on `tree.Tree` rather than on each node, so `Bind` can register them again
  after a hot reload without leaking subscriptions. The event list and payload
  types live in `schema` so the validator, the builder and the LSP cannot drift;
  a missing handler or a bad argument surfaces through the app's error hook
  rather than panicking inside an input callback.

- **The editor treats an id like a small namespace.** `abc.width` was already
  readable at runtime (`tree.evalRef` falls back to `ByID`), but the language
  server only listed ids for `id:` values, so reading one meant remembering the
  name. Now every value position offers the file's ids, `abc.` completes the
  element's schema properties, hover explains the id or the property, and
  go-to-definition jumps to the declaring `id:`. The element kind comes from the
  element that carries the `id:`, not a guess, so the member list cannot offer a
  property that node does not have. Ids inside a block arm are offered too: the
  design still writes the bare name there.

- **`props` replaces `param`, and a prop is typed.** A fragment used to declare
  `param title: ""` and write `$title`; both are gone. One `props { title: string
  = "Mail" }` block declares the inputs and the fragment reads `props.title`,
  which is an ordinary reference like `bridge.count`. Three things follow: the
  type is stated once and checked against every property the prop feeds (instead
  of being inferred from a default literal); a prop the instance leaves out is
  its default or, with none, the type's zero value (`""`, `0`, `false`,
  transparent black), so a fragment never guards for a missing value; and the
  reference reuses the path the parser, validator, expander and editor already
  handle, so completion and hover come for free and `$` stops meaning two
  different things in value and member position. Props stay scalars, because a
  prop is substituted as a literal and a list has no literal to substitute. The
  lexer now emits a lone `=` for the default; only the props block accepts it, so
  a stray `=` elsewhere still fails at the same edit.

- **A value can interpolate, and `+` means what the reader expects.** `` `Total:
  ${price * count}` `` parses into a `Template` whose parts alternate literal
  strings and ordinary expressions, so a hole gets the full expression language
  and re-reads its references every frame. The parser parses each hole with the
  same value parser by padding the hole's text with spaces to its byte offset:
  every position it reports is then already an offset into the real file, so a
  diagnostic inside `${...}` lands on the right column with no position fix-up.
  `+` adds two numbers and joins anything else as text, which is what makes
  `"n: " + count` work; `-`, `*` and `/` stay numeric because there is no
  sensible concatenation for them.

- **A bridge variable starts at a default, then its zero value.** `count: number
  = 0` is declared in the design and seeded into the tree when it is built, so a
  design reads a real value before Go says anything; `ui.SetData` still replaces
  it. Without a default the seed is the type's zero (`""`, `0`, `false`,
  transparent black). The alternative — leaving the variable unset so the
  property keeps its own default — was rejected because it makes `{#if
  bridge.flag}` depend on whether Go wrote first.

- **A list prop is a bridge reference, not a list literal.** `.goi` has no
  list literal, so `props { rows: [ticket] }` is filled by naming a bridge list
  (`List { rows: bridge.tickets }`) and the fragment walks it with `{#each
  props.rows as row}`; expansion rewrites the block's source to the bridge name
  before validation, so the runtime only ever sees `{#each bridge.tickets}`. A
  handler prop works the same way: `props { onOpen: func(id: string) }` plus
  `onClick: props.onOpen(row.id)` becomes `bridge.onOpen(...)` once the instance
  names the handler. Both keep one execution path instead of teaching the tree
  about fragment inputs.

- **The design language reads like Go, because that is where behaviour lives.**
  Declarations are `Name Type` (`bridge { Count int }`, `type Row { Title
  string }`, `props { Rows []Row }`), blocks are `if cond { … } else { … }` and
  `for i, row := range bridge.Rows { … }`, and a string is formatted with
  `formatf`, Go's `fmt` in a value. The JavaScript-flavoured spellings
  (`{#if}`, `{#each … as}`, `bridge.Count: number = 0`, backtick `${…}`) are
  gone; nothing is left that a Go reader has to translate. Every primitive Go
  has is accepted, plus `[]T`, `map[string]T` and `func(...)`, so a declared
  type maps to the Go field the app actually holds.
- **No declaration takes a default; the zero value is the default.** A variable
  the app never sets reads its type's zero — `""`, `0`, `false`, transparent
  black, an empty slice or map. That removes the second source of truth the old
  `= 0` introduced (was the value the design's, Go's, or both?) and makes the
  first frame identical whether or not Go wrote before it. `ui.SetData` and
  `ui.SetHandler` stay the only place a value starts.
- **A struct reaches the design through its `goi` tag.** `SetData` matches a
  field by `goi:"name"`, then by the field name with a lower first letter; an
  unexported field and a field tagged `goi:"-"` are invisible. The tag is a
  separate key from `json` on purpose: a design name is not an API name, and a
  struct already carrying JSON tags should not be forced to leak them into the
  layout.
- **`formatf` replaced template strings.** A backtick literal needed its own
  lexer token, its own AST node, a nested parse for every hole and a formatter
  per value type; `formatf` is one builtin call, gets `%d`/`%s`/`%0.2f` for free
  from `fmt`, and needs one small helper that hands `%d` an integer because a
  design number is a `float64`. The `+` rule survives: two numbers add, anything
  else joins.
- **A range loop is the only loop, and it follows Go exactly.** A slice gives
  index and element, a map gives key and value (sorted, so a frame is stable), a
  number counts. `_` and a missing name both mean "not bound". There is no
  `{:else}` arm: an empty list draws nothing, which is what a Go `for` does, so a
  design that wants an empty state switches on a bool the app sets
  (`if bridge.Empty { … }`).

- **An import reads like Go's.** `import Sidebar "./Sidebar.goi"` names the alias
  first, which is the order a Go import uses and the order the reader already
  knows. `as` is gone from the grammar, so the token no longer means two things
  (an import keyword and a value word), and the parser has one shape to check.

- **Only the pure Go builtins are callable.** `formatf` is ours; `len`, `cap`,
  `min` and `max` are Go's. `len` is also the one place a list is a value,
  because counting a list is a common need and the alternative (`bridge.N`) means
  the app has to keep a second variable in sync. The rest of Go's builtins
  allocate, mutate, or talk to the process (`append`, `make`, `new`, `copy`,
  `delete`, `clear`, `close`, `panic`, `recover`, `print`, `println`, `complex`,
  `real`, `imag`). A design value is re-read every frame, so those have no
  meaning; the validator rejects them by name and lists what a value may call.

- **`goifmt` rewrites the layout, never the meaning.** It prints from the AST and
  the comment list, so a file formats to bytes that re-parse to the same tree —
  the test asserts a second run changes nothing. A file that does not parse is
  returned untouched, which is the difference between a formatter and a data
  loss bug on a half-typed save.
- **The layout mirrors Go's, because that is the shape a reader expects.** A
  declaration's names and types align in one column like a struct; an element
  body puts one property per line with the values in one column; a property run
  and the children after it are one blank line apart, and so are two children;
  an element with no members collapses to `Text {}`. Comments are the one thing
  the file still owns: a comment above a member stays cuddled to it, and one
  written after a member stays on that line. The formatter records comments in
  the lexer rather than threading them through the AST, so the parser stays
  ignorant of them and every other consumer is unaffected.
- **Formatting is an LSP method, not an editor setting.** `goipls` answers
  `textDocument/formatting` with one whole-document edit, so any editor with
  format-on-save gets it with no per-editor configuration, and the rules live in
  one place (`internal/goifmt`) shared with the `goifmt` command.
- **Dialogs and notifications are wrapped in `ui`, not left to the caller.**
  File dialogs use `ncruces/zenity`: pure Go, no cgo, native on Windows and
  macOS, and on Linux it drives `zenity`, `matedialog` or `qarma`. Notifications
  use `gen2brain/beeep`, which sends over D-Bus on Linux (falling back to
  `notify-send`), through the notification center on macOS and the toast API on
  Windows. Zenity's own `Notify` blocks until the notification is dismissed,
  which is why notifications do not use it. Both wrappers keep the third-party
  types private: a caller imports `ui`, passes `ui.FileFilter`, and tests
  `errors.Is(err, ui.ErrDialogCanceled)`. No cgo is added, so the Linux
  `-linkmode=internal` rule is unchanged.
- **SVG is rasterized by `srwiley/oksvg` + `rasterx`, inside `ui`.** The two are
  pure Go, so nothing above `internal/platform` gains cgo and the Linux
  `-linkmode=internal` rule is unchanged. `oksvg` exposes
  `ReadReplacingCurrentColor`, which is exactly the design's `color` property:
  one parsed file, a text substitution, then a raster. The rasterizer lives in
  `internal/svg` so `internal/tree` keeps importing only the pixel type from
  `internal/img`; the node itself no longer needs to know how SVG is drawn.
  Rasters are cached by path and colour, so a reload or two nodes sharing an
  icon repeat neither the parse nor the raster. The frame loop compares a
  node's `Color`/`Src` with the values its bitmap was made from and re-rasters
  when Go changes them; that is cheaper than giving `Prop[T]` a change hook.
  A remote `src` reuses the Image fetch rather than growing a second one: the
  download is shared per URL, the node keeps a `Loading`/`Phase` placeholder,
  and the bytes are parsed and rasterized when they land. The fetch function
  was split into "download bytes" and "decode", because SVG needs the bytes
  before it has a pixel type to decode into.
  A colour written from Go drops the role the design named for that cell
  (`Prop.Set` clears it), otherwise `ResolveColors` would rewrite the scheme's
  colour on the next frame and `Color.Set` would look like a no-op.
- **Colour names are resolved in one lookup, so custom colours need no new
  syntax.** `ResolveColors` already rewrote role-valued cells each frame; it now
  asks the scheme first and the window's `SetCustomColor` map second. That keeps
  the design language unchanged (`color: myBrand` is just a bare word), makes a
  later `SetCustomColor` repaint on the next frame without a reload, and puts the
  "reserved name" rule in one place: the setter rejects a name the scheme owns.
  The schema no longer rejects an unknown colour identifier, because it cannot
  see the app's map; the runtime warns once and falls back to `onSurface`, which
  is a theme colour rather than transparent.
- **`ksckaan1/logger` is the one logging dependency, and `ui` owns its default.**
  `ui.SetLogger` lets an app supply its own; otherwise the library's `LOGGER_*`
  environment variables configure it, with `service=goi` as the default name.
  Logging is a side path: a bad config falls back to a disabled logger rather
  than failing the window. `DEBUG_UI` logs every input event except pointer
  motion, which fires at the display rate.
  The library pulls in `mattn/go-isatty` and `rs/zerolog`, and with cgo enabled
  that is enough to push the test binary onto the external linker, where
  goffi's dynamic imports fail. Test commands therefore carry
  `-ldflags=-linkmode=internal` on Linux, the same as builds; Make, CI and
  `AGENTS.md` were updated together so the rule has one shape everywhere.
- **Window chrome is a per-frame comparison, not a startup read.** `titleBar`
  is applied once because changing it means recreating the frame, but
  `minWidth`/`minHeight`/`maxWidth`/`maxHeight`, `disableResize` and `fullscreen`
  are cheap to compare against the last applied state, so the frame loop does
  exactly that. A `Set` from Go or an expression therefore reaches the platform
  without a reload, with no change hook on `Prop[T]`. The size limits are also
  enforced in `platform` rather than trusted to SDL's hints, because a tiling
  compositor may ignore them; the clamped size is written back so the client
  area and the tree never disagree.
- **`minHeight`/`maxHeight` are common properties, matching `minWidth`/`maxWidth`.**
  A height pair that only `Window` accepted would be the one asymmetry in the
  common set; adding it costs two cells and the same `minSize`/`maxSize` branch
  layout already had for width.
- **Every size change goes through one clamp, because Wayland hides the resize.**
  During an interactive resize SDL defers the configure and sends only an
  expose, so the framebuffer read is the path a drag actually takes; it used to
  bypass the limits, which is why `maxWidth` looked ignored. `applyClientSize`
  now clamps both the resize event and the framebuffer read, asks the platform
  for the clamped size when the request was outside it, and only then tells the
  tree. A declared maximum also undoes a maximize, since the compositor owns
  that button and an xdg `max_size` hint is only a hint; fullscreen stays
  exempt so it can fill the display.
- **A `src` says where it lives, so `goi://` marks the asset container.** A bare
  path used to mean the container, which left no way to point at a file the user
  picked or one next to the binary. Now `goi://path` reads the `fs.FS` given to
  `LoadWindow`, `./path` and `path` read the working directory, an absolute path
  reads itself, and `http(s)://` still fetches in the background. The scheme is
  explicit rather than inferred, because `assets/logo.svg` and `./logo.svg` are
  both plausible and a heuristic would silently read the wrong file. The cache
  is keyed by the whole string, so one name under two schemes stays two bitmaps.
- **`Image.SetImage` and `SVG.SetDataString`/`SetDataBytes` are node methods, not
  options on the loader.** A picture that exists in Go (a chart, a screenshot, an
  `//go:embed`) never passes through `src`, so the loader would need a parallel
  path for something the node already stores. `SetImage` converts through the
  same `img.FromImage` the decoder uses; the SVG setters keep the document on
  the node and bump a generation counter, so the frame loop notices a new
  document the way it notices a new colour, and the rasterizer stays in `ui`
  instead of `tree` learning how SVG is drawn. Neither survives a hot reload,
  which is why both are documented as "call it from Bind".
- **`switch` is a block like `if`, not a value expression.** Its arms are built
  with the window and only the chosen one is shown, so a switch costs no layout
  for the arms it hides, and it nests in an `if` or a `for` the way a reader
  expects. The subject and the cases are compared at runtime with the same loose
  equality `==` uses, so `switch bridge.job` follows `SetData` a frame later
  instead of being read once at build. A case may therefore hold an expression
  where Go would require a constant; nothing folds duplicate cases, and only
  `default` is checked for uniqueness because a second one is unreachable.
- **A builtin call is an expression value.** `width: max(120, min(window.width
  / 3, 480))` was documented and evaluated at runtime, but the validator judged a
  call by its syntax kind and called it a handler call, so a legitimately
  responsive design did not pass `goicheck`. A call is now an expression like
  any other, and in a number position only the builtins that return a number
  (`len`, `cap`, `min`, `max`) pass, so `width: formatf(…)` stays an error
  instead of failing silently at runtime.
- **`shadow` is one property with CSS's two models, chosen by the node.** On
  `Text` the layers copy the glyphs, because a box behind a line of text is not
  what anyone means by a text shadow; everywhere else they follow the box. The
  syntax is CSS's — `x y [blur [spread]] [color] [inset]`, comma separated — so
  nothing has to be relearned, and the property rides the common set so every
  element (including a future one) gets it without an entry in `componentdef`.
- **A shadow is the one literal written as juxtaposed tokens, so it ends at the
  line break.** The lexer drops newlines, which is what lets a property and a
  child share a line; a shadow literal has no closing delimiter of its own, so
  the parser reads it until a token starts on a new line (or the arm closes).
  Every other value is one literal or an expression with brackets, so this is the
  only place that needs line info.
- **The box shadow reuses the existing soft-shadow shader; only `inset` is new.**
  The shader already rebuilds a shape from a quad grown by the blur, so spread is
  baked into the quad and the radius and the blur stays the falloff width. Inset
  needed a kind of its own: the band is the distance from a hole shrunk by spread
  and moved by the offset, masked by the shape. A shadow colour resolves through
  the same lookup as a colour property, so a role follows the theme and a
  `ui.SetCustomColor` name works; with no colour it falls back to the scheme's
  shadow role instead of CSS's black, which is why a dark theme does not get a
  black smudge.
- **A text shadow blurs the glyph's coverage on the CPU and caches it in the
  atlas.** Two earlier shapes failed visibly: offset copies of the glyph read as
  a stack of ghost letters (frosted glass), and a fragment-shader blur sampled
  the neighbouring glyph because the atlas packs glyphs edge to edge. A blurred
  glyph is a second atlas entry keyed by its blur radius, with the bitmap grown
  by 1.5×blur so the soft edge is not clipped; a separable Gaussian costs two
  passes and is paid once per (glyph, blur), not per frame. `spread` and `inset`
  have no glyph meaning and are ignored on `Text`.
- **An explicit `shadow` replaces a component's M3 elevation rather than stacking
  on it.** A `Button` already has an elevation, and drawing the design's shadow
  in addition made it look smudged. `shadow: none` counts as explicit, so it is
  how a design removes the elevation, and the painter suppresses the component's
  own shadow for that node only.
- **A box shadow's corner radius comes from the node, or from its component's M3
  shape.** A `Button` is a pill and a `Card` keeps its medium corners, so a shadow
  matches the box it is behind without the design repeating the radius. The small
  table in `paint/shadow.go` has to be kept in step with the painters; a component
  that grows a new default shape belongs there.
- **The window state is a request and a report, so they are kept apart.** Writing
  `minimized`, `maximized` or `fullscreen` asks the window to move; what the
  window actually is comes from `SDL_GetWindowFlags` every frame. Echoing the
  report back into the request prop would fight the compositor — a maximize it
  applies one frame after the request would be reverted by the next frame — so
  the report lives in separate fields, and both `window.*` and the Go getters
  prefer it once the platform has reported. A headless window has no report, so
  the request stands in.
- **`resizable` is the readable spelling of `disableResize`, not a replacement.**
  A design may write either; when they disagree, "off" wins, because asking for
  a resizable window while the old flag says no is the mistake worth forgiving.
  Keeping the old name means no design or Go call needs an edit.
- **`minimizable`/`maximizable` gate the framework's requests only.** SDL has no
  flag to disable one title bar button, and no portable way to ask a compositor
  to grey it out, so claiming the platform button follows the switch would be a
  lie. What they do control — `Window.Minimize`, `Window.ToggleMaximize` and the
  equivalent setters, which is what a custom title bar calls — is the part the
  framework owns.
- **`app.systemLanguage` is the language, not the locale.** `SDL_GetPreferredLocales`
  returns a language and a country; the design question is "which language",
  so only the ISO 639-1 subtag is exposed (`tr-TR` reads `tr`) and it is
  re-read on `SDL_EVENT_LOCALE_CHANGED`.
- **`fontWeight` shares `weight`'s cell, and relative weights are resolved against
  the role.** CSS `bolder`/`lighter` mean nothing without a base, and the base
  here is the type role's weight, so the parser keeps them as sentinels (-1/-2)
  and `Text.WeightFor` steps to the next weight the embedded font actually has.
  One cell keeps layout and paint in agreement and avoids a second property that
  could contradict the first; `TestEveryComponentPropHasItsOwnCell` does not
  apply to a core element, and the pairing is the intentional `spacing`/`gap`
  kind of alias. The formatters print the keyword back (`bold`, not 700) so a
  file survives a round trip unchanged.
- **Italic is synthesized by shearing the outline at raster time.** The embedded
  Roboto has no italic file, and adding one would grow the binary for a style a
  design uses sparingly. The slant is baked into the glyph bitmap and its atlas
  key includes the italic flag, so an italic and an upright glyph of the same
  code point never share coverage. A real italic face, if it is ever embedded,
  replaces this in `text.Raster` and needs no API change.
- **Text decoration is drawn as ops, not baked into the glyph atlas.** The
  strokes sit at fixed offsets from the baseline for the whole run, so they are
  cheaper and crisper as shapes. `wavy` is one `Shape` value (`Wave`) the
  fragment shader draws;
  the other styles are plain fills, with `double` recursing into two thin solid
  lines. The CSS rule that the strokes combine is enforced in the parser (one
  space-separated value) and the schema, not in each painter.
- **`opacity` multiplies alpha per op, there is no offscreen group.** A real group
  opacity needs an offscreen pass and a second read of every pixel, which the
  single-draw-call renderer deliberately avoids. Multiplying each op's alpha is
  exact for a single box and for disjoint children, and only differs where two
  translucent children overlap inside the same faded subtree; the design is
  still honest, and no app has to opt in to a slower path.
- **Scrollbar geometry lives in tree, not paint.** `ScrollbarThumb` is used by
  paint and by hit-testing, so the bar a reader grabs is exactly the bar drawn.
  `ScrollbarVisible` is the one place auto-hide is decided: pointer inside, or a
  scroll within the last `ScrollbarHideDelay`. Input owns the timer that asks for
  the final repaint, because paint may not schedule work.
- **The scrollbar drag maps the thumb to the track 1:1, not the pointer delta.**
  Grabbing a thumb and pulling it to the end of the track is what readers expect,
  and it makes a short thumb usable in a long document; a delta would move the
  content too slowly by the ratio `max/view`.
- **A scroll shadow is per edge, so the top one appears only after scrolling.**
  CSS scroll shadows use the same rule: an edge with nothing hidden behind it
  paints no band. At rest only the bottom band shows; in the middle both do; at
  the end only the top one. `scrollShadowColor` defaults to the scheme shadow at
  45%, and the band is rounded with the node's radius so a card keeps its shape.
- **A percentage on `opacity` resolves against 1, not a parent size.** The
  percentage syntax is shared with width/height, so `ResolveSize` handles the
  third name with a scale of 1; the schema's error message names all three.
- **Scroll chrome uses a border-only viewport, not the content box.** Padding is
  part of what a reader perceives as the moving content's gutter, so the bar
  and the scroll shadows attach to `ScrollViewport` (border box minus border).
  Using `ContentBox` inset them by the padding, which made a padded scroller look
  like it had a floating bar and a shadow band in the middle of the gutter.
  Hit-testing uses the same rect, so the drawn bar and the grab target agree.
- **A scroller clips to its frame, never to its padding.** Reserving any edge of
  the content box in the viewport leaves a permanent empty band there while the
  content scrolls under it: first the bottom, and the same is true of the top,
  left and right. So `ScrollClip` is `ScrollViewport` for a scrolling node and
  `ContentBox` only for one that does not scroll (a Card's padding is a real
  inset for what it draws). Padding still spaces layout and `ScrollMax` still
  counts it, so the gap at the start shows at rest and the gap at the end is
  reached at the end of the scroll, without either becoming a fixed gutter.
- **Only the runtime requires a Window root.** A design split into pages has
  many roots, and a tool that opens one file cannot tell a page from a mistake:
  guessing by looking at the folder's imports was brittle and still wrong for
  files nobody imported yet. So `ui.loadBundle` keeps `ValidateEntry`, and
  `goipls` and `goicheck` validate every file as a fragment and never name the
  root rule. `goicheck` wraps a non-Window root in a Window before laying it out,
  which is what the preview already did for declared fragments.
- **`zIndex` orders siblings only; there are no stacking contexts.** A full CSS
  model needs a context per positioned ancestor and an ordered tree walk with
  negative phases. The common need (a popover over a card, a label over an
  image) is sibling order, so `PaintOrder` sorts the direct children stably by
  `zIndex` and hit-testing walks the same slice backwards. A child can never
  paint over an uncle; the ancestor order still decides that, which keeps the
  walk single-pass and keeps clipping correct. The sort is skipped entirely
  when no sibling sets the property, so the usual frame pays nothing.
- **i18n is a catalog folder, not a binding generator.** A design that needs
  translations drops `i18n/<code>.json` next to its `.goi` files; the folder is
  optional and its absence is not an error, which keeps `t(...)` legal in every
  design and makes the key itself the visible fallback while a translation is
  still missing. Nested objects flatten to dotted keys, the same shape the
  design writes, so no code generation step has to be run or kept in sync.
- **Fallback is resolved per key, and defaults to the desktop language.**
  `SetLanguage` and `SetFallbackLanguage` both start empty and read
  `app.systemLanguage`, so a design follows the desktop until Go overrides it; a
  locale change therefore needs no extra work. Resolving each key separately
  lets a language be complete for one screen and borrow the fallback for another,
  which one global "is this catalog complete" switch could not express.
- **A catalog edit reloads only the strings.** `t(...)` is an expression, so the
  frame loop re-resolves it after `SetI18n`; rebuilding the tree for a text
  change would cost a layout and re-run Bind for no benefit. The watcher now
  accepts `.json` in the design's `i18n` folder, and a malformed catalog is
  reported while the previous strings stay live.
- **The property table is shared per kind, and its entries hold cells, not
  closures.** Every node used to build a `NamedProp` per property out of five
  closures plus a copied name map. A 5000-node design spent most of its heap on
  those: five allocations and ~120 bytes per property, times thirty-odd
  properties per node, plus a string-keyed map per node. The entry now stores
  one type-erased cell pointer and the kind decides how to read it, and the
  name-to-index map is cached per element kind, because a kind's property list
  is identical for every node of that kind. Live memory for a rectangle fell
  from ~7.5 KB to ~4.3 KB and allocations per node from 231 to 23.
- **Wrapped text is cached, not re-wrapped per frame.** The display list is
  rebuilt every frame and layout re-measures paragraphs on a resize; both call
  the same greedy wrap. `paint.List` and `layout.Engine` keep a bounded map from
  (text, column, size, weight) to the break points, so a repaint that changed
  nothing pays nothing. Paint on the gallery went from 11.3µs and 3 KB per frame
  to 6.5µs and zero allocations; a relayout went from 34.5µs to 14.8µs.
- **The glyph atlas starts at 1024².** It grows on demand, and 2048² — 4 MB per
  app — was the worst case for a window that fits comfortably in a quarter of
  it. The per-face advance cache is capped at 2048 entries for the same reason:
  the wrap caches upstream mean a prefix is rarely measured twice, so a larger
  map only held dead strings.
- **The expression cycle check is a slice, not a map.** Expressions re-run every
  frame; the reference chain is a handful deep, so scanning a tree-owned stack
  costs nothing and removed an allocation per evaluated expression. The
  unchanged-value check now compares through the cell instead of boxing the
  current value into `any`.
- **`cursor` takes every CSS name and maps what the platform lacks.** SDL's
  system cursors cover the common shapes plus the eight resize directions, but
  not `zoom-in`, `help`, `copy`, `alias` or `context-menu`. The schema accepts
  the full CSS list anyway, because a design should not have to know which
  shapes the current OS happens to ship, and `cursorFor` maps the missing ones
  to the arrow — the same fallback a browser uses. `none` hides the pointer
  instead of picking a shape, and an explicit `auto` stops inheritance so a
  control can return to the framework's own affordance inside a draggable area.
- **A table sorts by reading its rows, not by reordering them.** `TableRows`
  returns the row nodes sorted by the current column and is the one order
  layout, paint and hit-testing use. Reordering `kids` in place would have been
  one line, but the `for` loop that builds rows replaces those children whenever
  the data changes, so the sort would silently drop on a refresh; deriving the
  order on read cannot go stale. Sorting is O(n log n) per pass over a few
  dozen rows, which is cheaper than the cache invalidation it avoids.
- **Table cells are laid out by the table, not by a generic flow.** A column is
  a declaration, not a box, so `Table` intercepts layout before the component
  path and places the header band and each row itself. Cells are positioned
  inside their row, which keeps their bounds parent-relative like every other
  child; placing them with table coordinates instead was the bug the first test
  caught.
- **Column defaults live in componentdef, not in the node.** The schema seeds
  every component property from the zero value, so `showHeader`, `rowHeight`,
  `headerHeight`, `sortColumn`, `sortAscending` and `selectedRow` declare their
  real defaults in `componentdef.Default`. Without that the builder would seed
  `true` and the defaults pass would immediately write `false`.
- **A table part is clickable without being focusable.** Sortable headers and
  cells are handled by `tableTarget` in the input layer rather than added to
  `interactive`, so they react to the pointer but never enter the Tab order: a
  hundred-row grid must not add a hundred stops.
- **A percentage column width is read before it is resolved.** `ResolveSize`
  only runs for nodes the generic flow places, and a `Table` places its own
  columns, so `width: 25%` would have stayed at `-1` and turned into a flexible
  column. `NodeBase.PercentWidth` exposes the literal fraction, and the table
  takes that share of its content width. Only a direct literal is read; an
  expression has no fraction to report before it runs.
- **A component may narrow the shared variant union.** A `Table` paints
  `outlined`, `filled` and `plain`; accepting every word the union lists made
  `variant: tonal` pass the checker and paint the outlined style, which reads
  as a dead option. `EnumValuesFor` lets the component declare the styles it
  implements, so completion, the checker and hover show only those.
- **An animation is decoded to full frames and swaps pixels in place.** A GIF or
  APNG is composited once, when the file loads, into one RGBA picture per frame,
  so playing a frame costs a pointer swap rather than a decode or a per-frame
  blit. The renderer watches `img.Data.Gen` and rewrites that image's atlas
  region instead of packing each frame beside the last, which would grow GPU
  memory every frame. Each node owns its `img.Data`, because two elements with
  the same `src` must be able to sit on different frames.
- **An animation keeps the frame loop awake.** `needsFrame` is cleared for the
  frame just drawn, so animation alone would have parked the loop after one
  frame; `App.animating` re-arms it while a clock is actually advancing, the same
  way the FPS overlay does.
- **SMIL is replayed by rewriting the document, not by a transform engine.** An
  animated SVG is rasterized by oksvg, which has no animation support, so the
  frame's attribute values are interpolated into a copy of the XML and that copy
  is rasterized. It costs a parse per frame (quantized to 30 Hz) but needs no
  new renderer, and a file with an unsupported construct draws its first frame
  rather than failing.
- **`paused` is a property, not UI state.** As a Go field it could not be set
  from a design; as a Prop both the design and Go drive it, and a finite
  animation that played its passes uses a separate `AnimDone` flag so `Paused`
  keeps meaning "the app asked for this".
- **An event may call an element by id.** A design that wants a play button for
  a spinner would otherwise need a bridge handler and Go glue for three one-line
  methods. `onClick: spin.pause()` is parsed as a call whose callee is the id,
  validated against `schema.NodeMethods`, and dispatched through a `Transport`
  interface on the node, so the checker and the tree agree on the same three
  names. It stays a closed set: only `play`, `pause` and `stop` are allowed,
  and only on an `Image` or `SVG`.
- **An animation frame rewrites its atlas rect; it never packs a new one.** The
  first version assigned a fresh `*img.Data` per SVG frame, and the renderer keys
  packed regions by that pointer: every frame added a region, the atlas grew to
  its cap, then the downscale fallback shrank images until nothing was left —
  the spinner appeared to fade out of existence. A frame now copies its pixels
  into the node's existing bitmap and bumps `Data.Gen`, which the renderer reads
  as "refresh this rect". `TestAnimatedSVGKeepsOneBitmap` pins it.
- **The loop sleeps until the next animation frame.** Painting at the display
  rate for an 8 fps GIF wastes a full display list and a full 16 MiB atlas
  upload per refresh. The animation tick now reports whether a frame actually
  changed and how long until the next one is due; the run loop waits that long
  with `WaitEventsTimeout`, so a 8 fps clip costs 8 frames and a 30 Hz SMIL clip
  30, while input still wakes the loop immediately. Writing just the changed
  atlas rect instead of the whole texture would be the next saving, but the
  gogpu 0.34 staging path does not land a sub-rect copy — it froze the picture.
- **One walk advances every clip, and hidden subtrees are skipped.** GIF/APNG
  and SVG advance in the same pass over `Tree.WalkVisible`, so a design with
  five clips pays one walk, not two; a clip on a `visible: false` page neither
  advances nor keeps the frame loop awake.
- **A table cell holds components; `value` is only the sort key.** `TableCell`
  used to draw a single `text` string, which made anything richer (a chip, a
  badge, an icon row) impossible without a second table. The cell is now a
  container: its children are what the row shows, laid out as one aligned run
  inside the 16dp inset, and `value` is the string sorting and `CellValue` read.
  Keeping them separate is the point — a cell can draw "8 Nov 2026" and sort by
  `2026-11-08`. `text` is gone rather than kept as a fallback, so a stale design
  fails the checker instead of silently losing its content.
- **A `value` means two types, so the schema asks per component.** `TypeOf` was
  a name-keyed table and `value` is a number on a Slider. `TypeOfFor(kind, name)`
  lets a TableCell's `value` be a string without turning the slider's into one.
- **Emoji fall back per rune inside the shaper, not per text node.** A line that
  mixes "Hi 😀 there" must wrap, centre and place a caret as one string, so the
  shape step splits the line at font boundaries and returns runs with the face
  that drew each. `Face.Shape` folds those runs back into one advance, so layout
  never sees the split; `ShapeRuns` is what the renderer uses to know which
  glyphs are colour bitmaps. Noto Color Emoji is embedded (11 MB) because a UI
  framework that cannot draw an emoji is missing a basic glyph.
- **A colour glyph draws from the image atlas.** The coverage atlas is 8-bit
  alpha, and an emoji is a full-colour bitmap (CBDT/PNG in the font). Emoji quads
  are emitted as ordinary bitmap instances instead, keyed by size and glyph, so
  no second pipeline or shader branch is needed.
- **A cell's `value` is a scalar, not a string.** A design writes `value: 42` for
  a count; forcing quotes made the sort key a formatting question. `TypeScalar`
  takes a string, number or bool, and the tree stores a number's exact decimal
  text so `7.5` does not become `7.500000`. Two numeric values compare as
  numbers even in a text column, which is what a reader expects of a count.
- **An exported SVG keeps its colours in a stylesheet.** `loading.svg` had
  `.shape { fill: var(--indicator) }`, which oksvg ignores, so the shape drew
  nothing; its `d` animation also morphs a path, which the first blend could not
  express. The SVG package now folds class rules and `:root` custom properties
  into presentation attributes before rasterizing, and interpolates path data
  when both keyframes share a command sequence.
- **One colour parser, shared by the checker and the tree.** CSS syntax is not
  worth implementing twice: `internal/csscolor` reads hex, the 148 names,
  `rgb()`/`rgba()` in both spellings, `hsl()`/`hsla()` and gradients, and both
  the validator and the property setter call it. A bare identifier is tried as a
  CSS keyword first and only then as a theme role, so `white` is a literal while
  `onSurface` still follows the scheme.
- **A gradient is a value of its own, not a colour.** The tree keeps it beside
  the colour cell, because a gradient has no single RGBA and the expression layer
  reads a `uint32`. Paint emits a `CSSGradient` op and the renderer puts the stops
  in a storage buffer: a stop list does not fit an instance, and a second texture
  would need an upload per gradient. The shader walks four stops, so a longer
  gradient is resampled on the CPU — invisible at the size a box fill is read at.
- **A gradient only fills `background`.** `color` and `borderColor` are strokes
  and glyph colours, where a box gradient has no meaning; the checker reports it
  rather than storing a value paint would ignore.
- **A colour reference is a literal for its cell, not an expression.** `theme.x`
  and `customColor.y` parse as references, which the expression pass would
  evaluate to nil and write as zero. They are stored in the colour-role list
  instead, tagged with their namespace, so the resolver knows which side to ask
  and neither can shadow the other. The bare spellings still work, and the
  prefixed form is what completion offers.
- **`rotate` rides the instance, not a separate pass.** A turn is one angle and
  one pivot per op; the vertex shader rotates the quad about the pivot and leaves
  local coordinates unrotated, so every distance field still measures in the
  element's own frame and a rounded, bordered, gradient-filled box turns
  correctly. Nested turns compose on the CPU: the inner pivot moves into the
  outer frame and the angles add, which is what a rigid transform does.
- **`rotate` takes a dedicated parser.** The CSS grammar (`none`, an angle with
  any unit, `x|y|z` plus angle, or three numbers plus angle) is not an
  expression, and squeezing it into one would have made `90deg` a lexer special
  case. `parseRotate` runs before the generic value reader and stores degrees, so
  the tree, formatter and renderer agree on one unit.
- **A clicked link goes through the OS opener, not the app.** A link target is a
  URL, a deep link or a path, and the system already knows what to do with all
  three: `xdg-open`/`open`/`rundll32` reach the registered handler for a scheme
  and the file manager for a folder. goi does not parse URLs to guess. The
  decision that stays in the framework is "URL or path": a target with a scheme
  is never `stat`ed, so `https://goi.dev/a` cannot be mistaken for a file, and a
  path that exists is revealed rather than opened by its owning program. Finder
  and Explorer select the item; the freedesktop opener has no such call without
  the `org.freedesktop.FileManager1` interface, so Linux shows the folder.
  `Text.OnLink` is the escape hatch for a target the app owns, and goi opens
  nothing when it is set.
- **A link is a run, so its hit test recomputes the wrap.** Paint does not write
  geometry back onto nodes, and a paragraph's click needs the same lines the
  painter drew. `RichText.Lines` is the one wrap function layout, paint and
  `richLinkAt` call, each with its own measure callback, so the box a click lands
  in is the box that was drawn. The cost is one wrap per pointer move over a
  paragraph that has a link; `HasLink` makes that cost zero for the ones that do
  not.
- **Chart data is a child element, so a chart needs no Go.** A design had no way
  to hold a list of numbers, so every chart was filled from code. `ChartSeries`
  is the list: `categories` carries the labels and one child per series carries
  `values`, a comma-separated string, because the language has no list literal
  and inventing one for charts alone would be a parser feature with a narrower
  use than the element. The child is data, not a node — the builder turns it into
  `Series` and detaches it, exactly as a RichText's runs are turned into spans —
  so layout, paint and id lookup never see it. A number that does not parse is a
  diagnostic from the checker, not a bar of zero: the string type would otherwise
  hide the mistake.
- **A chart's colour role is resolved in paint, not copied at build.** `Series`
  gains `ColorRole` for the same reason `Span` did: the child is gone when the
  series is drawn, and a colour copied then would not follow a theme change. The
  painter asks the scheme, so `color: tertiary` on a series reads like any other
  role.
- **A chart's colours are two properties and a list, not five.** Every label a
  chart writes shares one role, so `textColor` covers the ticks, categories,
  values, legend and the gauge's number; the lines and rings share `gridColor`.
  Splitting them per part would be five cells a design almost never sets
  differently. Both are ordinary colour cells, so a role follows the scheme
  through the tree's own colour pass. A per-slice list is a string of colours and
  roles (`colors: "primary, #c62828"`), parsed by the checker and stored as a
  literal slice beside a role slice, because the colour pass resolves one cell
  and a list has no cell of its own; the painter asks the scheme per entry.
- **A list is a value, not a string of commas.** Chart data first took
  `values: "12, 18, 9"`, which made the checker parse a string to find a typo and
  made a colour list the one place a role could not be written the way the rest
  of the language writes it. `[42, 27, 18]` gives the parser the items: the
  printer keeps them on one line, the checker reads each one by the property's
  own element type, and a colour list takes a `theme.` reference like any other
  colour. The parser has no other list to spend, so it is one more value kind and
  nothing else changes.
- **A role in a list keeps its namespace.** A single colour property accepts
  `primary` and `theme.primary`, because one value leaves no doubt. In a list a
  bare word is a CSS colour name (`red`, `rebeccapurple`), so `[primary]` would
  be ambiguous; the checker rejects it with the form to write instead of guessing
  between two meanings.
- **A list item may be an expression, so the cell is re-read rather than
  written once.** `colors: [bridge.brand, #c62828]` names a value the app sets,
  and a list is only as static as its items: one item that is an expression makes
  the whole property an expression, which the frame loop resolves and the chart
  rebuilds its data from. A list of literals never enters that path, so the
  common case costs what it did. An unchanged rebuild is compared and dropped, so
  a per-frame pass does not relayout a chart that did not move.
- **A chart keeps its series children after the build.** They were detached,
  which is what makes them data rather than nodes, but a cell that reads a bridge
  variable has to be readable later. `Chart.sources` holds them, and
  `syncData` is the one reader, so the build path and the frame path produce the
  same data. `SetData` still replaces the copy for an app whose numbers come from
  Go.
- **A role in a list is resolved by the colour pass, not by paint.** Paint has
  the scheme and can resolve `theme.`, but a custom colour lives on the window, so
  the pass that already resolves every other role writes the list's roles into
  the series as well. That is what makes `customColor.brand` in a slice list
  follow `SetCustomColor` like a colour property does.
- **A video's bar defaults to white, an audio's to the scheme.** The bar is drawn
  over the picture with a dark scrim in both schemes, and the light theme's
  `onSurface` is near-black: white is the only default that reads on any frame.
  An audio player's bar is a surface of its own, so it keeps the scheme's ink.
- **A multi-line string is `!"…"!`, dedented by the closing line's indent.** A
  document in a `.goi` file needs real line breaks, and escapes make a paragraph
  unreadable. The delimiters cannot collide with a one-line string, and the
  dedent rule uses the whitespace the closing delimiter's line starts with,
  rather than the smallest indent of the block: the first line follows `!"` on
  the property's own line, so it has no indent to take part in a minimum, and a
  line indented deeper keeps its extra indent, which is what a nested markdown
  list is. Nothing is unescaped in the form, because a document is not source
  code; goifmt writes any value with a line break back this way and puts its own
  indentation in front of each line, so a re-read strips exactly that.
- **A block string lines up under its own first character.** Writing the
  continuation lines one level under the property put them left of the first line
  whenever the property name is short (`text: !"#` starts eight columns after the
  indentation, a tab-indented body at four), which reads as a hanging block rather
  than one document. goifmt pads each continuation line with the indentation plus
  the value column plus the two characters of `!"`, so every line starts where
  the first line's text does. The alignment is plain spaces after the tabs, which
  matters because the reader strips the closing line's indentation and only
  whitespace can be stripped.
- **A wavy progress is a ribbon, and the layout knows it.** `variant: wavy` draws
  the active part as a sine sampled into the same rounded segments the charts use,
  because the renderer has no path op: a ribbon is a polyline with round caps, and
  a ring's ribbon is the same polyline bent around the centre, its radius pulsing
  with the angle. The bar needs height the flat 4dp line did not, so
  `m3.MetricsFor` reads the variant and reserves 16dp; a design that pins its own
  height keeps it, and the wave scales down to fit rather than drawing outside the
  box. The stop indicator dot is drawn in both variants: it is what says where a
  determinate bar's scale ends.
- **A progress stroke is a property, and a wavy one moves with the window's
  clock.** `thickness` sizes the stroke and the layout reads it, because a
  thicker line — and a ribbon, which is 1.75 times its stroke — is a taller box,
  not just a different paint. A box the design pins smaller wins, so the wave
  scales down instead of drawing outside the space layout gave it.
  The wave's phase comes from `List.Clock`, which the driver advances with the
  frames; paint reports that it drew something that moves, and the loop asks for
  the next frame from that rather than from a walk over the tree. A hidden wavy
  bar paints nothing, so an idle page still sleeps — the animation costs what it
  shows.
- **The track is the part that is left, not a line under the progress.** A
  progress bar that painted a full track first and the value over it showed the
  light colour through the gap between the rounded ends of the filled part, and a
  ring showed it under the arc. Both now draw the track only where the value is
  not, with a gap the width of the stroke at each end, so the two never touch and
  nothing runs under the arc. An arc's sweep is a straight radial cut in the
  shader, so its soft ends are round caps drawn at the band's centreline; without
  them a ring end read as a corner. The stop indicator keeps its own small gap
  from the track's end.
- **Multisampling is a frame target, not a shader trick.** Every shape is a quad
  with a signed distance, so its own edge is already faded over a pixel; MSAA
  takes the last stair-step off the corners the distance cannot round, such as
  the join of two quads. Four samples is the default because WebGPU guarantees it
  for a renderable format, and a count the device refuses falls back to four and
  then to none. A blurred backdrop's offscreen scene stays single-sample: it is
  blurred before it is sampled, and a multi-pass target that resolves between
  passes is where the backend proved fragile.
- **A curve is sampled for the pixels it lands on.** The step is a device-pixel
  length, not a count: two device pixels of chord for a spline and two of arc for
  a ribbon, with a floor so a short span still bends smoothly and a cap so one
  huge chart cannot flood the display list. paint learns the device scale from
  the driver, the way it learns the clock, so the same design is smooth at 1x and
  2x instead of being twice as coarse on the sharper panel.
- **An over-large radius is clamped where the shape is built.** CSS treats a
  radius past half the box as a circle; the distance field does not, and returned
  "outside" for every fragment. Both the op and the shader clamp, so a design's
  `radius: 999` circle draws and a tool reading the list sees the real radius.
- **An upright shape snaps to the pixel grid; a turned one does not.** Snapping
  is what keeps a border crisp, but a chart draws a curve as dozens of small
  turned quads whose joins live at subpixels. Snapping each one rounded its
  rectangle back to whole pixels and the spline read as a staircase, so a
  rotated fill keeps its exact box and the distance field fades its own edge.
- **`size` is a shorthand, not a cell.** One number writes width and height,
  because most boxes are square and two lines for one decision reads worse. It
  owns no cell: writing it writes both axes, reading it gives the width, and a
  later `width` or `height` moves only the axis it names. It replaced an enum of
  the same name (sm/md/lg) that only a few components' metrics read and that
  everybody else ignored, so the language has one `size` and it means a number.
- **The loading indicator is a polar signed distance, not a bitmap.** The M3
  shape turns while morphing from its twelve-lobed star to a rounded square,
  squeezes into a pill and comes back; drawing it from a distance field keeps it
  sharp at any size and display scale, needs one quad a frame and no atlas, and
  lets the design tint it with `color`. The gallery's SVG was the reference for
  the motion, not the implementation: morphing 200 lines of path per frame would
  have cost a rasterization a frame and blurred at large sizes. The radius is a
  blend of a cosine star and a superellipse, because a star blended with a circle
  cannot give the square's flat sides, and a four-lobed cosine reads as a clover
  rather than a square.
- **A colour variable always names its namespace.** A shadow colour and a
  gradient stop have no property type to tell a role from a literal, so
  `theme.primary` and `customColor.brand` are the only spellings for a variable;
  a bare word is a CSS colour name. That is also why a custom colour may reuse a
  scheme role's name: `theme.primary` and `customColor.primary` are two
  different values in different namespaces, so nothing has to be reserved.
- **A gradient keeps its unresolved stops on the node.** A stop that names a
  colour stores the namespace and name beside the pixel value, and the same
  resolver that rewrites colour cells rewrites those stops, so a theme switch or
  a changed custom colour recolours a gradient without re-parsing its string.
- **A slot is written once, and its fill carries elements only.** The same passed
  children cannot land in two places in one tree, and a passed child with an `id`
  would be declared twice, so a repeated `$name` is an error. A fill is a wrapper
  with children; a property on it, or a bare marker at a call with no fragment
  above it, would pass nothing, so both are diagnostics instead of silent holes.
  A bare slot inside a nested fragment call forwards the enclosing fragment's
  slot under the same name; `$name { … }` there is the inner call's own argument
  and is left alone.
- **A resolved element is never resolved again.** Expansion used to walk the
  whole body with the fragment's import aliases, including the children the
  caller passed in, so a child named like one of those aliases (a `Card`
  component beside `import Card "./Card.goi"`) was read as a second fragment
  call. Elements now carry a `Resolved` mark once the loader has expanded them,
  and later passes copy them untouched, which is what "a child resolves its
  imports in the file it was written in" needs.
- **A component's box can be the design's.** Button and TextField draw their
  fill, border and radius from the variant by default, but when the design sets
  `background`, a border, a radius or a `color`, those win: the variant is a
  starting point, not a wall. A design border also replaces the focus colour,
  because the design chose the look; a filled field with a design border or
  radius drops the M3 bottom indicator, which would otherwise cut across the
  rounded corners.
- **A gesture is a press, not a click.** GestureDetector arms on the press and
  turns it into a long press (500ms inside an 8dp slop), a pan (leaving the
  slop), or a tap; a pan carries only deltas so a handler adds them, and a
  long press or a double tap suppresses the click that would otherwise run the
  same action twice. A pan owns the gesture, so a scroll area under the
  detector does not also scroll.
- **A progress ring centres its children.** The ring is a container now, and a
  child keeps its own size in the middle instead of filling the box, because the
  usual child is a percentage or an icon that would look wrong stretched to the
  stroke. A child that declares 100% still fills.
- **A player's chrome is the design's to paint.** `surfaceColor` is the bar's
  background and, on a video, the loading area, used exactly as written so an
  `#rrggbbaa` value keeps its own translucency; unset keeps the theme's scrim or
  container. The spinner's small plate stays the scheme scrim rather than the
  surface, because its job is to keep the ring readable on any picture.
- **One `variant` styles a player's scrubber and its loading ring.** They are the
  same design decision — plain or a ribbon — so one property carries both, and
  the same for `color`: the played part, its handle and the ring are one accent.
  Splitting them would double the vocabulary for no gain.
- **A wavy seekbar waves only what has played, and only while it plays.** The
  ribbon is the part already heard or watched; the part still ahead stays a dim
  flat track, and a paused or stopped player falls back to the normal bar. The
  wave travels while playing, because the bar is showing a process that is still
  running. The ribbon stands alone — no dim fill runs under it — and in every
  state, playing or not, the dark part stops at the handle and the track starts
  after a 6dp gap, which is the slider's own rule and the wavy progress's. The
  handle is the slider's slim pill rather than a dot, and dragging it updates the
  position on the pointer with the decoder seeked once on release, so a drag does
  not reopen the file at every step. Its hit strip grows to the wave's height so
  the crests are as pressable as the flat track, and the flat bar inside that
  strip stays 4dp tall.
- **A loading video turns a ring in the middle.** The placeholder wash alone read
  as a still frame, especially on a live stream that stalls between segments, so
  the video draws an indeterminate circular-progress arc (270°, one turn per
  1.1s) over the picture while the probe or the decoder is waiting. It is white,
  like the rest of the video chrome, and asks for frames so it keeps turning
  when no media frame arrives.
- **A time picker is 12-hour with AM/PM, and its two variants share one model.**
  The old 24-hour two-ring dial could not show AM/PM, which is what the M3
  picker's header is for, and a "dial" and an "input" that behave differently
  would need two sets of state. Both variants read and write one 24-hour
  `HH:MM`; the dial shows a single 12-hour ring and the switch moves the value
  by twelve hours. The corner icon flips the variant, so a design can start on
  either. Cancel and OK are events (`onCancel`, `onSubmit`) rather than
  behaviour, because whether a picker is a dialog is the app's decision.
- **A picker's variant is a layout change, and its typing needs the platform's
  text input.** The two variants have different sizes, so a shared variant cell
  marked for repaint left the card at its old height when the icon switched it;
  a TimePicker's cell is built as layout dirt. The input variant also takes
  digits from the platform's text path, so a focused picker turns the text input
  on anchored to its active field, the same way a text field does — otherwise a
  browser types into nothing and SDL never starts text input.
- **A time picker's hour format is a display choice, not a value.** The stored
  time stays 24-hour `HH:MM`, so `hourFormat: 24` only hides the AM/PM switch,
  changes the spelling and gives the dial its second ring. The chip on the action
  row is both the label of the current clock and its switch, which keeps the
  visual toggle out of the header the design is using for the time itself.
- **The minute dial is continuous, and picking minutes sticks.** A five-minute
  grid cannot express 13, so the ring maps its full sixty positions and the
  picked circle rides the hand's exact angle while the label under it steps
  aside. The dial is dragged from the press rather than clicked once, and a
  minute pick leaves the minutes active: only an hour pick hands over, never
  back. A dial change reports through `onSubmit` like any value change; `onOK`
  is the explicit confirmation and stays with the button and Enter.
- **A text field's filters are one property, and the mask owns its literals.**
  `type` names three classes or spells the exact character set, so a hex field
  and a numeric one use the same property instead of an extra `chars` option.
  `mask` keeps its literals in the value (`(555) 123-4567`): that is what the
  field shows and what `onEdit` reports, and it lets backspace skip punctuation
  instead of deleting characters one byte at a time. The filters run in `tree`
  over the text and caret, not in paint, so pasted and IME-committed text takes
  the same path as a keystroke; a starting `text` is left as written.
- **A colour picker is a saturation/value square, a hue bar and an alpha bar,
  and its value is a hex string.** M3 defines no colour picker, so the controls
  follow the pickers that do exist: a card with a label, a preview and a value
  the component owns. Saturation and value share one square instead of two
  sliders because they are one choice; hue stays separate because it is what
  survives when the value is black or grey, and the HSV is kept beside the hex
  so dragging value to zero does not reset the hue. Opacity gets its own bar
  because it is independent of all three, and a checkerboard is the only
  truthful backdrop for it. The value is `#rrggbb`, or `#rrggbbaa` when
  translucent, in `text`, the same string `DatePicker` and `TimePicker` use, so
  `onEdit` and `onSubmit` carry a string a design can print.
- **The colour picker's hex field edits the same text the square does, and the
  actions are events.** The field is not a second value: it writes `text` and
  the square reads it, so a pick and a typed hex converge. Its characters are
  filtered to `#` and hex digits while it is focused, but the text stays exactly
  what was typed until OK or blur, when it is normalized to `#rrggbb` or
  `#rrggbbaa`; a partial
  value never reaches the app through `onEdit`, and an unparseable one falls
  back to the last colour that parsed. Cancel and OK follow the time picker:
  they report the current value rather than deciding whether to revert, which
  stays the app's call.
- **A map's overlays are children, and its camera is two properties.** `Geom`,
  `Path` and `Point` are elements, so an API's polygons come from a loop and the
  design carries no geometry JSON string; one `Geom` is one polygon, its `data`
  a list of `[lon, lat]` pairs. A `Path` takes the same shape, which needed one
  new list element type (`TypeCoords`) rather than a second parallel property
  system; the expression layer converts nested slices to nested list literals,
  so an API's `[][]float64` reaches both. `center` and
  `zoom` are what the pointer writes, so `View` needs no separate state and a
  design that binds either keeps working; `bbox` is four numbers that fit the
  view when the box or the viewport changes, not a third camera value. Overlays
  are drawn as one thin rounded quad per segment turned about its midpoint
  because the display list has no path primitive, and adding one for a boundary
  would have meant a new shader and a new instance kind. A polygon fill is a
  raster mask baked once in Mercator space and drawn through the same bitmap
  path, so panning only moves its quad and the display list still has one
  primitive fewer. Tiles live in the image cache and the node, not in a second
  GPU path, so a map is one more consumer of the bitmap atlas.
- **A bridge slice can feed a list property.** A loop already walks a bridge
  list, but a `Geom`'s `data` needs the whole slice as one value. `exprLiteral`
  now turns any slice or fixed array into a list literal, and `normalizeData`
  accepts one, so `data: g.Data` and `coordinate: bridge.Marker` work without an
  `Instantiate` dance. A slice of structs still fails to normalize, which keeps
  a ticket list a loop-only value rather than a property value. A loop row's
  field goes through the same `normalizeData`, not the scalar-only `normalize`,
  or a nested coordinate field would read as missing and the Geom would stay
  empty.
- **A marker is positioned when it paints, not when it lays out.** A Point knows
  its coordinate, but the camera changes every frame, so layout gives it the
  size of its children and the painter shifts the subtree to the projected
  pixel; hit-testing applies the same shift. This keeps the map's overlays out
  of the layout engine's flow and needs no absolute-position variant of it.
- **Map gestures follow the platform, except the wheel.** A double click zooms
  one level around the click, a pinch applies SDL's relative scale, and both
  respect `disableZoom`. SDL's pinch event carries no position, so the pointer is
  the anchor; a trackpad gesture is aimed there. The wheel is reversed from page
  scrolling on purpose: the map zooms in when the wheel rolls away from the user.
  `reverseTileColors` is a shader switch rather than a decode-time inversion, so
  one cached tile serves both schemes and the atlas does not hold two copies.
- **The default tile endpoint sends an identifying User-Agent.** OpenStreetMap
  refuses an anonymous client with a 403 "blocked" tile, which is what a stock
  Go request looks like; the image fetch now names goi. The policy's other
  requirements are in the code: the credit line is drawn unless cleared, only
  two downloads run at a time, results are cached, and the docs point production
  traffic at the app's own tile server.
- **A bitmap's own corner radius is not its clip radius.** The image renderer
  used `ClipRadius` for both, which is invisible for a picture clipped to its own
  box but wrong for a map: every tile carried the map's 16dp radius, and four
  cut corners meeting at a grid point left a star-shaped hole showing the map
  background underneath. The bitmap branch now reads the op's `Radius`, while
  `ClipRadius` stays the rounded clip; `paintBitmap` sets both for an image and
  the map sets only the clip.
- **A loop's rows keep the slot the loop was declared in.** `fillEach` appended
  every refill at the end of the parent's child list. A loop that was empty when
  the tree was built and filled later therefore put its rows above a sibling
  written after it — a map's polygons covered the Point marker that followed
  them. The block now remembers its index and refill moves the new rows back to
  it, so source order is paint order whether the list arrives at build time or
  from `SetData`.
- **The image atlas holds the current frame, not every image it ever saw.**
  Regions were permanent, and map tiles from every zoom filled the 4096 texture;
  later tiles were packed at half size (the whole map went blurry) and a linear
  sample at a region's edge reached the neighbouring atlas entry (a dark line on
  every tile boundary). `prepare` now counts the frame's new keys and, once the
  accumulated regions pass a soft cap, clears the atlas and repacks the current
  display list, which also releases the old `img.Data` pointers. Atlas UVs are
  inset half a texel so the sampler cannot read outside its own region.
- **A component's built-in surface is not a shield against the common box.**
  Every component painted its own M3 container, so `background`, `radius` and
  `borderColor` were silently ignored except on Button and TextField. Paint now
  treats the first full-box fill a component emitted as that surface: it takes
  the design's colour, gradient and radius, and the design border is drawn after
  the children, because a border belongs on top of the content and not on the
  surface underneath it. A control that paints only a small part of its box
  (Switch, Checkbox, Slider) gets the background behind its content instead, and
  nothing changes when the design sets none of these. A border declared on the
  design therefore also stops the component drawing its own, which is what
  Button and TextField already did; their duplicate side-border pass went away.
  An auto-sized component now adds its `padding` to the size the M3 metrics
  report, so a padded control grows the way a padded Text does instead of
  ignoring the property.
- **A list is a loop, not a cloned prototype.** `template` marked a hidden row
  that `ui.Fill`/`ui.Instantiate` copied, which meant a design carried a node the
  app then had to keep in sync. Both calls and the property are gone: a list is a
  `for … range` over a bridge slice, `ui.SetData` rebuilds it, and a one-row list
  is a loop over a one item slice. `Tree.Remove` and the id-scoped `Find` stay,
  because a node still needs to leave a tree and a row's scoped ids still need to
  be reachable.
- **A built-in component can declare a child slot.** `Popover` writes its panel
  as `$popover { … }`, the same shape a fragment uses, but the asset loader keeps
  it instead of filling it: the tree builder turns the slot into a Column panel,
  which stays an ordinary child so paint and hit-testing reach it. The slot may
  sit directly under the component or inside a control block, where the panel
  follows that arm's visibility like any other child built there; reusing the
  fragment syntax is what keeps one reservation (`$name`) rather than a second
  spelling for the same idea.
- **A popover's panel is out of the flow.** The component's own box is the
  anchor, so `width`, `background` and `borderColor` style the button row and not
  the floating surface. Layout hangs the panel 8dp under the anchor and lines it
  up with `align` against the anchor's box, not the popover's, because a design
  that sets an explicit box still means its children. It is always visible (no
  left-over state to carry), and the ordinary `if` inside the slot, or around
  it, is how a design shows it sometimes. The panel is an overlay for the two
  things layout cannot express: paint and hit-testing lift its branch above the
  siblings written after it, and give it the window as its clip, so an ancestor
  that clips its children does not cut the surface. Those two passes ask
  `PanelShift` for the final box, which flips the panel above the anchor when it
  would leave the bottom and slides it in from the side; layout keeps the
  preferred box, so a flipped panel is a paint-time move rather than a second
  layout pass.
- **A click outside is a press on the page, not on the element.** `onClickOutside`
  fires on the primary press, so a panel dismisses before the control under the
  pointer acts, and the element's own subtree counts as inside, which is what
  makes a popover's floating panel part of it. A popover whose panel is hidden
  reports nothing, so a design that keeps the node mounted while its panel is
  closed does not see every press. Targets are collected before any handler runs,
  so one that rebuilds a list cannot change the walk that found it.
- **The pointer's enter and leave are the difference between two hit chains.**
  A `GestureDetector` needs `onMouseEnter`/`Move`/`Leave` without the input layer
  keeping a per-node hover table: each move walks the hit node's ancestors for
  detectors, compares that chain with the one from the previous move, and emits
  leave for what dropped, enter for what arrived and a move for the rest. Hot
  reload drops the chain, or the first move would send a leave to a detector the
  old tree owned and run a handler against the tree that is gone.
- **A minimal app should not pay for the emoji font it never draws.** Noto Color
  Emoji is 10.7 MB of the binary and used to parse at startup, which cost ~11 MB
  of heap plus the font's file pages before the first frame. The parse now waits
  for the first rune that needs it (a `sync.Once` in `EmojiFace`), and the
  documented `noemoji` tag leaves the file out entirely. Lazy is the default
  because emoji support must not silently disappear; the tag is for an app that
  knows it has none.
- **A 12-megapixel photo is not a 12-megapixel UI.** Decoding stored the source
  resolution as RGBA forever, so one 4288x2848 JPEG held 49 MB in a 400dp box.
  Decode now caps the longest side at 2048 px, and the decoded cache is a byte
  budget (64 MB) with an LRU: the oldest picture leaves, and the element showing
  it reloads when it returns. A picture that is on screen is pinned, or a page
  that needs more than the budget would reload every frame. The image, map-tile
  and rasterized-SVG caches each have their own budget, and the video player's
  frame queue is 16 MB (32 live) instead of 64/96, configurable on the app.
- **A live picture is paced by its input, not by the whole playlist.** An HLS
  playlist publishes a segment at a time, so ffmpeg read the whole backlog as
  fast as the network allowed, filled the byte-capped queue in a fraction of a
  second and then froze until the next refresh while the sound kept real time.
  A live network source now gets `-re`, which paces the decoder at the stream's
  own rate. The queue-depth clock also targets the queue it actually has: the
  three-second reserve is capped at half the byte budget, because at 720p the
  32 MB live buffer holds well under a second. Without that cap every depth read
  as "behind" and the picture played at 1.5x the frame period, two-thirds speed.
- **The first frame and the first sample start together.** Audio and video are two
  ffmpeg processes, and the one that opens first used to play first: the sound ran
  while the picture was still decoding on some streams, and the picture showed
  while the sound was still connecting on others, so every channel had its own
  constant offset in either direction. The device now opens paused for a video
  with sound; the audio pump queues into it, and the first frame waits for the
  queue to hold at least one chunk. Showing that frame resumes the device, so both
  read from the same starting position at the same moment. The device queues while
  paused, so the lead it needs is still there when playback starts. A feed whose
  pump stops, or a video the probe called video but that delivers no frame for
  five seconds, releases the sound alone rather than staying silent.
- **A live decoder that stops delivering is reopened.** The video and audio are
  separate connections, so a video segment fetch can hang without closing the
  socket while the audio keeps playing: the picture froze for minutes with an
  empty frame queue and the pump blocked in a read that had no deadline. A live
  decoder now sets a twenty-second read deadline before each read. A read that
  produces nothing fails with a stalled error, the pump reopens the decoder after
  its usual second, and the picture resumes. The deadline is per read and has to
  outlast a healthy HLS gap: segments can be ten seconds long, and a five-second
  deadline killed decoders that were merely waiting for the next segment,
  restarting them behind the live edge. Twenty seconds covers the common target
  durations.
- **A stalled HTTP fetch is ffmpeg's job before it is the player's.** The
  decoder hung on segment requests that kept the socket open without sending
  data: `-reconnect` never fired, the frame queue drained and the picture froze
  until the five-second process deadline killed the decoder. HTTP(S) inputs now
  run with `-http_persistent 0`, so a server that drops keep-alive cannot wedge a
  reused connection, and `-rw_timeout 10s`, so an idle read fails inside ffmpeg
  where its reconnect options handle it. The process deadline stays as a
  backstop, but on a ten-second-segment feed the player now rides a network dip
  without restarting behind the live edge.
- **A live picture follows the sound, not the frame queue.** Two separate
  decoders have no shared PTS, so the video clock used to chase the queue depth:
  after a dip it played faster while the audio kept real time, and the picture
  drifted late. The audio device is now the master clock (bytes queued minus
  bytes still held), frames are shown when the sound reaches their content time,
  and past a 300 ms drift guard stale frames are dropped to rejoin the sound.
  Queue depth is only the soundless fallback's pace, not the rate of a feed with
  sound.
- **A live video with sound decodes both from one ffmpeg process.** Separate
  audio and video decoders meant two connections, two live starts and two
  reconnect schedules, so a dip could leave the sound ahead of the picture no
  matter how the video was paced. The live player now starts one ffmpeg process
  with both raw outputs, so demuxing and packet order share one timeline and a
  drop reopens both together from the same live edge. ffmpeg has only one
  stdout, so the two output pipes are loopback TCP connections (`internal/media/av.go`);
  the video queue still provides backpressure, keeping decoder lead bounded
  instead of letting the process run ahead into an unbounded buffer. iOS keeps
  AVFoundation's separate readers, and recorded files keep the split decoders.
- **Live quality is a full frame cushion with uniform frame times.** The 32 MB
  live frame budget held only ~0.3 s at 720p, so a normal HLS segment fetch or
  decoder pause starved the picture even on a fast connection; the live budget
  is now 256 MB (~2.9 s at 720p, the full four seconds at lower resolutions),
  enough to cover a slow next-segment open. The combined live decoder also lets
  that bounded queue pace ffmpeg instead of `-re`: wall-clock pacing only filled
  half the cushion and broke on segment refresh jitter. A live `fps` filter
  resamples picture timestamps to the nominal rate so a stream advertising
  25 fps but delivering 23.5 cannot advance its frame clock faster than the
  sound and stutter when the queue empties.
- **A live HLS feed starts two segments back, not three.** ffmpeg's
  `-live_start_index -3` started video one segment earlier than audio on
  playlists whose audio packets precede video timestamps at each segment
  boundary (Harbor's 6-second segments): video queued six seconds ahead, the
  bounded video output blocked ffmpeg before it wrote enough audio, the sound
  device drained, and the picture froze after half a second. `-2` starts both
  streams on the same segment and still keeps a two-segment backlog ahead of the
  live edge.
- **Startup does not wait for a full live cushion.** The first frame used to
  wait for the half-queue reserve (seconds at lower resolutions), and the probe
  decoded half a second of output after ffmpeg had already printed the stream
  banner. The first frame now starts after a quarter second of picture while
  the queue keeps filling, the probe uses `-t 0` with a short analyze window,
  and network inputs analyze/probe one to one-and-a-half seconds instead of
  ffmpeg's five, cutting channel-switch loading from several seconds.
- **Stopping a player kills its decoder instead of waiting for the read
  deadline.** Channel switches close the old player on the UI goroutine, and a
  live decoder blocked in a network read kept that goroutine waiting up to the
  twenty-second stall bound, freezing the window. A watcher closes the active
  ffmpeg decoder as soon as the player's stop channel fires, so the blocked read
  returns and the new channel starts at once. iOS keeps the old path because
  AVFoundation's reader is not safe to close from another goroutine.
- **The atlases and the per-node tables start where the app is, not where it
  could end up.** The image atlas began at 2048² (16 MB of pixels plus the GPU
  copy) even in an app with no pictures; it now starts at 512² and grows, the
  same way the text atlas already did. A node's property table is one exact
  allocation instead of append growth (69 cells fitted in a 135-cell slice), and
  the enum lists it points at are shared per kind rather than copied per node.
  The table is still per node, because a cell belongs to its node; sharing the
  metadata would be the next step if a design ever needs it.
- **The platform is purego; cgo is gone.** The cgo shim over SDL3 was the only
  cgo in the tree, and it forced a C toolchain with SDL headers on every build
  machine, the external linker, and the `-ldflags=-linkmode=internal` rule on
  Linux. `Zyko0/go-sdl3` (purego) now backs every port: SDL3 is loaded at
  runtime, so the build needs no C compiler or development files and the only
  requirement is the runtime library. `CGO_ENABLED=0` and `-tags nofakecgo` are
  mandatory because purego and goffi each ship a fake C runtime; the tag lets
  goffi use purego's copy. The `sdl_shim.c` event union and its C translation are
  gone too: the purego path maps SDL's event union directly. The clipboard can be
  reached before a window exists (a test, or a copy before the first frame), so
  it loads the library on demand and no-ops when the machine has no SDL. The
  loader does not search every install prefix (macOS never looks in
  `/opt/homebrew/lib`), so `platform` resolves the absolute library path through
  the same directories `goi doctor` checks, plus `GOI_SDL3_PATH`; the bare
  soname stays the last resort.
- **A slot is declared bare, and only an instance put braces on it.** Both forms
  used to mean "declare": `$children` and `$children {}`. That made one shape
  serve two purposes, and the loader had to guess whether an empty body was a
  marker or a fill that passed nothing. Braces now always mean a fill, so the
  parser can drop the `p.slot` guess, the loader reports the braced form in a
  fragment body with the bare one as its hint, and goifmt can print a slot
  without inventing an empty body. The old form is an error, not a warning,
  because a silently empty slot is the bug the rule prevents.
- **`len($slot)` is resolved while the fragment is instantiated, not per frame.**
  What an instance passes to a slot is fixed structure: it cannot change without
  the tree around it changing too. The loader counts the fill's direct elements
  and replaces the call with a number literal before props are substituted, so
  the tree and the expression evaluator never learn a new value kind beyond the
  `SlotRef` the parser makes for the call. A preview of a fragment has no caller,
  so every slot reads `0` and the `if len($children) > 0` guard collapses to a
  hidden arm instead of erroring. Lexical order matters: substituting before
  props keeps a caller's `len($slot)` in a prop value reading the caller's slot.
- **Tweens chain, and `Stop` is a method.** `Tween`/`Animate` returned a
  `func()`, which cannot also be a builder, so chaining would have needed a
  second function (`app.Sequence(steps...)`) beside the first. Returning
  `*ui.Tween` instead gives `Then` and `Stop` one object: a step list advanced by
  the frame clock, starting each leg where the last was due to end so a chain
  does not drift. It is a small API break (`stop()` becomes `stop.Stop()`), taken
  while the module is `v0.x`.
- **A skeleton's highlight is derived, not a theme role.** No colour role is
  lighter than the surface in both schemes (`surfaceContainerHigh` is lighter in
  light and darker in dark), so a role-based default would shimmer the wrong way
  in one of them. The default is the block lifted towards white by a step that
  depends on the scheme; `highlight:` still takes a role when an app wants one.
  The sweep is a clipped gradient op moved by the frame clock, so it needs no
  timer, no goroutine and no new shader shape, and `animated: false` leaves one
  plain block.
- **Scroll snapping follows the container's axis, not a suffix.** CSS spells the
  container side `scroll-snap-type: x mandatory` and the child side
  `scroll-snap-align: start`, because a CSS scroll box can scroll both ways. A
  goi container already knows: a Column scrolls vertically, a Row and a Carousel
  sideways, a Table both (its vertical axis is the page's), so the properties are
  `scrollSnapType`, `scrollSnapStop` and `scrollPadding` on the container and
  `scrollSnapAlign` on the child, with no `x`/`y`. That also makes snapping a
  common property pair rather than a component feature: any node that scrolls
  snaps, and `scrollSnapAlign` on a child of a non-scrolling parent is inert.
  The targets are the direct children's bounds — start, center or end inset by
  scrollPadding — which is the geometry layout already produced, so no second
  pass and no per-frame cost. Only the settle animates, and it is the
  interactor's own 180ms ease rather than a Prop tween, because the offset is
  not a property a design can write.
- **A notch moves one snap point; a hand scrolls freely and settles.** Snapping
  every wheel notch to the *nearest* point would undo the notch (the step is
  smaller than the gap), and letting a mandatory container scroll freely would
  leave it between points. So a notched wheel takes `SnapNext` in the direction
  it turned, while a touchpad, a drag and a thumb release move the offset
  directly and settle with `SnapOffset` when they end. `proximity` uses the same
  settle and ignores a point further than a quarter of the frame away, which is
  the "a hint, not a clamp" reading of the CSS value. `scrollSnapStop: stop`
  caps a fling at the first point past the gesture's start, which is what CSS
  `scroll-snap-stop: always` does for a fling.
- **A popover panel escapes its holder, not its scroller.** The panel is an
  overlay: it is not cut by the card or the box it was written in, and it paints
  above later siblings. That used to mean the window was its only clip, which
  also let it escape a scrolling ancestor: a popover at the end of a long column
  drew its panel over the page before the anchor was anywhere on screen. Paint
  and hit-testing now carry the intersection of the scrolling ancestors'
  viewports (the list keeps it as it walks) and use that for the panel, so the
  panel moves with its anchor, is cut at the scroller's frame, and is gone when
  the anchor is scrolled out. A non-scrolling ancestor still does not cut it,
  which is what keeps a menu inside a raised card usable. The flip and the
  window clamp are skipped while the anchor itself is outside that viewport:
  clamping there would drag a sliver of the panel back on screen with nothing
  to point at.
- **`expand` is a node method with an optional bool.** The split button and the
  FAB menu already carry an `expanded` cell, and the gallery was written as if
  `id.expand()` existed, so the method completes that pair instead of adding a
  second state: `expand(true)` and `expand(false)` set it, and a bare `expand()`
  toggles, which is what one button that opens and closes itself wants. It
  writes through `SetPropBool`, the typed cell, so the write marks the tree dirty
  like a `Set` from Go; the literal path used at build time deliberately does
  not. The checker accepts the method only on an element whose kind declares
  `expanded`, so `plain.expand(true)` on a Button is reported rather than
  silently doing nothing, and a literal argument that is not a bool is reported
  while an expression is left to run time. No argument at all means toggle,
  rather than an error, because the alternative is two methods for one switch.
- **The split button's menu icon is a property, not a sketch.** The trailing
  segment used to draw `arrow_drop_down` unconditionally. It now reads
  `trailingIcon`, the same name every other component uses for its end icon, and
  falls back to the M3 arrow. The open state is drawn by the design
  (`trailingIcon: split.expanded ? arrow_upward : arrow_downward`), which keeps
  the component free of a second icon property and lets any icon pair work.
- **A reload puts the reader back where they were.** Scroll offsets live on the
  node, so rebuilding the tree from the file dropped every position to the top on
  each save, which is the one thing an editor loop cannot afford. `carryScroll`
  snapshots the offset of every scrolling node before the swap and restores it
  after: by `id` when the node has one, because an inserted sibling should not
  move the match, and by its index path otherwise, because a scroller nobody
  named is still a scroller. A node the new file no longer scrolls, or no longer
  has, takes nothing; the restored value is clamped on read like any other, so a
  shorter page shows its end rather than a blank. It runs before `Bind`, so a
  Bind that scrolls somewhere on purpose still wins.
- **An explicit zIndex outranks a floating branch.** A popover panel is an
  overlay without a stacking context, so the branch that holds it is lifted above
  its later siblings by the `floats` flag — and that lift climbs every ancestor.
  A page that contains any popover therefore painted after a drawer written below
  it in the Stack, which is how the gallery's modal drawer ended up behind the
  page it covers. Sorting now compares `zIndex` first and uses `floats` only to
  break a tie, so a modal names `zIndex: 1` (and a drawer above its scrim `2`) and
  stays on top, while a panel without one still beats the siblings written after
  its host. CSS reads the same way: an absolute child with z-index auto paints at
  its tree position, and anything with a real z-index beats it.
- **One press, one cleanup path.** `MouseUp` returned early for the colour hex
  field and the time dial, and those returns skipped the deferred reset: the
  `scrollNode` a press in a scroll area sets stayed behind, so every later
  pointer move dragged the page as if the button were still down. The reset is
  `endPress` now and all three paths call it, because the state is one press's,
  not one gesture's — a picker drag owns the same fields a click does. The
  colour path had a second leak in the same place: it starts the hex field as a
  text field and never cleared it.
- **The clock's fields are a centred group, not a left column.** The hour, the
  colon and the minute were laid out from the card's padding, which left the
  24-hour clock looking off-centre once the AM/PM control was gone. The group is
  measured (hour, gap, minute, and AM/PM only on a 12-hour clock) and centred in
  the card, with the padding kept as the floor for a card narrower than the
  group. Centring the fields rather than the header row keeps the title and the
  bottom actions where they were.
- **A bar has a shape of its own.** The bar chart read the node's common `radius`
  for its corners, which meant a design could not round the bars without also
  rounding the chart's own box, and could not outline one bar at all. `barRadius`,
  `barBorderThickness` and `barBorderColor` are bar properties now. `barRadius`
  defaults to `-1`, "follow the node's radius", the same fallback `radiusTop`
  uses: a design that set `radius` for the bars keeps the look it asked for, and
  a design that wants the box square and the bars round names both. `barGap`
  separates the bars of one group and is ignored on a horizontal chart: there the
  group runs down the axis and the gap would be spacing between rows, not between
  bars, so the property would mean something else. The gap shrinks to nothing
  before it can leave a bar under a pixel, so a group always keeps its bars.
- **`scale` is a paint transform with a shader, not a layout size.** CSS `scale`
  stretches the painted element and leaves layout alone; the alternative — writing
  the factors into width and height — would move every sibling and re-wrap text,
  which is the opposite of what the property is for. The vertex shader scales the
  quad about the pivot it already rotates around, and the fragment shader keeps
  evaluating distance fields in the element's own local space, so a rounded rect's
  corners become ellipses under a non-uniform scale and glyphs stretch, exactly as
  CSS distorts them. The op carries `[x, y, flag]` because the zero value of an op
  has to stay the identity and a scale of zero is a real value; nested transforms
  multiply factors and move the inner pivot, which is exact on aligned axes and an
  approximation when a non-uniform scale meets a rotation (recorded as a shortcut
  in the code). Hit-testing stays on the layout box, like `rotate`, and the docs
  say so.

  The tree's `Scale` carries its own `Set` flag for a different zero value: a
  component is built from an empty `NodeBase` (`newComponent` fills only the cells
  it owns), so the zero `Scale` has to mean identity, or every component shrank to
  nothing while plain elements kept drawing. `scale: 0` is still expressible
  because the flag says the factors were written. Regression test:
  `TestUnscaledComponentsStayUnscaled`.
- **Text rasterizes at the density it is drawn at.** A glyph is a bitmap in the
  atlas, so a scaled element used to sample a 1x glyph at 2x and a turned one at
  an angle, and both read as blurred text. The renderer now asks the atlas for a
  face sized by the op's own scale, which puts a scaled label back on one texel
  per device pixel. A turn has no integer density: a quarter turn keeps the
  device density and the vertex shader snaps the pivot to the device grid, so the
  grid-aligned quad lands on the grid again; any other angle rasterizes at twice
  the device density and lets the sampler do the antialiasing. Text quads also no
  longer take the one-pixel growth that gives a shape's coverage fade room, and
  their UV follows the unpadded local position: stretching the glyph by that pixel
  was a second, smaller blur, and the same fix stops a transformed image from
  stretching. Ordinary axis-aligned text is unchanged. The figures are bounded at
  four times the device density so a huge zoom cannot fill the atlas.
- **A drag locks its axis.** A hand that pulls a carousel sideways also moves a
  few pixels vertically, and the scroll chain handed those to the page below: the
  carousel moved as asked and the page drifted up or down with it. The wheel has
  its own axis rule (one notch, one axis), but a drag passed both deltas. The
  gesture now picks the axis it is dominantly moving along when it passes the
  slop threshold and drops the cross-axis part for the rest of the drag, which is
  what touch scrolling does and what makes a horizontal strip feel like a strip
  rather than a hole in the page. A `Table` is the exception: it scrolls both
  ways, so a diagonal pull there is meant literally and takes both axes.
- **Every common box property has a setter, not just a getter.** `Width()` had no
  `SetWidth`, so a Go app that decided a panel's size at run time had to rebuild
  the design or reach into a `Prop[float64]` by name; the docs even documented a
  method that did not exist. The setters are on `NodeBase`, and every element
  promotes them through its embedding, so `page.SetWidth(320)` is enough.
  `SetBackground` and `SetBorderColor` clear the colour role and the gradient
  first: writing the cell alone would leave the theme resolver rewriting the role
  on the next frame, and the Go value would never show. Sizes are dp, because a
  percentage is a fact about the parent at build time; colours are literals for
  the same reason roles are design-side.
- **A loop variable is a value of its Go type, not a word.** `for i, row := range
  bridge.rows` bound the row's shape for `row.Name` but never typed `i`, so the
  checker read `bridge.onPick(i)` as an identifier and refused it where Go passes
  an int; a map's key and a scalar list's element had the same hole (a `[]string`
  element slipped through only because an identifier is accepted where a string
  is). The validator now keeps a second scope of primitive loop types beside the
  shapes: a slice's key is `int`, a map's key is its declared key type, a scalar
  element takes its element type, and a number range binds an int. `checkLiteral`
  resolves an identifier that names one of those before it treats the word as a
  literal, and reports a mismatch with the type it has, the way a reference does.
  A row stays a shape: its fields are the values, not the row itself.
- **A component with a label leads with an icon; a component that is an icon keeps
  `icon`.** `icon` meant "the glyph before the label" on thirteen kinds and "the
  glyph, full stop" on `IconButton`, `FAB`, `FABMenu`, `Switch`, `TableColumn` and
  `TableCell`, so the same word named two roles. The labelled ones take
  `leadingIcon` now, which pairs with the `trailingIcon` they already had, and the
  Go cell stays one shared field: only the property name a design writes changed.
  The rename is a break for `.goi` files, taken while the module is v0.x; the
  examples and the docs were migrated with a syntax-aware pass, not a sed, so the
  nodes that keep `icon` did not move.
- **A list row takes a body where it took an icon.** `$leading` and `$trailing` on
  `ListItem` accept any element and layout centres it in the 40dp square the icon
  occupies, so an avatar or a switch lines up with a plain row without the design
  placing it. An explicit `leadingIcon`/`trailingIcon` wins over the matching
  slot: the slot is left unlaid out (no bounds, so it neither paints nor takes a
  press) rather than hidden, which means the row keeps one icon's width in both
  cases and a Go icon change re-lays it out. Slots are not "children": the
  validator's `cannot contain child elements` check skips `$name` members so a
  leaf component can declare one.

- **A theme colour is a reference, never a bare word.** `background: surfaceContainerHigh`
  used to be accepted and stored as a role, while `theme.surfaceContainerHigh`
  was the documented form: two spellings of one thing, and the bare one reads
  like a CSS keyword. The validator now rejects an identifier in a colour
  position unless it is a CSS colour name, and a name the scheme owns gets the
  hint `write theme.<name>`; an app colour has to be `customColor.<name>`. The
  tree's fallback that stored a bare word as a role is gone with it, so the
  language and the runtime agree. This is a break for `.goi` files that used the
  bare spelling, taken while the module is v0.x; the examples, the docs and the
  tests were swept with the checker's own role list.

- **A panel is clipped by a scroller that really scrolls, not by every default
  one.** Columns scroll by default now, so a column that only wraps a `Popover`
  reports a scroll axis even though its content fits its frame. Paint and hit
  testing narrowed the panel's clip at every such ancestor, which cut the panel
  to the wrapper's 40dp box and made the gallery's popover example look dead.
  The clip is narrowed only where `ClipsChildren` agrees the box actually clips,
  which is the same condition the content uses, so a wrapper that does not
  overflow lets the panel out while a long page still cuts it. The paint and hit
  walks have the same rule, so the picture and the press agree.

- **Tabs has two variants, and the existing one is secondary.** The bar always
  had the M3 Expressive shape — icon over label, selected in the primary
  colour — but only the full-width indicator. That is the secondary tab, so it
  keeps the name and stays the default; `variant: primary` adds the taller
  64dp bar and an indicator that hugs the tab's content instead of its cell.
  The default lives in `kindDefaults`, not in the painter, so completion and the
  checker name `secondary` before a design writes it, and no existing `.goi`
  file changes shape.

- **A text field's label floats on content, placeholder or focus, and the
  outlined line is cut behind it.** The label used to float only for a value or
  focus, so a field with a placeholder kept its label in the value area, on top
  of the placeholder. The rule is now one predicate on `TextField`, shared by
  paint and the animator: text, IME composition, placeholder or focus lifts it.
  An outlined field paints its border as a fill plus a ring in three clipped
  bands when the label is on the line, so the top edge stops at each side of the
  label instead of running through it; the notch opens as the label's box
  reaches the border, not before. The travel itself is a per-field eased value
  advanced by the interactor, the way the Switch handle is, and the first frame
  adopts the design's state so loading a page does not slide every label.

- **A TextArea follows the TextField label rules, per variant.** The multiline
  field kept its label inside the box for both variants, ignored a placeholder
  until the field had focus, and started its value at the filled 34dp band even
  when outlined. The label travel and the `LabelFloats` predicate moved to
  `Component`, so one interactor tick animates both kinds and a placeholder
  lifts the label in either. `TextAreaBox` now takes the variant: outlined
  starts at the 16dp top padding and cuts its border behind the floating label,
  filled keeps the 34dp band under the label. The variant is narrowed to
  `filled`/`outlined` in componentdef, so completion and the checker stop
  offering words the painter would treat as outlined by accident.

- **A lazy image, SVG or player loads when its box enters the viewport.** The
  new `lazy` property defers the work the first frame would otherwise do: a
  local image is not read, a remote one is not fetched, an SVG is not parsed and
  a player is not probed. The box itself is laid out immediately from the
  declared size, or the kind's own metrics for a player, so scrolling does not
  jump when the content arrives. Visibility is the node's window-space box
  intersected with every clipping ancestor, using the previous layout pass,
  which is why the check runs in the same pre-layout syncs that already load a
  changed src. An image or SVG with no declared size is the one exception: its
  content is what gives it a size, so waiting would leave a zero-sized hole;
  those load at once. Loaded content is not unloaded when it scrolls away, so a
  page that scrolls back and forth decodes once.

- **Mermaid renders off the UI goroutine and only for a visible box.** The
  first version laid out and rasterized synchronously on the frame that first
  showed a diagram; compiling resvg's wasm there froze the window, and hidden
  gallery pages paid it too. The engine now lives behind a mutex in `ui`, a
  worker compiles it on first use and renders the source, and the result is
  posted back as one bitmap. A compiled resvg module is cached in the user cache
  directory, so the next run skips the compile. The source is the `data`
  property, so a block string can carry the document; `ThemeKey` names the
  palette in the cache key, which lets two nodes share a render and lets a page
  reopened with the same scheme paint at once. The browser build has a stub
  rather than pulling the wasm runtime into every wasm page. Memory is capped by
  a pixel budget on the diagram cache; nodes keep their own bitmap if the cache
  evicts it.

- **Optional features are opt-in.** The old tags removed work from the default
  build (`noemoji`, `nosvg`, `nomarkdown`, `nocode`, `nonet`, `nodialog`,
  `nomermaid`), so a minimal app paid for every feature it never used and a
  release had to remember each `-no` flag. The tags now name what they add:
  `emoji`, `svg`, `mermaid`, `markdown`, `code` and `net`, and `all` turns on
  every one. File dialogs and `Notify` are always built. The core build still has the window, renderer, layout and
  text; a design that uses a missing feature parses but the element reports the
  tag to add. Platform and toolchain tags (`js`, `nofakecgo`, `nogpu`) are not
  feature switches and keep their meaning. Tests and examples use `all`, because
  a feature's test and its example should fail when the feature is off.

- **LoadWindow takes the entry, not a filesystem.** The old pair
  (`ui.DirFS` plus `LoadWindow(fsys, path)`, later `LoadWindowFile` and
  `LoadWindowFromConfig`) made the app choose a container before the framework
  could choose one. A project now names the design directory once in `goi.yaml`
  (`ui: ui`) and the Go side names only the entry:
  `LoadWindow("Main.goi")`. Hot reload is on by default because the window
  always reads a directory, so `goi run` needs no extra wiring. `goi.yaml` stays
  optional: without it the entry is resolved from the working directory, which
  keeps single-file examples simple. An embedded design is the one case with no
  directory to watch, so `RegisterAssets` supplies the `fs.FS` and hot reload is
  skipped. The CLI's `buildFlags` default to `all` in the same spirit: a new
  project starts with every feature and opts down with `[]`.

- **A build is the same project with hot reload compiled out.** `goi build`
  writes `dist/<GOOS>-<GOARCH>/<name>` and adds the `nohotreload` tag, which
  flips `defaultHotReload` in `ui` to false; the source is otherwise the same
  `cmd/main.go` that `goi run` launches. A runtime switch would have shipped the
  watcher and its file descriptors anyway, and a separate release entry point
  would have split development and production. The tag is the only switch now:
  `LoadWindow` takes no options. The executable name comes from
  `name` in `goi.yaml` because that is the project's name, not a flag repeated on
  every build; `GOOS` and `GOARCH` keep their Go meaning. `goi init` asks for the
  name, id and module with huh only when a flag left them empty, so the bare
  command is friendly and the flagged one is scriptable; `ui` defaults to `ui`
  because a path has an obvious default and does not need a prompt.

- **LoadWindow takes only the entry; configuration is not an option list.** The
  old `WithSize`, `WithAssets`, `WithHotReload` and `WithCanvas` closures made a
  simple load carry a variadic API and two ways to set most of it. The design's
  `width`/`height` now size the window (480×320 when it has none), embedded
  assets go through `RegisterAssets`, `nohotreload` turns the watcher off, and a
  browser app takes the first canvas the page has not already claimed. Canvas
  order is app order, which is all a page with several apps needs without a
  per-window id.

- **The CLI is a cobra command tree.** `init`, `run` and `build` are separate
  commands with their own flags, help text and shell completion, so the manual
  `switch` on `os.Args` and its hand-written usage are gone. Commands take the
  go runners as constructor parameters, which keeps the flag wiring testable
  without spawning a compiler. `cmd/goi` stays out of `js` and `wasip1` builds
  because huh and bubbletea are terminal-only.

- **Every example is its own goi project.** The examples used to be one module
  with a flat `main.go` beside the designs, which meant the working directory had
  to be `examples/`. Each folder now has the `goi init` layout — `cmd/main.go`,
  `goi.yaml`, `ui/` — and its own `go.mod` with the local `replace`, so
  `make tv` is exactly `cd tv && goi run`. Assets a `goi://` source resolves
  against the design root moved under `ui/`; plain paths stayed next to the app
  and only lost their `examples/` prefix. The browser example keeps its flat
  embed build because `goi run` is a desktop command.

- **goi doctor reports, it does not fail.** A missing optional tool should not
  make a health check red, and a missing required library is clearer as a row
  than as a command error. The report names the OS and kernel, the Go toolchain
  and CGO setting, the goi/goipls/goifmt versions from their build info, the
  SDL3 runtime library, the Vulkan loader and ICDs, and the optional ffmpeg and
  git. Library lookup walks the loader paths and the usual install directories,
  then falls back to `ldconfig -p` on Linux; the framework never links SDL3, so
  the shared library is what matters. `goi update` stays three explicit go
  commands rather than a package manager abstraction, because that is exactly
  what a goi project needs: the dependency, the language server and the
  formatter.

- **`goi build` embeds the assets directory where it lives.** `go:embed` cannot
  reach a sibling directory, so the command writes a temporary `goiassets`
  package file inside `assets` with `//go:embed all:*`, plus a tiny init file in
  the entrypoint package that registers that `embed.FS` with `ui`. Nothing is
  copied: the design and its assets stay where they are, and both generated
  files are removed after the build. `assets` points at the tree, with designs in
  `assets/ui`, so the entry is `ui/Main.goi` and `goi://` resolves against the
  assets root. `goi run` still reads the directory, which keeps hot reload
  automatic; a registered embedded FS has no directory to watch.

- **A lost image bitmap is retried, not treated as loaded.** `RenderedSrc`
  records the src a node's `Data` came from, but the bitmap can go away after the
  sync walk has visited the node (a cache eviction) or a decode can fail once.
  Trusting the marker alone left the picture blank through later frames until
  the design changed its src. The loader now retries a missing bitmap three
  times, and paint asks for another frame while one is missing so the retry
  runs. A load that keeps failing gives up until the src changes, and a bitmap
  Go supplied with `SetImage` is marked so the file loader never undoes an
  explicit clear.

- **The system theme is read from the portal on Linux.** SDL's system-theme
  event is not delivered reliably while the window is unfocused, and a settings
  app leaves it unfocused. A session-bus watcher follows
  `org.freedesktop.appearance color-scheme` and wakes the frame loop; a
  no-preference value falls back to the GTK theme name, and a one-second poll
  covers desktops whose theme manager only changes that name. SDL remains the
  fallback when no portal is running.
- **The image atlas repacks instead of blurring.** A shelf can be full of old
  diagram sizes while its byte budget is not; halving the new image made a
  visible Mermaid blurry. Grow before downscaling, and when a frame still has to
  downscale, reset the atlas and repack only that frame. Off-screen bitmap ops
  are skipped so they never enter the atlas in the first place.
- **A Mermaid render for a palette the page left is dropped.** Theme switches
  queue many renders behind one mutex, so a stale theme would block the current
  one. The worker checks the current palette key after acquiring the lock, and
  an off-screen node clears its pending flag while the result is still welcome
  in the cache.

- **A source crossfade is paint-time state, not a transition entry.**
  `crossfadeSrc` is a duration, so the loader keeps the outgoing bitmap on the
  node and paint draws it and the incoming one at complementary alphas for that
  long; zero means no fade. A `transition: src` entry would have put the source
  through the property transition machinery, which re-resolves and reloads it
  instead of blending two ready bitmaps. The bitmap shader multiplies the
  instance alpha, which is also what makes a node's `opacity` fade an image or a
  diagram correctly.

- **A theme crossfade interpolates the colour roles, not two rendered frames.**
  `themeTransition: crossfade` blends every `m3.Colors` field from the old scheme to the new
  one and resolves role-based properties with that blend each frame; the painter
  and M3 components also get the blended scheme. Rendering two full frames and
  crossfading them would double the work and need an offscreen texture, while
  interpolating the roles keeps text, borders, shadows and images on the same
  palette throughout. The mood and type scale follow the target immediately, so
  `app.dark` and layout do not wobble.
- **A theme fade compares the scheme values, not its name.** `DefineTheme` may
  replace a seed under the same name (the shopping colour swatches do), so a
  name comparison kept the old colours and stopped the window reacting. The
  target is compared by value, which also keeps a headless `themeFor` result
  from looking new on every call.

- **A theme wipe is a stack of themed paint passes behind a gradient.** The new
  scheme paints above the moving edge and the old one below it; between them the
  window height times `0.4` is split into 24 slices, each painted with its own
  blend of the two schemes, and the page background is a single CSS gradient
  with the same stops. Role colours live in cells, so a soft edge means
  repainting the tree per slice instead of masking one frame; slices are culled
  to the ops that can touch their strip, which keeps a transition near the cost
  of one frame. A shader mask over two rendered frames would be cheaper still,
  but it needs an offscreen path and a second themed display list in the
  renderer. The display list also carries a `Wipe` op naming the same band; the
  renderer draws the frame into the backdrop scene texture, runs the two
  separable blur passes with a radius that follows a half sine across the band,
  and blits the result. That makes the content melt through the edge like the
  reference recording while the rest of the frame stays sharp. The scene keeps
  the frame's multisampling and resolves before the blur, so only the sharp
  parts pay for samples. A frame that also has a backdrop filter runs the
  wipe's blur passes after the backdrop's, so a glass component does not take
  the soft edge away.

- **A blur gradient is an alpha mask over one uniform blur.** `backdropBlur`
  takes a radius or a `linear-gradient`/`radial-gradient` of radii. The renderer
  blurs the scene at the gradient's peak and composites the blurred copy with the
  normalized stop alpha, so the glass fades back to the sharp scene without a
  position-dependent kernel per pixel. Stops accept percentages, `dp` lengths and
  bare lengths above 1; lengths resolve at paint time against the same axis the
  shader uses (the box projected on a linear gradient, half the diagonal for a
  radial one), so a dp stop lands where the design drew it. Large radii repeat
  the separable kernel in up to four rounds, each at a fraction of the peak, so
  the nine taps stay close enough to read smooth; the passes cover the panel
  plus the kernel, not the whole window.
- **An unquoted gradient is captured as a string.** The lexer reads the hyphen in
  `linear-gradient` as a minus, so the parser recognizes the token sequence and
  slices the raw source through the matching `)`. This lets `background` and
  `backdropBlur` write a gradient without quotes, and `goifmt` prints the
  unquoted form. The quoted spelling stays valid.
- **A backdrop blur pass names its axis in `misc.x`: 1 horizontal, 2 vertical.**
  A gradient pass once left that at 0, which silently ran both separable passes
  horizontally; a horizontal boundary then stayed sharp. The instance builder
  always writes 1 or 2, and the gradient mask rides on the composite instance
  instead.

- **A Hero flies the last painted content of its tag, not a live route.** goi
  has no route stack, so a page switch is any update that hides one Hero and
  shows another with the same tag in the next painted frame. The painter caches
  each visible Hero's ops; when the tag's node changes, the old ops are scaled
  and translated from the old box to the new one over the Hero's duration, the
  destination Hero is hidden, and the flight is painted above the page. This is
  enough to animate a photo or a card between conditional pages without a
  second render target. The flight is one-way: switching again ends it, and the
  next page draws normally. A tag must be unique among the visible Heroes, and a
  Hero that only moves within one page follows layout instead.

- **Dialogs and notifications are not a feature tag.** They were behind
  `dialog`, which forced every app that picked a file or showed a notification
  to opt in and made `all` the only sane development setting. The zenity and
  beeep wrappers are pure Go and add little to the binary, so they are now part
  of every desktop build. `goi` removes an old `dialog` entry from runFlags and
  buildFlags instead of failing on it; the browser still has a stub.

- **Browser hot reload is an asset overlay fed by `goi serve`, not a second
  loader.** The wasm still embeds the design, because a browser has no
  synchronous file system to read a directory from. `goi serve` watches the
  project, pushes a full snapshot of the `.goi` files and i18n catalogs over
  Server-Sent Events, and the page installs it as an `fs.FS` over the embedded
  files. The existing reload path then runs unchanged, which is why Go state
  outside `Bind`, focus, field contents and scroll survive. SSE is enough for
  the one-way push and needs neither a dependency nor a WebSocket handshake.
  A Go or binary-asset change rebuilds the wasm and reloads the page, because
  code cannot be replaced inside a running module. The stream is opt-in: the
  dev server injects a marker into the page, and a `goi build` page has none, so
  a shipped app never opens the connection. The server also looks for the
  client's readiness global in the built wasm: a project on an older goi
  dependency has none, so design edits fall back to a rebuild and a page reload
  with a warning instead of silently doing nothing.

- **A Slider's end icons live in the unfilled caps and move into the fill when
  a handle gets close.** The cap at each end shrinks as its handle approaches.
  Once it can no longer hold the glyph plus its padding, paint moves the icon
  just inside the filled part at the same size, instead of clipping or scaling
  it. `orientation: vertical` reuses the same geometry on the Y axis, and a
  range slider gives each handle its own end icon. The choice is paint-only, so
  dragging never triggers a layout pass, and the icon changes its foreground
  role with the part it lands on.

- **A hot path removes allocations before it removes work.** The parser reserves
  its token slice from the source length, percentage width and height resolve
  through a number writer that skips boxing and syntax literals, layout keeps
  small child lists in stack buffers, a stable paint sort no longer builds a
  reflection swapper, and the Hero map is cleared and reused per frame. Together
  they take a gallery frame from 1.5 KB and 84 allocations to 225 B and 10,
  without changing what any frame draws. The dev server streams the wasm marker
  scan instead of reading a 40 MB module into memory.

- **A WebView is a native Wayland subsurface, not a texture.** A web engine
  cannot be re-rendered by the GPU layer, so the Linux backend imports GTK's
  `wl_display` into SDL (`SDL_PROP_GLOBAL_VIDEO_WAYLAND_WL_DISPLAY_POINTER`),
  creates a roleless GTK surface with
  `gdk_wayland_window_set_use_custom_surface`, and attaches it as a
  `wl_subsurface` of the SDL window. A texture-copy path would lose native
  input and cost a frame per scroll. The view's input region is its own box, so
  the compositor delivers the pointer to WebKit: hover, clicks, the wheel, the
  cursor and text selection are the engine's own. goi learns that a click landed
  in the view from GTK's button-press signal and marks the view as the keyboard
  target there; that is also where SDL's text input is turned on, because a
  subsurface never gets the keyboard and committed text has to come through
  SDL. Keys are forwarded as synthetic key events carrying the X11 keycode of
  the key, which is how the engine recognises Backspace, Delete and the arrows.
  GTK's own input method is kept off the Wayland text-input protocol
  (`GTK_IM_MODULE=gtk-im-context-simple`) since on the shared connection it
  would take the text input focus from SDL and committed text would stop. A
  compositor that instead leaves the pointer with SDL is still handled: goi
  queues complete `GdkEvent`s on the view's `GdkWindow` with `gdk_event_put`
  (`gtk_main_do_event` would stop at the frame, because GTK does not hit-test
  down to the child widget). The cost is the accepted limit: the view is always
  above the GPU layer and cannot follow a clip, rotation, scale or partial
  opacity. The GTK/WebKitGTK libraries are loaded through purego at run time and
  the backend is behind the `webview` feature tag, so a design without a WebView
  never pays for them. The bridge is a string channel: it is reachable from
  every frame of the page and carries no origin, so a page that embeds a
  third-party iframe must treat every message as untrusted. A settled page is
  still polled at 20 Hz (16 Hz while loading) because WebKit's loop shares the
  wayland display and cannot wake the SDL wait by itself.
  Windows hosts WebView2 as a child window of the SDL window and macOS adds a
  WKWebView subview, so neither needs synthetic input; both reach their engine
  through the same purego rule: the WebView2 runtime is located without
  shipping a loader DLL, and WKWebView is called through `objc_msgSend` with
  one typed Go signature per argument shape. Both backends cross-compile and
  are documented as unverified on hardware yet.

- **The parser bounds its recursion at 1000 nested bodies and values.** Elements,
  blocks, switch arms, parentheses, lists and maps are all read recursively, and
  a generated or hostile `.goi` file could otherwise exhaust the stack, which Go
  cannot recover from — `goicheck` died with `fatal error: stack overflow` on an
  11 MB file of nested `Column {`. The limit lives in one counter per parse and
  produces a normal `nested too deeply` diagnostic; past it the parse unwinds
  instead of reading the remaining tokens again at every level. A real design
  stays far below the limit. Diagnostic formatting also indexes lines once per
  file now, since the unwinding leaves a diagnostic per trailing token and
  rescanning the source for each was quadratic.

- **`goi serve` exposes only page assets from the project root.** The root is
  also where `go.mod`, `goi.yaml` and the Go sources live, so serving it
  wholesale handed them out to anyone who could reach the port; `--host 0.0.0.0`
  made that the whole network. Only common web-asset extensions are served from
  the root (the wasm directory stays unrestricted), and a non-loopback `--host`
  prints a warning. Design files and catalogs still reach the page through the
  HMR snapshot, not through a file request.

- **`goi pack` wraps the existing build; it does not build again.** A Linux
  AppImage is an AppDir (the binary, SDL3, icon, desktop entry, AppRun) handed
  to appimagetool, so the command calls the same `buildProject` as `goi build`
  and only assembles the directory. SDL3 goes next to the binary because
  `sdlLibraryPath` already looks in the executable's directory, which keeps
  AppRun a three-line script; a `usr/lib` copy would need `LD_LIBRARY_PATH` and
  a second lookup path. appimagetool itself is not shipped: it is taken from
  `--appimagetool`, the environment, PATH, or a checksum-pinned download into
  the user cache, because a stable release with digests exists and requiring a
  system install would make the command fail on a clean machine. The icon is
  required instead of defaulting to the goi logo, since a package that ships
  the framework's logo is worse than an error naming the missing file. Only
  the host's SDL3 is bundled: a library of another architecture would link but
  crash at load, so `--arch` across machines warns and expects `--sdl`. The
  AppImage inherits the build machine's glibc through that library, the usual
  AppImage constraint; pack on the oldest distribution you support.

- **`goi pack` is cross-platform by packaging for each OS natively.** One
  command dispatches on `--os`: a Linux AppImage, a macOS `.app`, a Windows NSIS
  installer. The `.app` is plain files and is assembled on any host (only the
  ad-hoc `codesign` needs a Mac); the Windows installer needs `makensis`, which
  itself runs on all three hosts, so cross-building works. The AppImage stays
  Linux-only because appimagetool is a Linux binary — the command says so rather
  than writing an image it cannot test. Icons are one PNG in `goi.yaml`; `.icns`
  (PNG payloads in a container) and `.ico` (32-bit bitmaps with an AND mask) are
  written by the command instead of adding an image library. NSIS installs per
  user under `%LOCALAPPDATA%`, so no administrator prompt; the executable keeps
  Go's icon until a `.syso` resource is generated, which is future work.

- **A package always ships SDL3; the end user never installs it.** Linux has no
  official SDL binary, so its library is the one installed on the build machine
  (the same rule the framework already needs to run), and a cross-architecture
  Linux build asks for `--sdl` instead of pretending. Windows and macOS download
  a pinned SDL release (`3.4.20`, hashes in the source) once per target: the
  official zips carry `SDL3.dll` per architecture, and the dmg's framework dylib
  is universal, so one download serves both Mac architectures. The dmg is
  mounted with `hdiutil` on macOS and read with 7-Zip elsewhere rather than
  growing an HFS+ reader in the CLI; a machine with neither can still pass
  `--sdl`. SDL's zlib notice is embedded and copied into every package that
  bundles the library. Preferring the official release over a Homebrew or distro
  copy keeps the macOS dylib universal and independent of the build machine's
  deployment target.

- **Cross-architecture Linux packages take SDL3 from Homebrew's bottle.** SDL
  publishes no Linux binary, and a distro package would pin a newer glibc than
  the distro actually needs. Homebrew builds the same SDL release as the
  Windows and macOS downloads, publishes it as a content-addressed tarball with
  a sha256 digest, and its bottle is self-contained apart from libc (Wayland,
  X11, ALSA and Vulkan are dlopened). The digest doubles as the download check,
  and the ELF `e_machine` is verified before the library is packaged, so a
  wrong-architecture download cannot end up in an AppImage. The cost is the
  glibc 2.38 floor of those bottles; a machine whose own SDL3 is newer or
  older still uses its library when the target matches, and `--sdl` covers the
  rest.

- **A Linux package always carries the pinned SDL3 download, not the host's
  library.** Using the build machine's SDL3 made the package depend on that
  machine: an old distro's library limited what the AppImage could do, and a
  rolling distro's raised the glibc floor. The pinned bottle is the same
  library on every machine, the ELF machine check keeps the architecture
  honest, and the 2.38 glibc floor is documented. `--sdl` remains for a custom
  build.
- **`goi pack --version` writes the version where each platform shows it.** The
  flag is optional so existing pipelines keep their file names; when set, it
  goes into the file name, the AppImage desktop's `X-AppImage-Version`, the
  macOS plist (`CFBundleShortVersionString`, numeric part in `CFBundleVersion`),
  and the installer's version resource plus the uninstall registry's
  `DisplayVersion`. No `goi.yaml` key duplicates it: a release version is a
  build-time input, and the package is built from a tag.

- **`goi init` writes the icon it packs.** The scaffold now writes
  `assets/icon.png` from the icon embedded in the CLI (`cmd/goi/init-icon.png`,
  an 8-bit conversion of the repository's icon) and points `icon:` at it, so a
  fresh project can run `goi pack` with no setup. The alternative — a missing
  icon error on the first pack — was worse than one 25 KB file per project.
  `goi pack` still accepts `--icon` and the old asset names.
- **`goi pack` downloads NSIS on the hosts where a prebuilt copy exists.** The
  Debian packages give Linux a working `makensis` (with `NSISDIR` pointing at
  the unpacked data) and the portable Windows zip does the same on Windows; the
  user does not install NSIS there. macOS has no prebuilt copy that does not
  drag in MacPorts libraries, so it keeps the install hint. The `ar` reader and
  the xz decoder (`github.com/ulikunitz/xz`) are only for pulling `data.tar.xz`
  out of the .debs; the Windows path uses the standard library zip reader.
- **`goi doctor` is a lipgloss table.** The plain tabwriter report became a
  rounded box with adaptive colors: green for ready, cyan for "installs on
  first use", red for missing, muted for informational. It now also reports
  `appimagetool`, `NSIS`, `7-Zip` and the SDL3 package cache, which is how a
  reader sees what `goi pack` will fetch before running it. lipgloss was already
  in the module graph through `huh`, so the redesign adds no new dependency.

- **`goi pack` runs the machine's tools; only SDL3 is downloaded.** Shipping a
  checksum-pinned appimagetool and unpacking NSIS from Debian packages made the
  command work on a clean machine, but it also moved the toolchain out of the
  user's package manager and needed an xz decoder, an ar reader and three
  pinned sources. The packagers are now looked up in `--flag`, the environment
  and PATH, with the install hint in the error; `goi doctor` reports each one
  before a pack is attempted. SDL3 stays downloaded because it is a runtime
  dependency of every package rather than a packager, and because the target
  architecture often differs from the host.

- **A design may name an installed font; the app does not have to load it.**
  `internal/sysfont` indexes the platform's font directories by reading only
  the sfnt `name`, `OS/2`, `head` and `fvar` tables (plus collections), and the
  scan is cached and lazy. `ui` resolves the families the tree names and the app
  did not register when a window loads and on hot reload, before the first
  layout; the font library is untouched until then. Only native builds look at
  the system, and a headless test leaves it off, so the machine's fonts cannot
  change a test's layout. System faces are not embedded: a package on a machine
  without the family still falls back to Roboto, which keeps builds
  deterministic and avoids redistributing fonts. A later `LoadFont` for the same
  name replaces the system family, clearing its per-weight variants so the
  app's single face is not shadowed.

- **A system family resolves through the platform's own matcher, at runtime
  too.** `fc-match` gives fontconfig's canonical family on Linux; on Windows the
  FontSubstitutes registry value is the DirectWrite rule (`Helvetica` to
  `Arial`); the CSS generic families fall back to a fixed per-platform face.
  macOS has no scriptable matcher without cgo, so only the generic map applies
  there. `.dfont` and `.woff` are read as well, and `text.Library` takes a
  resolver callback so a `SetFontFamily` made after the window is up registers
  lazily; a miss is remembered once, and a resolver is never installed in
  headless builds.

- **A surface clips its content, not a child's shadow.** The paint walk keeps two
  clips: the content clip that `ClipsChildren` narrows, and a shadow clip that
  only `ClipRRect`, `CarouselItem` and a scrolling container that actually
  overflows narrow. Outer box shadows (the M3 elevation and an explicit
  `shadow`) use the shadow clip; inset shadows, fills, text, ripples and focus
  rings still use the content clip. A Stack used to cut every page's edge shadow
  in the gallery, and a Card cut a SearchBar's elevation, even though the shadow
  belongs outside the surface.
- **A control in a field's slot takes its own press.** `fieldAt` walks up from
  the hit and stops at a node with a click handler or an interactive component,
  so a Button or IconButton written in `$leading`/`$trailing` is activated
  instead of the field taking focus and swallowing the click. A decorative slot
  body has no action, so pressing it still focuses the field.
- **autoFocus fires once per appearance, not every frame.** The input layer walks
  the tree after layout and focuses the first visible `TextField`, `SearchBar` or
  `TextArea` whose `autoFocus` is true. A per-node done flag stops the next frame
  from stealing focus back when the user moves on; hiding the field, disabling
  it, or turning `autoFocus` off clears the flag, so showing it again focuses it
  again. More than one visible autoFocus field marks all of them done, so the
  second does not take focus on the following frame. The property is only in
  those three kinds' component lists; the shared `Component` cell keeps the
  builder and the schema in step.
- **Terminal.Clear clears the active buffer, not the session.** The visible
  screen and its scrollback become blank, the cursor homes, the scroll offset
  and selection drop; colours, pen state, terminal modes, the reader and the
  writer stay. On the alternate screen it is the alternate buffer that is
  cleared and the main screen still returns on exit, which is what a terminal
  clear does. A full reset would also forget the mouse and bracketed-paste modes
  the pty still believes are on.
- **The caret blinks on a quarter-second timer, and the loop sleeps between
  blinks.** The interactor advances the focused text input's `CaretBlinkPhase`
  and toggles `CaretBlink`; paint skips the caret while it is false. Focus,
  typing and caret movement call `ResetCaretBlink` so editing never happens with
  an invisible caret. `interactor.tick` now also returns the time until the next
  blink, merged into `animWait`, so a focused field wakes the loop four times a
  second instead of redrawing at the display rate. The blink covers TextField,
  SearchBar and TextArea, and follows the ColorPicker's hex field while it is
  active through the same `isTextField` path.
- **A colour's `/ 0-100` is folded by the parser, not evaluated at run time.**
  `parseMul` turns `red / 50`, `#rrggbb / 50` and a colour reference into a
  literal with the alpha already applied, or a `Ref` carrying `Alpha`; a plain
  `count / 2` stays an expression because the left is not colour-like. Quoted
  colours go through `csscolor.ParseWithOpacity`, which only treats a top-level
  slash as the suffix, so `rgb(0 0 0 / 50%)` keeps its CSS alpha. Role cells
  store the alpha next to the role, shadow layers carry it, and chart lists keep
  it per role; `goifmt` writes the suffix back. Gradients are still strings, so
  a suffix inside a gradient stop is not this feature.
- **A resizable table fixes the dragged column in pixels.** The pointer near a
  column's right border turns into a horizontal resize cursor; a press captures
  the column and the width, a move sets `width` in pixels, and `SetWidthPixels`
  drops a percentage expression so layout reads the new value. Other columns
  reflow; the header's right borders are the reference and the first row's cells
  are used when the header is hidden. The minimum is 24dp, and the outer
  scrollbar still has its own area.
- **A tooltip bubble is an overlay, not part of its parent's paint.** The walk
  queues a hovering `Tooltip` instead of drawing it, then paints every bubble
  after the tree, the hero copies and the FPS overlay with the window as its
  clip. A Card, Stack, scroll viewport or later sibling can no longer cut or
  cover the label; only the window edge can. The anchor's own clip still decides
  whether it is visible, so a tooltip scrolled out of view stays out. The
  inherited font family is captured with the queue, since the final paint runs
  after the walk.
- **Table rows size to their content; only columns resize.** A row's height is
  the tallest cell's natural height, measured at the resolved column widths. A
  row's own `height`, or else the table's `rowHeight` (48 by default), is a floor,
  not a fixed band; a taller cell grows the row. Setting `rowHeight: 0` leaves
  the content alone. The row has no drag handle or vertical cursor, so a row
  cannot be height-resized by the pointer. This also removes the
  `SetHeightPixels` resize path.
- **Every component starts from the same common NodeBase as a plain node.**
  `newComponent` used a zero NodeBase, so its common cells (`width`, `padding`,
  …) had `DirtyPaint` and no defaults until the schema wrote them. A Go
  `SetWidth` on a TableColumn therefore only repainted, and a column resize did
  not move until a sort relaid the table. `newComponent` now calls
  `newNodeBase`, so a common property keeps its layout dirt and default on
  every kind.
- **A design event can call the window controls.** `window.maximize(bool)`,
  `window.toggleMaximize()`, `window.minimize()`, `window.close()` and
  `window.fullscreen(bool)` are reserved event calls, validated by the schema
  and dispatched by the tree to a `Hooks.Window` callback. The ui layer
  implements them with the real `Window` methods; a headless tree falls back to
  the root's state properties for the four that have one, and reports that
  `close` needs a live window.
- **Bridge declarations merge by name across files, not append.** The loader
  keeps the entry's declaration and accepts a fragment's repeat only when the
  type is the same; handler parameter names may differ, but arity and each
  parameter type must match. A mismatch is reported at the repeated name with
  both source files. The one declaration is what makes SetData and SetHandler
  reach every page that reads the name. Row shapes merge too when their fields
  match, so a fragment can repeat `type row { ... }` around a shared bridge list.
- **A Popover's `show` is the panel state.** It defaults to false, so a design
  starts with the panel closed and opens it with `show: true` or `show: expr`.
  Layout copies the property onto the panel node's `visible` cell, so paint,
  hit-testing, focus traversal and `onClickOutside` agree without a second open
  state. The design calls `pop.show(bool)` / `pop.toggle()` through the same
  event method path as `expand`, and `Popover.Show`/`Toggle` write the same
  property; a popover with no `$popover` slot has nothing to show.
- **Hot reload rebuilds from the carried data, not zero values.** `SetData`
  values pass into the new tree through `Hooks.Data`, so conditions and loops
  are built from the state the app had, and the handlers `SetHandler` registered
  are copied to the new bridge. `Bind` still runs afterwards and may replace
  both. A carried value that no longer fits its declaration is reset to the
  type's zero value and reported as a warning naming the bridge variable. A
  condition arm's `visible` is written as derived state, not a Go write, so the
  carry-over ignores it and the new design evaluates its own condition.
- **A `setup` block is page-scoped Go, interpreted by Yaegi.** It holds
  package-level `var`/`const`/`type`/`func` declarations (not `:=`) and is
  evaluated once per load. The tree resolves its names by `Element.Src`, so a
  fragment's helpers stay with the fragment and two files may reuse a name.
  A setup function is a value and may be an event handler; its return is
  ignored. The interpreter exposes the standard library but not application
  packages. A reload re-evaluates the block, so setup state resets while Go
  state outside Bind does not.
- **Setup reaches the bridge through a generated Go proxy.** Each setup scope
  gets a `bridge` value whose fields mirror the declared values and whose
  methods call `goisetup.Call`; a handler may return one value. The proxy is
  refreshed from the tree's data version, so `bridge.content` follows SetData
  without an interpreter Eval on every frame. Handler calls use the same
  `Bridge.CallValue` as event calls, and setup remains scoped to its file and
  to each fragment instance. Two calls of one fragment therefore get separate
  interpreters and separate state.
- **Setup instance state is copy-on-write.** A fragment instance reads its
  file's shared interpreter until a setup function that reads or writes a setup
  variable runs; then it gets a private copy. Pure functions stay on the shared
  interpreter. This keeps three untouched counters at one interpreter, while
  each clicked counter remains independent. The shared interpreter is reclaimed
  once its last reader has a private copy or the other readers are gone.
- **One interpreter per setup file, one state struct per instance.** The
  setup body is rewritten into a closure factory: package variables become
  locals of the factory, functions become function literals, and the factory
  returns a small struct holding the value and call closures. Yaegi compiles
  the file once and every fragment instance is just that struct, so a hundred
  counters cost kilobytes instead of a hundred interpreters. Files the rewrite
  cannot express (methods, variadic functions, non-primitive parameters,
  initializers that call setup functions) keep the interpreter path with
  copy-on-write state, so setup semantics do not depend on the rewrite.
- **A setup interpreter loads only the packages the setup file imports.**
  `i.Use(stdlib.Symbols)` copies the whole table into every interpreter, about
  1.3 MB of live heap per setup file, whether the block imports anything or not.
  The import list is parsed and only those packages are registered, which drops
  a file with no imports to a few kilobytes and makes a single interpreter per
  file cheap enough that sharing one across files would save nothing worth the
  cross-file collisions. A missing or non-stdlib import fails at Eval as before.
- **One shared interpreter, one package per setup file, compiled on first
  use.** A design with many setup files was paying a full Yaegi interpreter for
  each, and fmt makes every one compile its generic sources again: 100 files
  cost ~97 MB. Each file is now its own Yaegi package (`goi0`, `goi1`) in one
  interpreter, so imports and fmt generics are compiled once; a file's names
  stay private without renaming anything. Compiling waits for the first `For`
  of that file, so a page that shows ten of a hundred fragments pays for ten.
  100 files with fmt measure ~9.5 MB and an 11 ms build instead of 97 MB and
  170 ms; 100 files with 10 used cost ~1.8 MB.
- **Lazy setup errors surface after the tree is built.** `New` no longer
  evaluates setup, so a broken block is reported by `Registry.Err` (checked by
  `ui` and `goicheck`) and an event that calls a missing function reports the
  compile error. `goicheck` calls `CompileAll` so a checker still names a broken
  block that no element reads.
- **Generated setup source carries `//line` directives.** Moving imports,
  types and function bodies into the factory shifted every line, so a Yaegi
  error named the generated source and the wrong line. Each declaration is
  preceded by `//line <design file>:<line>`, which Yaegi honors through
  go/parser, and the interpreter fallback does the same before its body. A
  setup error now names the design line; `evalError` passes a message that
  already names the file through unchanged.
- **Methods and variadic functions stay on the shared program.** Types and
  methods are emitted at package scope; a method that reads a factory-local
  variable or function falls back, because package-level methods cannot see
  them. A variadic primitive parameter is converted element by element from
  `[]any`. This removes the common fallback cases without changing semantics.
- **A bridge list keeps its declared type in setup.** `goType` used to map
  every slice and map to `any`, so setup could only range after a cast. The
  design's shapes now become Go structs in the setup package, converters turn
  the untyped rows from `ui.SetData` into `[]ticket`, `[]string` or
  `map[string]int`, and a Go struct row becomes a map by its `goi` tag or lower
  first letter. Go normalizes the raw value once per data version; the
  interpreted converter builds the typed value because unexported shape fields
  cannot be set through Go reflection. Handler return values are normalized the
  same way.
- **Setup manages imports instead of requiring them.** `fmt.Println` with no
  import failed, and an explicit import the body stopped using failed too. The
  code is parsed once: every selector whose base is a package name is resolved
  through a table of the standard packages the interpreter can run, missing
  imports are added, and imports no selector uses are dropped. The table is
  derived from Yaegi's stdlib and names two packages share resolve to the
  common pick. Import declarations are blanked with spaces but keep their
  newlines, so diagnostic offsets and `//line` mapping still point into the
  original body. The same pass feeds the type checker, so the editor completes
  `fmt.` without an import.
- **`onMount` and `onUnmount` are framework hooks, not design functions.**
  Setup code runs on the UI goroutine and Yaegi is not goroutine-safe, so
  running every function on its own goroutine would serialize on the
  interpreter and put bridge handlers on the wrong thread. The hooks run once
  per instance, on the UI goroutine: mount after the first painted frame (two
  posts, so loading and the first paint never wait), unmount while the old tree
  is still current. They are hidden from the expression engine, mount in
  creation order and unmount in reverse, and a pending mount is dropped when the
  registry stops. A fragment inside a hidden if arm is not mounted: the tree
  reports every fragment root's shown state after a condition pass, and the
  registry mounts on true and unmounts on false. An instance created by an
  expression while hidden stays compiled but never runs onMount. Heavy work belongs in a Go bridge handler, which can use a goroutine
  and post its result.
- **A shape field matches a row key ignoring case.** A Go field `ID` normalizes
  to the design name `iD`, while a design may spell the shape field `ID`; an
  exact map lookup silently returned the zero value. Generated converters now
  call a Go helper that tries the exact key, then `strings.EqualFold`, which is
  the same order the tree's expression reader uses. This covers structs without
  a `goi` tag and maps that keep their own key spelling.
- **A fragment's props are readable in setup as `props.name`.** Asset
  expansion already substitutes `props.x` into the fragment body, but setup code
  needs the values as Go values. The expanded root keeps the passed expressions
  and the file they came from; the tree evaluates them lazily in the caller's
  loop scope, because a prop may name a loop variable or a bridge value. Each
  instance's generated `props` value is refreshed before a setup call, so a
  bridge-backed prop follows `ui.SetData`. The interpreter fallback materializes
  an instance that has props, because one shared base cannot hold per-instance
  values.
- **A bare word is a setup value only when a var or const declares it.** The
  generated value closure returned nil for every unknown name, and the Go side
  read that as a value, so in any file with a setup block `background: red`,
  `role: titleLarge` and plain text were stored as expressions and wrote
  nothing. The program and the interpreter fallback now keep the declared value
  names; everything else falls through to the literal path.
- **A property or block value carries the file and instance it was written
  in.** A fragment call's `visible: show`, or a prop passed as a caller setup
  value, is substituted into the fragment body, where the fragment's own setup
  does not declare `show`. Properties and blocks now record the caller's
  source and scope, and the expression, condition and range passes resolve
  setup names there. Literal defaults such as `visible: false` on the fragment
  root still apply when the caller does not override them.
- **Setup can assign a bridge value back to the design.** A generated flush
  compares the bridge fields before and after a call and publishes the changed
  ones through `Tree.SetData`. The flush is skipped for files with no bridge
  assignment, so read-only setups pay nothing. A composite value is converted
  back to rows in interpreted code, because Go cannot read the unexported shape
  fields the setup package declares. Bridge data is design-wide, so every
  fragment instance sees the write.
- **A pending bridge assignment is flushed before a handler call.** A setup
  function that writes a bridge value and then calls a handler exposed a race:
  the handler's `SetData` bumps the data version, and the sync after the call
  copied the old tree value back over the assignment before the flush saw it.
  Bridge handlers now publish the pending fields first, then run; the post-call
  sync refreshes what the handler changed. The snapshot is kept per program (or
  per interpreter scope in the fallback) rather than per fragment instance.
- **A design may read its enclosing element's properties.** `parent.width`
  reads the box an element lives in; the step chains (`parent.parent.width`) and
  an id can start it (`card.parent.width`). The last name is always the property
  and every earlier one must be a parent step, so a node is never a value. The
  validator tracks the enclosing element the same way the tree does, which
  means a control block or a slot is not a step: an element inside an `if`
  still has the same parent it would have without one. The step reads the
  parent's property through the normal expression path, so a parent whose own
  width is an expression keeps following it.
- **`nil`, not a negative number, is what clears an inherited side.** The
  per-side/axis margins and paddings, radius sides and corners, border
  thicknesses and the four `Positioned` edges used -1 as "unset", so a design
  could not write a real negative margin. Each cell already recorded whether it
  was written, which separates the two: an unwritten side follows its parent
  value, a written one is used as it stands. `nil` writes nothing and clears
  that flag, and the Go setters take `*float64` (`new(-10.0)` writes, `nil`
  clears). Reading an unwritten side through `parent.` yields `nil`, so copying
  it copies the inheritance rather than the -1 sentinel. Width, height, size and
  the min/max limits keep -1 as auto: a negative box has no meaning, and layout
  uses that sentinel throughout.
- **A transition write counts as written.** `writeRawNumber` used the default
  path, which left the cell's written flag false; once the inherited sides read
  that flag, a transitioned border or margin looked unset. The raw write now
  marks the cell, because a transition is still the design asking for the value.
- **A size accepts `nil` too, and -1 keeps its old meaning.** `width`, `height`,
  `size` and the min/max limits join the nullable properties: `nil` returns them
  to auto, 0 or no limit, while -1 stays the sentinel existing designs use. A
  negative box has no meaning, so unlike a margin side these do not read as nil
  when unwritten; `parent.width` still returns -1 (auto) rather than poisoning an
  arithmetic expression. The Go API stays on plain floats for the aggregate
  setters: their absent state is still a number (-1 auto, 0 none), so a pointer
  would only add a second spelling. Pointers are reserved for the sides whose
  absent state stopped being a number once a negative margin became real.
- **A Stack or the Window gives an undeclared child its viewport.** The auto-
  height scroll rule says a vertical container without a height or flex hugs its
  content, so the wheel reaches an ancestor. A Stack (and the Window, which
  overlays the same way) stretches an undeclared child to its own box, so that
  child already has a viewport: it keeps the box, scrolls its overflow, and is
  not grown to its content. Without both halves the gallery's page column grew
  past the stack and clipped its last rows with no way to scroll.
- **A call is a value, an event is not a value.** A setup function and a bridge
  or props handler can stand wherever a value does, and their declared result is
  checked against the property. A boolean position needs a bool result or a
  comparison, so `if count() == 1` is the way to read a number. An event
  property is the one place a call may not return a value: a result is ignored
  there and is now a diagnostic. A range accepts a call whose result is a list,
  a map or a number. A handler parameter may be a primitive, a slice, a map, a
  shape or a variadic primitive; the runtime converts a design row or list the
  same way it converts bridge data. Variadic handlers are generated as Go
  variadic methods, and the setup interpreter path supports variadic calls too.
- **Handlers registered in Bind fill handler-backed ranges once.** A loop over
  `bridge.rows()` cannot be built with the tree, because Bind runs afterwards.
  `Window.Bind` refreshes the range blocks after the callback, so the first frame
  sees the handler result. A later change in a handler's result does not rebuild
  the loop; it is a structural value, like a setup value in a range.
- **Setup limits are diagnostics, not a silent fallback.** A generic declaration,
  a lifecycle hook with parameters or a result, and a name the generated setup
  program reserves are reported by `goicheck`, `goipls` and the loader. The
  fallback interpreter used to hide the hook and name mistakes, and generic code
  ran as a no-op.
- **A props handler may be supplied by a bridge handler or a setup function.**
  A handler prop has no value in the generated setup struct until an instance
  supplies one. A bridge reference becomes a `HandlerRef` that calls the
  registered handler; a setup function name becomes a `HandlerRef` that calls
  it in the caller's file and instance. A fragment design call is rewritten to
  `setup.name(…)` with the caller's source and scope, so an event fires it in
  the same place a property value would. This keeps the prop callable from both
  the fragment's `setup` and its design while the caller's setup stays private.
- **A setup variable that holds a function is callable too.** A function-valued
  setup variable (`var f = func(…)`, `var f func(…) = picked`, `var f = picked`)
  gets the function's declared signature in the checker and a callable form in
  the interpreter. A file with one takes the interpreter path, because the
  generated call switch only carries declared functions. This also lets such a
  variable be passed as a fragment's handler prop, from either a design value or
  setup.

## Strings, element state and focus

- **A string is text only when quoted; a bare name is a variable or a word.**
  `text: Kaan` used to read the literal word, so a typo looked like text and a
  setup variable could not be told from an enum. A bare name in a string
  property now reads a setup or loop variable and jumps there in the editor;
  unknown names are a diagnostic that points at the quotes. Properties whose
  value is a word from a fixed vocabulary keep the bare form: the icon family,
  `separator`, `language`, `type`, `theme` and `decoration`. An `id` and a
  colour name are identifiers too. String list items follow the same rule.
- **`parent.state.hover` reads an element's interaction state as a bool.** The
  keys are the state modifier's, except `default`, which is a fallback label
  rather than a state. The read works wherever a bool does, and `parent` means
  the same as it does for a property. Conditional and `if` conditions now carry
  the owning element, so a condition can read `parent.state.focus` too.
- **`focusable` is a common property, not a component property.** Any element
  can join the Tab order, which is what a `Column` needs to own a group-focus
  look. A written value decides alone; an unwritten one leaves a control with
  the keyboard access it already had, so existing designs keep their Tab order.
  A press inside a focusable element focuses it, and a plain element now carries
  the focus state itself, so `parent.state.focus` works below a container.

## Drawing fixes

- **A border colour without a thickness recolours a component's own outline.**
  An outlined Button, Card, Chip or field already draws an outline; requiring
  `borderThickness` to make `borderColor` work both ignored the colour and, once
  the thickness was added, replaced the outline with a square one. The design
  colour now rewrites every outline the component painted, while a thickness
  still hands the border to the component-border pass. That pass falls back to
  the component's shape radius when no filled surface exists to copy, so a
  transparent pill keeps its corners.
- **Border alpha and border width are separate channels.** The shader used one
  float for both, so `#00000033` painted as opaque as its width and `black / 20`
  was lost. The width stays in `border.w`; the alpha rides in `misc.y`, the
  spare fill field, and the shader multiplies the band by it.
- **`size` takes a percentage and resolves per axis.** The shorthand writes both
  width and height, so `50%` follows the parent's width on the horizontal axis
  and its height on the vertical one. `width`, `height` and `opacity` keep their
  existing percentage rules.
- **A leaf component's named slots complete even without generic children.**
  TextField and SearchBar take `$leading`/`$trailing` but not `$children`; slot
  completion used to return early for a non-container and offered nothing.
- **A component's variant names the styles its painter implements.** The
  validator used one shared union, so `Divider { variant: outlined }` or
  `Code { variant: tonal }` passed and silently fell back to the default look.
  `componentdef.EnumValuesFor` now narrows `variant` per kind to the values the
  docs and painter share; `FAB` keeps `small`/`large` beside its colours because
  the one property carries both.
- **SplitButton dims as one control when disabled.** Its painter never read the
  disabled flag, so a disabled split pair kept the full primary container while a
  Button went grey. It now uses the same 12% container and 38% onSurface.
- **A disabled SearchBar drops its elevation and dims both icons.** The
  container kept the raised surface and the leading/trailing glyphs stayed at
  full strength while the value dimmed, so it still looked pressable. It now
  takes the 12% disabled container and the 38% onSurfaceVariant, with no shadow.
- **Menu rows stretch across the menu.** A short selected row used to highlight
  only its label width while the menu surface was wider. The menu's default
  `crossAxisAlign` is `stretch`; a design can still override it.
- **A CSS colour name keeps its spelling when it takes opacity.** `gray / 50`
  parsed to a resolved `Color` and lost the name, so the formatter rewrote it as
  `#808080 / 50`. The Color node keeps the name it was written with (and whether
  it was quoted); the formatter writes that back with the opacity suffix. A hex
  literal still normalizes through its RGBA value.
- **A Button's `gap` is part of its intrinsic width.** The layout used it between
  the icon/slot and the label but metrics still reserved the old 8dp, so an
  auto-sized pill grew shorter than its contents. The metrics now add the gap
  and a slot's 24dp box on either side.
- **A Switch shadow follows its track, and its label is a Text.** The outer
  shadow used the whole row, so it was painted behind the label too; it now
  starts from the 52x32 track. The label gained Button's type, wrap and
  decoration properties plus `labelColor`, so it is styled like a button label.
- **A bitmap's atlas copy is packed at the size it is drawn, not a power-of-two
  multiple.** The old loop halved until the copy was between 1x and 2x the quad.
  At exactly 2x, a bilinear sampler reads every other texel and the picture looks
  blocky; a 96px SVG drawn at 24dp showed that clearly, while the browser's
  vector render was smooth. The pack now sizes the crop to the drawn device
  pixels, so the sampler runs at 1:1 and the Go box filter does the reduction.
- **A row shape reads like Go: `type Ticket struct { ... }`.** The old
  `type Ticket { ... }` form is now a diagnostic, so a `.goi` type declaration
  looks like the Go it matches. The parser requires the `struct` keyword only
  on a `type` declaration; `goifmt` writes the keyword. The LSP completion and
  its documentation use the same spelling.
- **Named stores replace the design-wide `bridge`.** `store Auth { ... }` is one
  named contract: `store.Auth.username` reads a field, `store.Auth.login()` calls
  a handler, and `window.Store("Auth").SetData/SetHandler` writes from Go, and `Store.Get[T](field)` reads one typed value with a comma-ok result. A
  store in a page file is local to that page; a `*.store.goi` file under the
  asset container is global and scanned for every page, so one name is visible
  to every file. Store names are unique across the app, a file declares at most
  one, and a global file's name is its store's name. The asset loader keeps the
  source file on each declaration, so a local store is rejected in another
  page while a global one is not. `bridge`/`data` and the old `ui.SetData`,
  `ui.SetHandler` and `ui.OnEach` are gone; `ui.OnEachStore` is the list hook.
  A `*.store.goi` file may declare type shapes, has no root, props or setup, and
  is validated by `goicheck`, `goifmt` and `goipls` in store mode.
- **An event property is a function value, and inline handlers are Go.** A
  design passes `onClick: store.Auth.open` or `onClick: props.onOpen` without
  parentheses; a call is a diagnostic that names the bare value. When the
  handler needs supplied arguments or drives a node or window, the design
  writes `onClick: func() { store.Auth.open(row.id) }`. The lexer captures the
  body as raw Go, the schema records the loop variables the body reads, and the
  setup program's generated factory receives those values at call time. The
  payload is the function's parameters: a click has none, `onChange` takes a
  number, and `onScroll` takes `x`, `y`, `maxX`, `maxY` and `byUser`. This
  replaces the old call spelling and the reserved `event` value, and it keeps
  one signature rule for named and inline handlers.
- **Every setup file shares one interpreter, but no generated package keeps a
  package global.** Yaegi stores a package's globals in a shared frame per
  interpreter, so two setup files that both declared `props` and `store`
  overwrote each other's slots: the second file's `store` could read the first
  file's `props`, which showed up as a `reflect.Set` panic in a fragment with a
  local store. The generated factory now keeps `props`, `store`, the prop
  setter, store callbacks and the flush/sync closures as locals. A store
  handler method calls a `goiCall` field on its store value, so it reaches the
  instance that owns it. Only types and functions stay at package level, where
  Yaegi keeps them per package. This keeps the shared interpreter and its
  compiled imports, and a test asserts that a generated program declares no
  package variables. A setup method that reads `props` or `store` is rewritten
  to `goiCurrentProps`/`goiCurrentStore`, which read the state of the instance
  whose interpreted call is running; `programInstance` sets and restores it
  around calls, hooks and inline functions.

- **A key gives a loop row identity; `TableColumn.key` became `columnKey`.** A
  `for` fill used to remove every row and build it again, so an editing field
  lost its focus, a scroll its offset and an open popover its state. A
  `key` on a direct child of the loop body names the row: matching keys keep
  their nodes, update the loop scopes in place and move to the new order. All
  rows must have a key or the fill falls back to position; duplicate keys keep
  the first row and log a warning. A reused row re-evaluates its own
  `break`/`continue`: it is rebuilt only when the control now keeps more nodes
  than it has, and a moved break drops or builds the rows after it. The
  name `key` was already TableColumn's data-field name, which is now
  `columnKey`, so the common property has one meaning.

- **An in/out effect opens and closes its room over 100ms.** A row that appeared
  or left used to take its full box in the frame its visibility changed, so the
  rows around it jumped by a row height even though the picture animated. The
  layout now reserves a share of the child's main-axis box (LayoutSpace) that
  grows from 0 with the in and shrinks to 0 after the out has finished; the
  content keeps its full layout and the paint pass clips it at the moving edge.
  The gap after the child scales with it, and a hugging parent measures the
  opened share, so the content around the box follows the animation too. The
  100ms is fixed rather than taken from the effect, because the effect's
  duration is about the picture and the room must be gone by the time a removed
  row leaves the tree. A delayed in keeps the row closed until the delay ends.
  Flow containers are covered (Column, Row, Flex, Wrap); a Grid cell keeps its
  slot because its columns are shared, and a Stack/Positioned child takes no
  room in the flow.

- **A skeleton's variant picks its animation, and a wavy decoration scales
  with the text.** `Skeleton` gained `variant: shimmer` (the default, the band
  that used to be the only form) and `variant: pulse`, which fades the block
  towards the surface behind it instead of drawing a band: a card reads as one
  surface, and no second colour is needed. The wavy underline used to size its
  wave from the stroke, which is 1dp at body sizes, so it read as a straight
  line. The amplitude now follows the font size (and grows with a thick
  stroke), and the shader derives the wavelength from the amplitude, so the
  paint pass can scale the wave without the shader knowing the font size.

- **The room around an effect and a keyed row's move are one `flip` duration.**
  An in/out effect used to open and close the layout box itself, at a fixed
  100ms, so every design paid for the room animation whether it wanted it or
  not. The room is now a separate common property: `flip` is `0ms` by default,
  which changes the box in one frame (the pre-0.41.1 behavior), and any
  positive value is the time the box takes to open and close. The same
  duration is a keyed row's slide to a slot a fill moved it to. Before a keyed
  fill reorders the rows, each row node with a flip records its on-screen
  bounds (a running slide adds its offset, so a second reorder starts from what
  the reader sees); after layout, the difference to the new bounds starts an
  eased paint offset that ends at zero. The offset is added to the walk origin
  rather than translated after the ops are emitted, so a child's own clip and
  rounded corners move with the row while the ancestor clip still cuts it at
  the parent's edge. A row the fill did not move starts nothing, and an
  inserted or removed row's neighbours move with the room animation instead,
  which is why the two share one duration.

- **A fragment used in a loop gets one setup instance per row.** The loader
  stamps an import site with a single scope id, so every loop row of one
  fragment shared the same interpreted state: an open or editing flag on one
  row reached its siblings as soon as they repainted, and every inline handler
  of that fragment read the props of the row that was built last. The builder
  now gives a fragment root a fresh runtime id when it is built inside a loop
  row, or inside another per-row fragment, and nodes carry it; the setup
  registry keys its instances by that id. Compile-time caller references
  (`CallerScope` and a prop's `Scope`) are mapped to the caller's runtime
  instance by walking the ancestors, so a nested fragment or a prop callback
  reaches the copy of its own row. A removed fragment root gives its state
  back through a release hook, so a list that adds and removes rows does not
  accumulate one interpreter instance per row it ever held.

- **The browser loop yields between frames.** The Go program runs on the page's
  main thread, and a frame that still needs another one used to loop without
  blocking. requestAnimationFrame and the compositor then never ran, so a
  transition advanced in the tree while the canvas showed only the frame it
  ended on: the auth example's slide from login to register appeared as a
  jump. The desktop loop blocks in a vsync acquire; the browser build now
  waits up to one display refresh after each frame, which lets the page present
  it and wakes early on the next animation frame. An app with `MaxFPS` set
  already sleeps on a timer, so it skips the extra wait.

- **Paint culls subtrees that cannot reach the clip, and a scroll extent is
  measured once per pass.** Paint walked every node of a scroll container even
  when its box was far outside the viewport: it emitted the ops, shaped the
  text and sent GPU instances the shader then discarded. On top of that, every
  read of a scroll container's content extent scanned all of its children, and
  paint read that extent once per child, so a long list cost time quadratic in
  its row count. The walk now skips a subtree when its box, grown by the
  deepest shadow (or a component's M3 elevation, which the shadow cell does not
  hold), misses both the content and the shadow clips. Floating surfaces (a
  popover panel), Heroes (which collect their flight from the ops they paint)
  and rotated or scaled subtrees always walk, since they paint outside the box
  layout gave them. A scroll container caches its extent for one paint pass,
  invalidated by layout dirt. On the paint benchmark with 2000 rows of a
  scrolling column this dropped a frame from about 32ms to 0.33ms and its ops
  from 2000 to 16; a 1000-rectangle column went from 8ms to 0.1ms.

- **A scroll container can window its range loop.** Paint culling made an
  off-screen row cheap to draw, but it still built every row's nodes, ran every
  fragment's setup and let layout walk the whole list. `virtual: auto` makes a
  direct `for` loop of a scroll container build only the rows its viewport
  shows, plus a quarter screen of overscan on each side. The loop measures each
  row's main-axis size from the layout it already got, keeps an estimate for
  rows it has not seen, and places the window after a blank leading node whose
  size is the measured prefix. The full extent comes from the model, so the
  scrollbar and the scroll offset still describe the whole list. Two window
  nodes keep a footer or any sibling after the loop at the true end. `Table`
  uses the same model with `VirtualLead`/`VirtualExtent` instead of spacers, and
  its selection and stripes use a row's data index so they survive the window
  moving. A loop that cannot be placed that way (nested, over a handler result,
  with continue/break, in a container that lays its children out itself, or
  with a non-start main-axis alignment) falls back to building every row and
  warns once. Without `virtual`, behavior is unchanged. The paint benchmark's
  5000-row frame went from 8-9ms to 18µs, and a 100,000-row frame costs the
  same 18µs because only the window is built; a scroll frame that crosses a
  window costs about 0.6ms at 100,000 rows.
- **Drag and drop is one tree-owned session, with a paint-copy ghost.** A press
  inside a `Draggable` waits for the usual 8dp slop, then starts one
  `tree.Drag` state shared by input, hit-testing and paint. A `GestureDetector`
  with `dragHandle` limits where a grab may start; without one the whole
  wrapper is the handle. The ghost is not a second widget tree: paint copies the
  source's ops, translates them to the pointer, replaces their clip with the
  window, and appends them after the page while the source stays in place at
  35% opacity. This avoids a `$feedback` slot and keeps the design's source
  content as the thing the reader sees. `Flex` owns list semantics because it
  already has an axis and scrolls by default; its direct `Draggable` children
  are the only items the reorder index counts, so headers and other siblings do
  not shift the data indexes. A drop onto the source list uses `onMove`; a drop
  onto another list or a `DropTarget` uses `onDrop`, so one release never moves
  the same item twice. Auto-scroll lives in the existing interaction tick and
  scrolls the nearest scrollable ancestor of the pointer. Desktop file drops use
  SDL's paths; the web build would need `File` bytes and is deliberately not
  part of this first cut.

## Android

**A resume rebinds the surface instead of restarting the renderer.** Android
destroys the activity's `ANativeWindow` with the surface when an app is
backgrounded, so a swapchain built on the old handle presents nothing and the
returning app shows a blank window. The platform reports the changed handle and
`render.GPU.RebindSurface` builds a new wgpu surface from it, reconfigures, and
drops the cached multisample and backdrop targets that were sized for the old
one; the adapter and device are kept, because re-creating them would cost the
pipelines and the font library too. The alternative — tearing the renderer down
and building it again — would also lose every texture the app had loaded.

**The generated phone project carries the design's icon and the scheme's
background.** A new `AndroidManifest.xml` with no icon opens as the Android
robot, and a window with no background is black until the first frame, which
was a visible gap after Android 12's splash. `goi run -d android` writes one
launcher PNG per density from `goi.yaml`'s icon (the goi mark when a project
names none), and a theme whose window background is the framework's surface
role in the light and dark schemes, with the icon on the splash. Both are only
written when missing, and the manifest is patched only where it still says what
goi generated, so an app that tuned its own resources keeps them.

**The splash is a view in the activity, not the platform's splash API.** Android
dismisses the system splash when the activity first draws, which is before the
design has loaded, so the bare SDL surface showed for about a second. Holding it
with `SplashScreen.setKeepOnScreenCondition` is not an option: the method is
missing from the public `android-36` stubs, so it is a hidden API. Instead the
generated activity adds a full-screen view over the surface with the launcher
icon on the theme colour, and removes it when the library deletes a marker file
in the app's own directory; `ui.FrameCount` is what the library waits on, so the
splash goes away on the first presented frame and not a frame sooner. A ten
second deadline covers an app that never draws.
- **RTL is a window direction, staged from the flow outwards.** `Window.direction:
  rtl` mirrors horizontal flow (`Row`, toolbars, menu bar titles, tabs, the
  navigation bars), swaps a column's cross-axis start and end, puts the first
  split-view pane on the right, and hangs menus, popovers and context menus from
  the right edge. `Text` with no written align follows its own paragraph's base
  direction; a written start/end follows the window, so one design works both
  ways. Text fields, button and row internals, horizontal scrolling and tables
  are not mirrored yet; mirroring inside a component means changing its painter
  and every paint-derived hit box together, which is the next stage rather than
  a switch. The split view carries the flag so paint, its panes and the divider
  drag cannot disagree.
- **RTL, stage two: component internals mirror by branch, not by transform.**
  Button, Chip, Checkbox, RadioButton, Switch, ListItem, MenuItem, TreeItem,
  Accordion, TopAppBar, NavigationItem, Banner, Snackbar, Select and Pagination
  each place their leading and trailing parts on the side the direction asks
  for. Paint and layout share the same edges (a slot's box, a menu panel's
  anchor, the split view's panes), so no mirroring transform is applied to a
  finished display list: doing that would move the glyphs of a text field and
  desync every paint-derived hit box. Text fields, sliders/ratings, tables,
  horizontal scrolling and Wrap/Grid runs are still LTR and documented as the
  next stage.
- **RTL fields right-align the value and mirror the caret by the paragraph's
  base direction.** A single-line field in an RTL window puts its value box
  against the leading edge and its icons/slots on the opposite sides. A caret
  index maps to `boxRight - prefix` for an RTL paragraph and to
  `boxRight - lineWidth + prefix` for an LTR one, so clicking and typing agree
  with what is drawn for a single-direction value; a mixed paragraph falls back
  to its base direction. The value does not scroll in RTL yet: it clips at the
  leading edge, which keeps the end of a long value in view. TextArea, sliders,
  tables and horizontal scrolling remain the next stage.
- **RTL text areas, sliders and ratings mirror per line and per axis.**
  A TextArea right-aligns each line and maps a press from the line's own base
  direction, so an Arabic line starts at the right and a Latin line is
  right-aligned with its caret measured from the line start; selection
  rectangles use the same map. A slider keeps its distance-from-the-leading-end
  logic and flips the screen position, so its minimum is on the right, its icons
  swap caps and its pointer fraction is `1-frac`; a rating places star 0 on the
  right and counts the filled stars from there. Tables, horizontal scrolling
  and Wrap/Grid runs remain.
- **RTL, stage five: wrap, grid and table columns.** Wrap mirrors each cell
  box inside the content box, so runs fill right to left and mainAxisAlign and
  margins stay logical; Grid and masonry mirror the column position and swap a
  cell's horizontal start/end alignment. A table mirrors its columns and cells
  within the row width, mirrors a cell's internal run, swaps the header label's
  alignment, puts the sort arrow and the resize edge on the left, and measures
  a resize drag in the opposite direction. The table's horizontal scroll offset
  is still LTR; a table wider than its frame is the remaining case, with
  horizontal scrolling and carousels.
- **RTL horizontal scroll shows the right end at offset zero.** A scrolling
  row mirrors its cells within the whole scrollable extent (`max(viewport,
  content)`) instead of the viewport, so overflow stays at non-negative
  coordinates. The display shift becomes `offset - max`, the horizontal wheel
  and drag invert direction, and the scrollbar thumb starts at the right and
  drags left. Carousels are deliberately excluded from that shift until their
  card layout is mirrored; they keep the LTR offsets. The table's horizontal
  offset uses the same shift.
- **Navigation is a path router, not a stack of pages.** `Router` matches its
  `path` against `Route` children, first match wins, and `Push`/`Replace`/`Back`
  own the history. The location is a property so the design can bind it; the
  matched route is the only visible child, so layout, paint and the
  accessibility tree follow without a second tree. Parameters and the query are
  read from Go (`Param`, `Query`) because the design language has no call
  expression. The phone's back button steps the first visible router with an
  earlier entry before it closes the window.
- **Page transitions are the Router's, driven by the enter/exit engine.**
  A path change picks the Route before the frame's visibility pass; the
  outgoing Route keeps its box while its effect plays, and the entering page
  paints above (on Back the leaving page stays above, so the page beneath is
  revealed). `pageTransition` names fade, slide, slideUp, zoom or fadeThrough,
  `duration` sets the length, and a Route can override the animation. The
  direction comes from the root history index, so nested routers mirror a Back
  too. The Router owns a Route's `in`/`out`; the design's effect cells do not
  drive a page move.
- **A nested Router matches the outer `*` capture.** The inner router reads
  the remainder of the nearest ancestor router's active match, so `/settings/*`
  gives `/settings/profile` to an inner router as `/profile`. A push on the
  inner router composes the outer matched prefix and goes through the root's
  history; inner Back/Forward/CanBack are the root's. A leaving page keeps its
  inner router frozen instead of re-matching in the background, and only the
  root fires `Changed`.
- **Reduced motion is one tree flag that every framework animation reads.**
  Enabling it makes property transitions, enter/exit effects, accordions,
  keyed flips, tweens, switch handles, floating labels, theme fades, press
  ripples and page transitions land on their end state in one frame, and the
  decorative paint loops (waves, shimmer, loading shapes, nav indicator, hero
  flights) hold still instead of asking for frames. Android seeds the flag from
  `ANIMATOR_DURATION_SCALE`/`TRANSITION_ANIMATION_SCALE` on resume; the desktop
  reads `GOI_REDUCED_MOTION`; `App.SetReducedMotion` is the explicit switch and
  wins over the platform. Scrolling physics and media/SVG content keep their own
  timing.
- **High contrast is a level on the seed scheme, not a second palette.**
  `NewThemeFromSeedContrast(seed, dark, level)` keeps the hue and role names and
  pushes foreground, outline and filled tones apart, clamped to 0..1. Defining
  the high-contrast scheme under the same name as the standard one lets the
  design keep its `theme:` and the change crossfade like any scheme (or snap
  under reduced motion).
- **One root Router per window, with a direct handle.** Two roots make the
  window's `router` ambiguous, so the checker and the loader reject a second one;
  a Router inside a Route is nested and still allowed. Go finds the root with
  `Window.Router()`, and setup/inline code gets a `router` proxy wired to the
  tree (`push`, `replace`, `back`, `forward`, `reset`, `openURL`). A nested router
  keeps its id proxy (`settingsTabs.push(...)`) and composes the outer prefix.
  The router proxy is emitted inside the generated setup factory, like the
  window proxy, so no mutable package global is shared across interpreted files.
- **Nested routers were removed; a window has exactly one Router.** The
  inherited `*` remainder, prefix composition and frozen leaving-page state
  made two navigation models to explain and test. A Router is one page matcher
  with one history; another can be reached as a flat route instead. The checker
  and the loader reject a second Router, and the setup `router` handle plus
  `Window.Router()` keep addressing it without an id.
- **Secrets live in the OS keyring, with no plaintext fallback.** One
  `ui.SecureStore(service)` maps to Android Keystore AES-256-GCM with private
  preferences, and to go-keyring on the desktop (macOS Keychain, Windows
  Credential Manager, Linux Secret Service). A platform without a backend
  returns `ErrSecureUnsupported`. The Android key is not auth-bound yet:
  `ui.Authenticate` is a separate BiometricPrompt gate, so a caller that wants
  a fingerprint checks it before reading. The storage calls block, and the
  Android activity poll carries them, like the file picker; the docs say to run
  them off the UI goroutine when the UI must paint.
- **A published Audio owns the system media session.** `mediaSession: true`
  makes one Audio the session source; the state is published as JSON and an
  Android foreground service (mediaPlayback type, partial wake lock, MediaStyle
  notification) mirrors it to the lock screen. Transport commands come back
  through the activity's native bridge and are applied on the UI goroutine, so
  the notification, the headset buttons and the in-app bar share one player.
  The service appears only after playback starts, and the paused frame loop
  keeps ticking a published audio so its clock, state and commands still move
  while the phone draws no surface. Desktop has no session; the props are
  ignored there.
- **Submenus are `MenuItem`s with their own `$menu` slot.** A `MenuItem` that
  declares `$menu` behaves like a menu surface of its own: it paints a trailing
  `chevron_right`, reports expanded state to screen readers, and its `Panel`
  floats beside the row. Layout places it on the trailing side (mirrored in
  RTL); paint and hit-testing share `placeSubmenu`, which flips the panel to
  the other side near an edge and clamps it vertically. Hover opens the branch
  under the pointer and closes branches left behind; a press opens it on touch.
  Picking a nested item closes every open menu, while the parent row no longer
  fires a click of its own.
- **The command palette is a window-wide overlay component.** `CommandPalette`
  has zero layout size and paints after the regular tree walk, like a
  fullscreen video, so it covers the whole window from wherever it is declared.
  Its rows are painted from Go-registered commands, not nodes; paint and input
  share `paint.CommandLayoutOf`. The search field reuses the common field text
  and IME path (`isTextField`), and the interactor keeps focus on the open
  palette. Commands carry a display shortcut hint only.
- **Global shortcuts live on the window and replace rather than stack.**
  `Window.BindShortcut` parses specs like `Mod+K` or `Ctrl+Shift+P`, matches
  modifiers exactly (with Mod meaning `Mods.Control`), consumes the key before
  terminal, text field or focus handling, and replaces a binding of the same
  combination. Bind clears the table because a hot reload re-runs Bind. A
  shortcut requires Mod, Ctrl, Alt or Super, so plain and Shift-only typing
  never triggers an accelerator.
- **Dismissible and RefreshIndicator are gesture wrappers, not paint tricks.**
  `Dismissible` keeps the offset on the wrapper and paint, hit-testing and
  `absoluteRect` shift its child by it, so a button inside a moving row stays
  where it is drawn. A swipe starts only after the 8dp slop and only on the
  wrapper's allowed axis; release past 40% eases the child out, hides the
  wrapper and emits the direction, while a shorter swipe eases back. The node
  is hidden rather than deleted because the framework has no delete API; the
  app drops its data row and may call `Reset`. `RefreshIndicator` watches a drag
  that could not scroll further at the top of a scrollable child; it consumes
  the excess pull (the edge glow stays out of the way), fires after 64dp and
  keeps a spinner frame loop while `refreshing` is true.
- **Forms validate by field id and borrow the field's own error line.**
  `Form.SetValidator` registers a function against a descendant id; submit
  reads the field's current value, writes the returned message into the shared
  `error` and `supporting` cells, and remembers the line it replaced so editing
  or `Reset` restores it. Validation order is registration order, and
  `FirstInvalid` names the first failure for focus. Enter in a single-line field
  inside a form takes the form path; `Window.SubmitForm` gives a button the same
  focus-and-reveal behaviour. The event is `onSubmitForm` because `onSubmit`
  already carries a text field's value. Fixing the reveal exposed that
  `ScrollToChild` measured a nested field from its immediate parent; it now sums
  the bounds up to the scrollable.
- **Plural and gender forms are catalog keys with suffixes, not a template
  language.** `cart.items.one` and `cart.items.other` are ordinary flattened
  JSON entries; `tn("cart.items", n, …)` picks the CLDR category, falls back to
  `.other` and then the bare key, and then fills the pattern's verbs. `tg`
  does the same for a free-text gender suffix. The category rules cover the
  common English, Romance, Slavic and Arabic families; a language without a
  rule treats 1 as one and everything else as other. Number and currency use
  `golang.org/x/text/number` and `currency`, so digits, separators and symbols
  come from CLDR rather than a hand-written table.
- **Dates keep a small month-name table.** `x/text` exposes number and currency
  formatting but no public locale date formatter, so `FormatDate` owns short,
  medium, long, time and datetime patterns plus month names for the common
  locales, falling back to English month names. Dates parse ISO, RFC 3339 and
  Unix timestamps. The design builtins (`tn`, `tg`, `formatNumber`,
  `formatPercent`, `formatCurrency`, `formatDate`) and the App methods share the
  same functions, so Go and `.goi` cannot disagree.
- **Advanced table features stay on the node table, not a parallel data
  grid.** Filtering and grouping only change `TableRows`, which layout, paint
  and hit-testing already share, so hidden rows leave no stale cells behind.
  Group bands are layout-reserved gaps (`TableGroupHeaderHeight`) painted by the
  table; panic-free hit-testing comes from the rows' real bounds. Column order
  moves the column and each row's cell node together so selection, sorting and
  cell values keep their existing meaning. Frozen columns are a paint overlay
  plus a hit-test pre-pass over the frozen strip; the overlay repaints the
  surface, header band, stripes and cells at fixed positions over the scrolled
  content, so no second copy of the tree is needed. Cell editing reuses the
  common text editing path with a `TableCell` edit buffer and a compact overlay
  surface; the committed value updates the cell's `value` and first `Text`
  child and emits a display-indexed `CellEditEvent`.
- **Both editors extend the shared text-field editing path.** `Code` with
  `editable: true` keeps its Chroma highlight blocks and adds caret, selection
  and IME through the ordinary field key handling; the code-specific geometry
  is just `CodeBox`, hard line breaks, 13dp advance and a caret-driven line
  scroll, so no parallel edit buffer exists. `RichTextEditor` stores one style
  byte per plain-text byte beside the normal `Component.Text`; edits map the
  style array through the common prefix/suffix diff, which makes typing,
  deleting, paste and IME inherit and preserve runs without a tree of spans.
  Formatting toggles apply to the component selection (and Ctrl+B/I/U), while
  `Spans`/`SetSpans` are the persistence boundary. Painting wraps with the same
  `TextAreaLines` helpers input uses, so caret, selection and pointer agree.
- **Touch tooltips are a long press, not a tap.** Hover is the desktop path;
  a half-second hold on a tooltip's child pins `Hover` on the wrapper so the
  same paint path draws the bubble, and the next press elsewhere or a move past
  the 8dp slop clears it. A quick tap still reaches the child's click.
- **The carousel mirrors as a whole strip in RTL.** Layout computes item slots
  left-to-right and mirrors each inside the content width, so the leading card
  starts at the right edge and the existing offset-driven shrink/grow logic
  keeps working. ScrollShift, drag and scrollbar mapping no longer special-case
  Carousel, and the overlay labels align end in RTL.
- **Grid spans use one shared placement pass.** `colSpan` and `rowSpan` are
  common child properties; a Grid runs a row-major occupancy pass that skips
  occupied cells and wraps a span that does not fit, then derives row heights
  from single-row children and grows the last row of a spanning item when its
  height needs more room. Normal grid layout, natural height and the span-aware
  width estimate all read the same placement. Masonry keeps its shorter-column
  packing and ignores spans.
- **Spring is a timing function, not a separate scheduler.** `SpringCurve`
  evaluates an underdamped harmonic oscillator over the transition's
  normalized duration (zeta 0.55, omega 10), forced to exact 0/1 at the ends,
  and is exposed as the `spring` timing keyword for transitions and enter/exit
  effects and as `ui.Spring` for tweens. Retargeting keeps the existing
  transition interruption rule, so a spring reverses from the current value.
- **Custom paint is a Canvas node plus a Go painter interface.** `Canvas` is a
  plain non-component box with only common properties; Go installs a callback
  through `SetPainter`, and the callback receives a `tree.CanvasPainter`
  interface implemented by the display-list builder, so `tree` stays free of
  m3/paint imports. Primitives map directly to existing vector ops (rounded
  rects, circles, arcs, rotated capsules, text) and expose theme roles with
  `Color(role)`. `DrawPath` stores move/line/quad/cubic/close commands; curves
  are flattened at device scale, strokes use capsule segments with round joins,
  and fills are nonzero-winding CPU rasters stored in reusable per-canvas
  bitmap slots so the renderer updates the atlas region in place instead of
  allocating a new image every frame. Painting is clipped to the canvas box and
  radius; repaint follows normal dirty tracking and `Invalidate()`.
- **Scheduled notifications use OS alarms on Android and a process timer on
  desktop.** `NotifyAt` returns an ID and `CancelNotification` removes it; the
  desktop flavor keeps a `time.AfterFunc` map for as long as the process runs,
  since no cross-platform desktop scheduler exists without a background service.
  Android queues JSON schedule/cancel requests through the existing 200ms poll;
  the generated activity arms `AlarmManager` (exact when permitted, otherwise
  `setAndAllowWhileIdle`) and a generated `GoiAlarmReceiver` posts the
  notification from intent extras, so delivery does not depend on the app
  process staying alive. IDs are timestamp-derived so a restarted process is
  unlikely to replace an old alarm. Notification permission requests hold both
  immediate notes and pending schedules until answered.
- **Window geometry persistence is opt-in and lives in the UI layer.**
  `App.RememberWindowState(name)` before `LoadWindow` loads a small JSON file
  from the user config directory, applies a display-fitted normal rect before
  window setup, and restores maximized unless the design wrote that property.
  The platform window tracks the last normal (not maximized/minimized/fullscreen)
  geometry from move/resize/restore events so closing a maximized window keeps
  sane bounds; `gpuDriver.close` saves it before destroying the window. Wayland
  ignores positions and browser/Android builds are no-ops; corrupt files are
  ignored rather than blocking startup.
- **The inspector is a paint overlay over the pointer's hit node.** The
  interactor exposes whether the pointer is inside the window; while
  `App.ShowInspector` is on, the driver resolves the topmost node under the
  pointer, passes its window rect and a kind/id/size label into the display
  list, and keeps the frame loop painting so the highlight follows movement.
  The overlay paints after the command palette and clamps its chip inside the
  window, using current theme roles. `Window.InspectAt` exposes the same hit
  test to Go with a small `NodeInfo`; no property panel or pinned selection yet.
- **Golden tests snapshot layout and display-list commands headlessly.**
  `ui/uitest.Build` runs parser, schema, tree, layout (embedded Roboto/Material
  Symbols measurer), theme role resolution and paint into a deterministic text
  snapshot; `Golden` compares/writes `testdata/<name>.golden` with `-update`.
  Decorative loops freeze with ReducedMotion and clock zero. This is honest
  about not being a pixel rasterizer (no GPU or software screenshot path yet),
  but catches geometry/color/text/border/shadow/clip/transform regressions in
  plain `go test`.
- **Autofill is a per-field hint on the focused platform text view.** Editable
  components gain an `autofill` enum; `imeSync` publishes the focused field's
  hint, label, value, semantic id and bounds as JSON through platform state.
  The generated Android activity replaces SDL's hidden keyboard view with a
  subclass (`org.libsdl.app.GoiTextEdit`) before SDL creates it, so Android's
  AutofillManager sees one real text view at a time with hints, label, value and
  bounds, and fills it via the accessibility setText action. Obscured fields
  default to `password`; `off` disables. Desktop has no standard custom-window
  autofill hook, so apps use SecureStore prefill/save there.
- **Pixel screenshot goldens reuse the real renderer offscreen.** `render.NewHeadless`
  requests an adapter without a surface, picks RGBA8Unorm, initializes the same
  text/image atlases and pipelines, and draws into an offscreen texture that is
  copied back to an RGBA image. `uitest.Scene.Image/ImageAt` expose it;
  `GoldenImage` compares PNG goldens with a small per-channel tolerance for
  driver rounding and updates with `-update`. Backdrop blur and theme wipe need
  the surface passes and return an error in headless mode; the UI test package
  blank-imports purego so goffi has its fake C runtime even when a test binary
  does not import the platform package.
- **Native app menu is a UI model with a macOS NSMenu backend.** `Window.SetAppMenu`
  accepts `AppMenu`/`AppMenuItem` values (label, ID, shortcut, disabled, checked,
  separator, submenu); `Window.OnMenu` maps IDs to UI-goroutine handlers, queued
  through `App.Post`. On macOS the platform layer talks to the Objective-C
  runtime through purego (no cgo headers), builds NSMenu/NSMenuItem objects,
  sets a target with a `goiMenuAction:` callback, and sets NSApp.mainMenu with an
  application menu containing Quit. Other platforms return
  `ErrMenuUnsupported`; Linux has no standard global menu bar and apps use the
  in-app Menubar there. Bind clears menu handlers like shortcuts.
- **Windows native menu uses user32 plus a comctl32 subclass.** The Win32
  backend reads the HWND from SDL's `SDL.window.win32.hwnd` window property,
  builds HMENUs with CreateMenu/CreatePopupMenu/AppendMenuW, installs the bar
  with SetMenu, and subclasses the window with SetWindowSubclass to intercept
  WM_COMMAND and shortcut WM_KEYDOWN/WM_SYSKEYDOWN events (Mod maps to Ctrl)
  before chaining to DefSubclassProc. No cgo or extra dependency. Linux/Android/
  browser still return ErrMenuUnsupported and use an in-app Menubar.
- **Secondary windows are child App instances driven by one group loop.**
  `App.OpenWindow` loads a second design from the primary assets into a child
  App that shares fonts/themes/language/display preferences and owns its own
  tree, GPU renderer, input sink and caches. The root `runWindowGroup` loop
  polls every window, frames dirty/animated windows, paces the group, and waits
  once with `platform.WaitAny`. Platform SDL event pumping now queues events by
  SDL window id (global events broadcast to all windows); hit tests are keyed by
  window pointer and SDL cursors/metal views are per-window or freed at
  shutdown. Window.Close closes one window, the app exits on the last close or
  App.Quit; child windows skip hot reload; Android/browser report unsupported.
- **Stepper is a container of Step children with one-dimensional placement.**
  A Stepper fills its width, giving horizontal children equal columns and
  vertical children stacked rows sized from label/supporting lines; paint draws
  connectors behind the discs and each Step draws number/check/error disc, label
  and supporting text with theme roles and RTL mirroring. Linear mode only lets
  presses reach steps up to Active; selecting sets Active and emits Select.
  Step has no children and is documented inside the Stepper page.
- **Timeline is a simple vertical feed of TimelineItem rows.** Layout stacks
  each row at its time/label/supporting line height; paint draws the rail
  behind markers and each item draws either a small dot or a tinted icon circle
  plus ellipsized text lines. Item color/error drive the marker tint; lineColor
  overrides the rail; RTL mirrors the rail to the trailing side.
- **TransferList is a self-painted dual list over an index list.** `options`
  holds the labels and `selectedIndices` lists the target pane's option indexes,
  normalized and kept in option order in both panes. Geometry lives in
  `tree.TransferLayoutOf` so paint and input share the pane, row and button
  rectangles; the component keeps one cursor per pane and scroll offsets that
  paint and input clamp to the visible row count. Arrow buttons move only the
  highlighted row (keyboard Enter/Space does the same); moving emits Select with
  the moved option's index. The panes mirror sides, icons and text alignment in
  RTL.
- **QRCode and Barcode are self-painted scannable components backed by pure
  Go encoders.** `internal/qr` implements byte-mode QR versions 1-10 with
  automatic version selection, Reed-Solomon blocks, all eight masks, penalty
  selection and a UTF-8 ECI 26 header for non-ASCII data; `QRCode.Matrix`
  caches the matrix keyed by data and error correction. `internal/barcode`
  implements Code 128 with Code C for even-length digit strings and Code B for
  other printable ASCII. Paint draws a white full-box background first so the
  common background property can replace it, then dark modules/bars in the
  foreground colour; invalid or too-long payloads draw a short error label in
  the scheme error role instead of failing silently. Both are square/box-sized
  by layout's natural-size cases and carry the image semantic role.
- **TreeTable is a hierarchical Table variant reusing TableColumn, TableRow,
  and TableCell.** Root rows are direct children; child rows are nested inside
  their parent TableRow. Layout zeroes all row subtrees before placing visible
  rows, positions nested rows in their parent row's coordinate space, and
  measures row heights with the first cell narrowed by its indent+chevron lead;
  paint has its own pass for row bands, separators and mirrored chevrons while
  cells/headers use the existing cell/column painters. TableRow does not clip its
  children when it belongs to a TreeTable so nested rows paint and hit-test
  below the row box. Selection stores row flags (single and multiple) so
  collapsing rows above a selected child preserves the selected row; RowDepth,
  Rows and TreeCellLead keep layout, paint and input geometry in sync. TreeTable
  does not add sorting/filtering/editing; its scope is hierarchy, expansion,
  selection, scrolling and sticky headers.
- **Browser builds write an installable offline PWA shell beside the wasm.**
  `goi build --os js --arch wasm` now also writes index.html, wasm_exec.js,
  manifest.webmanifest, resized 192/512 icons (from `goi.yaml` icon or a
  generated fallback), and service-worker.js; `buildProjectForServe` skips these
  sidecars so the dev server keeps its own HMR page. The service worker
  precaches the app shell, serves navigations network-first with cached
  index.html fallback and other same-origin GETs cache-first, and names the
  cache from a SHA-256 of the wasm, manifest and icons so rebuilds replace old
  caches.
- **Advanced flat chart kinds reuse ChartData and the shared chart input
  pipeline.** HeatmapChart treats series as rows and categories as columns,
  colouring cells between surfaceContainerHighest and primary with optional
  cell values and axis labels; FunnelChart and TreemapChart read the first
  series, colour stages/tiles from the query's per-category colors or the theme
  palette, and expose their hit rectangles through ChartLayout fields
  (Cells/Funnel/Tiles). Treemap uses a squarified layout with a 2dp grid inset;
  funnel trapezoids are drawn as thin horizontal strips so they use the existing
  rounded-rect display list, and all three kinds share hover tooltips, click
  selection and ChartLayoutOf geometry so paint and input cannot drift.
- **CandlestickChart follows ChartData's four-series convention** (Open, High,
  Low, Close in order) so it shares ChartSeries authoring, SetData, scaling and
  input without a new data type. Missing OHLC values fall back to open and
  highs/lows widen to cover the body; ChartLayout stores per-category candle
  wick/body geometry (ChartCandle) shared by paint, hit-testing and tooltips.
  Rising candles use scheme primary and falling candles error; wicks are 1dp
  lines and bodies rounded fills with an OnSurface outline when selected.
- **System tray uses SDL3's tray API in one desktop backend.** Window.SetTray
  converts an image.Image to RGBA, creates an SDL surface/tray/menu through
  purego, keeps the pixel slice and callbacks alive in the process tray state,
  and replaces the old tray on subsequent calls; ClearTray or a nil icon
  removes it and sdlQuit destroys any tray before SDL_Quit. Tray callbacks
  route through Window.traySelected and App.Post like native menu clicks;
  Bind clears tray handlers. Android and browser stubs return
  ErrTrayUnsupported. SDL tray menus support checkable buttons and submenus but
  not separators, so TrayItem has no Separator field.
- **SankeyChart uses SankeyLink authoring children detached into Data.**
  schema allows SankeyChart/SankeyLink only in that relationship, and the tree
  adopts links on build (SetLinks replaces data for Go). Layout builds a node
  index in first-appearance order, assigns longest-path levels with Kahn's
  algorithm, scales columns with one global unit so link thickness matches
  across columns, and routes forward links as cubic bands between source-right
  and target-left stacks. Paint draws bands as vertical strips, node bars and
  label pills (surface veil for middle columns), and hover tooltips; SankeyHit
  checks nodes then links (Data index), with node clicks emitting Select and
  link clicks LinkSelect. Cyclic/back links are ignored rather than drawn.
- **Chart zoom/brush is windowed through Chart indexing helpers.** Zoomable
  cartesian kinds (Line, Area, Bar, Scatter, Candlestick, Heatmap) keep a
  viewLo/viewHi original category window; CategoryCount/CategoryLabel/DataAt
  transparently map visible indexes so ChartLayoutOf and existing painters work
  unchanged, while OriginalCategory maps back. Wheel over the plot zooms around
  the pointer, drag pans when zoomed and not brushable, and Chart.BrushLo/Hi
  store an inclusive original range painted as a clamped plot band; brush drags
  emit BrushEvent on release. Input uses a chartDrag gesture separate from chart
  clicks so click-to-select still works when no drag happened. Non-zoomable
  kinds ignore the props; value-axis zoom and kinetic panning are out of scope.
- **Auto-update lives in the ui/update package with manifest + SHA-256
  verification.** Check compares dotted versions, requires HTTPS (HTTP only for
  loopback), resolves relative asset URLs, and selects assets by GOOS-GOARCH map
  key. Download stages in the executable's directory to keep the final replace
  atomic on Unix, verifies size and SHA-256 while streaming and removes partial
  files on failure. Install re-verifies the staged file; Unix renames it over
  the executable, Windows writes a cmd helper that waits, swaps and starts the
  new binary after exit, macOS .app bundles/Android/browser return
  ErrUnsupported. No manifest signing beyond HTTPS, delta updates, rollback or
  scheduler are included.
- **Mixed bidi caret geometry shares the text package's run ordering with
  shaping.** text.CaretX/CaretIndexAt/SelectionRanges/CaretStops group text into
  bidi runs with byte bounds and visual x, mapping logical byte indexes to
  line-local x and back. Field/SearchBar/TextArea paint and input use the same
  helpers for caret, per-run selection spans and click hit-testing; arrow keys
  move between visual caret stops within the current logical line, falling back
  to logical rune/newline movement only at multiline edges. Boundary positions
  take the next run's logical start so each visual column maps to one caret;
  tests updated for the corrected mixed-direction click behavior in RTL windows.
  Emoji/font-fallback segments and RichTextEditor per-run styles still use the
  plain text metric for caret mapping.

- **Android launcher shortcuts and the home widget are generated Android
  resources, not runtime Go APIs.** goi.yaml's `android.shortcuts` (max five,
  validated id/label/url with `<scheme>://shortcuts/<id>` default) produces
  `res/xml/shortcuts.xml` with `ACTION_VIEW` intents that target the generated
  `MainActivity`, so taps reuse `onNewIntent` and `ui.TakeOpenURL`. `widget`
  adds a `GoiWidgetProvider` plus a static two-line layout that launches
  `MainActivity` on tap; no live widget updates or background process are
  attempted. Generated files carry the standard generated marker so reruns
  refresh them, hand-edited files are kept, and clearing the yaml settings
  removes generated files and marker-delimited manifest blocks idempotently.

- **Motion sensors use SDL's sensor subsystem; location uses an Android
  activity bridge.** platform.OpenSensors initializes SDL_INIT_SENSOR lazily,
  opens the first accelerometer/gyroscope IDs, and returns
  ErrSensorsUnsupported when neither opens (desktop, browser). The event pump
  calls SDL_UpdateSensors on the UI thread and a mutex serializes SDL calls with
  background Read calls; handles close on Close or SDL shutdown. ui.Locate is
  blocking and queues an id through the generated Android poll; the activity
  requests updates from enabled GPS/network providers, answers the first fix,
  falls back to the best last-known location after 15s, or returns denied/
  timeout/unavailable codes. Desktop/browser return ErrLocationUnsupported;
  permission is requested separately through ui.RequestPermission and must be
  declared in goi.yaml.

- **Screenshots and PDF export render from the live tree with goi's GPU
  pipelines.** Window.Screenshot builds a fresh paint.List (running layout first
  when dirty) and renders it through a temporary headless GPU configured with
  the app's registered fonts and system-family resolver, at the window's device
  scale. HiDPI screenshots therefore match logical-to-device scaling. PDF is a
  single-page image document: WritePDF compresses RGB rows with zlib, fits the
  image into A4/custom points with margins and landscape support, embeds a
  UTF-16BE title for non-ASCII, and SavePDF wraps Screenshot plus WritePDF;
  text remains raster, not selectable, and no system print dialog is opened.
  Headless rendering now uses the same offscreen backdrop/wipe passes as the
  window and reads the finished target back, so blur and wipes are captured too.

- **Camera frames use SDL's camera subsystem and existing Image nodes.** platform
  initializes SDL_INIT_CAMERA lazily, lists SDL camera IDs with facing direction,
  opens with an RGBA32 640x480@30 spec (falling back to the native spec and
  converting surfaces in Read), copies RGBA rows out of the SDL surface into a
  fresh image per call, and reports denied/no-frame errors. Android's SDL
  backend uses Camera2 NDK and shows the camera permission dialog itself once
  CAMERA is declared; no custom Java camera layer is needed. Preview uses
  Image.SetImage, which now reuses the existing bitmap buffer and bumps Gen when
  the new image has the same size, so 30fps previews update one image-atlas
  region instead of packing a new one each frame.

- **Background tasks are a foreground-service keepalive, not a job scheduler.**
  ui.StartBackground/Update/Stop track task records in platform state and
  publish a JSON summary (newest task title/body plus active count) through the
  generated JNI export. MainActivity's poll starts/stops GoiTaskService, a
  DATA_SYNC foreground service with an ongoing low-importance notification that
  polls the summary every 500ms and updates only on change (or when notification
  permission becomes available). Android 13+ notification permission is asked on
  first task start; denial leaves the service running with a hidden notification.
  Desktop/browser keep the same API as a no-op handle. Tasks do not survive
  process death; workers remain ordinary Go goroutines and Android 12+ start
  restrictions / data-sync limits still apply.

- **Custom shaders are a Shader element rendered offscreen with the window GPU
  and painted as an Image-like bitmap.** The component has only common box
  props; Go calls SetFragment/Animate/Invalidate, and the UI layer renders dirty
  or animating boxes through render.GPU.RenderShader into an RGBA8Unorm target
  (capped at 2048px on the long side), reusing one img.Data region per node via
  Gen. The renderer supplies a fullscreen vertex shader and GoiUniforms
  (logical size, device scale, seconds, pointer), requires a user fs_main
  fragment entry point, caches pipelines by source, reports WGSL errors once per
  revision through App.OnError, and reads pixels back synchronously. This covers
  2D custom WGSL fragment effects; there is still no 3D scene graph, model
  loader or compute pipeline.

- **Web Push is implemented on the built PWA only, with a standard service
  worker handler and a callback-based Go API.** The generated service worker
  gained push and notificationclick listeners showing JSON payloads
  (title/body/tag) with the app icon; notificationclick focuses an existing
  window or opens the start URL. ui.PushSubscribe decodes the VAPID public key
  (65-byte uncompressed P-256 base64url) in Go, asks Notification permission,
  waits for the registered service worker, subscribes through PushManager and
  returns the subscription JSON; ui.PushUnsubscribe cancels it. The APIs use
  callbacks because wasm is single-threaded. Desktop/Android return
  ErrPushUnsupported, goi serve has no service worker, and click-to-route,
  FCM/APNs and a server sender library are out of scope.

- **Radiance HDR images decode to the existing RGBA pipeline with ACES tone
  mapping.** internal/img detects `#?RADIANCE`/`#?RGBE`, parses resolution with
  all axis signs, decodes flat, old-style RLE and new-style RLE scanlines, caps
  images at 16384 per side / 32M pixels, converts RGBE to linear values, applies
  an ACES filmic curve at exposure 0.6 and sRGB encoding, and stores opaque
  RGBA. HDR files work anywhere other images do (Image src, remote/disk/asset
  decode, SetImage path) without a new property. There is no exposure control,
  HDR swapchain or wide-gamut color space yet; display HDR/wide color remains
  open.

- **PDF export now has multi-page, metadata, image compression, vector content,
  printing and flexible window captures.** The PDF builder allocates objects
  dynamically, embeds Flate or JPEG RGB images with alpha composited over
  Background, supports named paper presets, landscape, margins, slicing tall
  images, header/footer/page numbers, and atomic SavePDFPages. The vector path
  renders PaintOps into PDF paths (solid fills, rounded rects, circles, arcs,
  borders, transforms) and Helvetica WinAnsi text with link annotations from
  Text/RichText runs; gradients fall back to their first stop and shadows,
  backdrops, wipes, icons and non-WinAnsi glyphs are omitted. Printing uses
  platform.PrintPDF: lp/lpr on Unix, PowerShell Print verb on Windows, PDF
  download in browsers, unsupported on Android/wasm-only build without a native
  bridge. CaptureOptions adds scale, region crop, transparent clear, debug
  overlay hiding and FullContent expansion for full-window vertical scroll
  pages.

- **Native push routes through one queue and callback surface (OnPushToken,
  OnPush, OnPushClick).** Android FCM is opt-in via android.googleServices /
  android.push: fcm: generated Gradle applies google-services and
  firebase-messaging, copies the JSON, adds GoiFirebaseMessagingService and
  marker-delimited manifest entries, syncs the token on launch, prompts for
  POST_NOTIFICATIONS once, posts notifications on channel goi_push and forwards
  JSON messages/routes through new JNI exports. Go dispatches the platform queue
  in App.frame (click defaults to Router.OpenURL). Web service worker click
  routes postMessage to the page or relaunch with ?goi_push_route=, and
  pushsubscriptionchange resubscribes and calls OnPushSubscription;
  CurrentPushSubscription reads the active subscription. Desktop has
  DeliverPush/DeliverPushClick for SSE/WebSocket relays; WNS/APNs remain
  unimplemented because they need package identity/APNs entitlement and
  credentials. Headless Chromium in this environment cannot reach a push service
  for a real Web Push subscription, so browser E2E delivery remains unverified.

- **Model3D uses an internal scene3d package and an offscreen depth-buffered
  WebGPU pass cached on the window GPU.** scene3d owns column-major Mat4/Quat
  math, OrbitCamera, AABB/mesh primitives, Raycast, frustum culling, OBJ/MTL and
  glTF/GLB loaders (triangle primitives, node transforms, base-color textures,
  no compressed extensions). render.GPU.RenderModel3D keeps cached vertex/index
  and texture objects, uses a depth24plus target and RGBA8Unorm color target
  with alpha blending, Lambert+Blinn-Phong lighting and wireframe pipelines,
  then reads back the frame. tree.Model3D stores props (src, autoRotate,
  wireframe, camera, light) and rendered img.Data; ui.syncModels loads src from
  assets/disk, applies base64/sibling resolution, reuses frames and input orbits
  (left drag), pans (shift/secondary drag), zooms (wheel) and raycasts clicks to
  OnPick. Transparent parts are not depth-sorted; HDR color remains SDR RGBA8.

- **HDR is tone-mapped on an SDR presentation path; capability detection is
  explicit.** internal/widecolor owns linear sRGB/Display P3/Rec.2020 matrices,
  PQ/HLG transfer helpers and ACES/Reinhard/filmic/linear tone mapping.
  internal/img keeps HDR linear pixels with sanitised values (finite, <=65504,
  8M pixel cap), reads PNG iCCP/JPEG APP2 Display P3 ICC profiles and converts
  them to sRGB, and registers x/image/tiff for 16-bit TIFF. Image props
  exposure/toneMap re-tone-map cached linear pixels; Shader hdr renders into
  RGBA16Float then tone maps to RGBA8 and leaves the SDR path exact.
  render.GPU probes surface formats for HDR/wide-gamut candidates, reports
  HDRCapabilities with a reason, and keeps SDR because the wgpu binding exposes
  no SurfaceConfiguration color-space metadata. App.SetColorSpace/ThemeInColorSpace
  provide opt-in wide-gamut palettes and Capture16 returns NRGBA64; PDF stays SDR.
  Platform notes (Wayland color-management, Windows DXGI, macOS EDR, Android
  HDR) are documented in docs/guide/hdr.md.

- **CameraView owns camera lifecycle on the UI goroutine and paints via the
  bitmap op.** tree.CameraView has facing/mirror/fit/active/resolution/fps/zoom
  props; ui.syncCameraViews opens by facing or forced index, streams frames,
  closes on inactive/hidden/background, retries on disconnect and records
  state/error once through App.OnError. Paint applies fit/zoom as UV crop and
  mirror by swapping U, reusing rounded bitmap clipping. platform camera adds
  options, formats, pending/busy/disconnected errors, FPS/Connected and a
  getUserMedia browser backend. ui.Camera adds TakePhoto/PNG/JPEG/SavePhoto,
  zoom and mirror transforms (video recording with audio is explicitly a
  separate future feature).

- **Sensors and location extend the Android bridge without raising idle load.**
  platform.Motion/Options add magnetometer, orientation quaternion, barometer,
  light and proximity plus Has*, sample-rate throttling and batched Read; the
  generated MainActivity registers SensorManager listeners only while an open
  Sensors handle wants them and calls exported JNI goiSensorsWanted/
  goiSensorValues. TransformMotion remaps vectors/quaternion for 0/90/180/270
  screen rotation. Location adds coarse-only requests, combined FINE+COARSE
  runtime permission handling and automatic COARSE manifest inclusion, GPS-off
  ErrLocationDisabled + OpenLocationSettings/LocationEnabled, browser
  navigator.geolocation, and ui.WatchLocation with distance filter and geofence
  enter/exit callbacks. Desktop returns clear ErrLocationUnsupported.

- **Background tasks split live foreground work from the persisted job queue.**
  BackgroundTask adds progress, silent channel (IMPORTANCE_MIN), per-task
  notifications (1000+id) with Pause/Cancel PendingIntent.getService actions and
  JNI goiTaskAction; GoiTaskService parses tasks[] and removes stale
  notifications. Manifest declares FOREGROUND_SERVICE_DATA_SYNC and GoiJobService
  (BIND_JOB_SERVICE). Persistent BackgroundJob JSON in DataDir stores state,
  attempts, backoff, result/error; running jobs become queued/recovered on load;
  handlers run with 5m timeout and panic recovery, retries arm timers and queue
  JobScheduler requests (goiJobRequest) whose service starts the app; Android
  background activity restrictions mean force-stopped wake resumes on next open.
  Closing the app clears live tasks; desktop/iOS have clear no-service behavior.

- **Dynamic shortcuts and the live widget are generated Android bridges.**
  ui queues ShortcutManager set/add/remove/clear JSON (goiShortcutRequest) and
  widget state updates (goiWidgetRequest); GoiWidgetProvider persists state in
  SharedPreferences, expands {date}/{time}/{count} tokens, renders RemoteViews
  light/dark with multiple click targets (root, action URL, refresh), and adds
  GoiWidgetConfigActivity. Dynamic shortcut intents carry an ID/URL extra and
  call goiShortcutClick; App frame dispatches to Window.OnShortcutClick or
  automatically Router.OpenURL(url). Static shortcut XML, generated widget
  provider/config/layouts/drawables and manifest blocks are managed files.

- **Custom Shader reuses offscreen targets and exposes extended WGSL inputs.**
  GoiUniforms grows to 112 bytes (frame counter/touch/seconds/resolution and
  four palette vec4s); layout binds four textures goiTex0..3 and sampler at
  binding 5 with cached shaderTextures/white fallback. customShader caches a
  size-specific target/readback pair and bind group; RenderShaderEx adds
  HDR/custom vertex/options while RenderShader/RenderShaderHDR remain wrappers.
  Compute runs through RunCompute with storage bindings goiInput/goiOutput and
  copy-to-staging readback. tree.Shader adds Vertex/textures/resolutionScale/
  Error/Reload/FrameImage; syncShaders passes theme palette/frame/touch and
  paints Error on the node (paintShaderError) while reporting once. Image atlas
  stats expose bounded growth; direct window-pipeline integration remains out
  of scope because node content paints through bitmaps.

- **Auto-update adds signed manifests, channels, health/rollback and deltas.**
  Manifest gains Signature (Ed25519 over canonical JSON without Signature),
  Channels, and Deltas; Updater gains PublicKey (mandatory check when set),
  Channel, HealthCheck, DeltaApplier, StateFile and SkipSystemCheck. Check
  resolves channels and rejects versions below recorded HighWater with
  ErrRollback; Install backs up the binary and records pending state, rollback
  restores it, ConfirmHealthy clears the backup/high-water. Download prefers a
  verified delta when DeltaApplier is set and falls back to the full asset.
  StartPeriodic ticks Check until stopped. Platform installs reject
  package-managed Linux paths unless overridden; darwin installs either rename a
  binary or safely extract a zip .app bundle, verify codesign when available,
  and swap atomically. Windows helper, codesign/notarytool and Android/PWA
  distribution paths are documented with their untested-on-this-host limits.

- **Tray adds simulated separators, runtime update helpers and safe teardown.**
  TrayItem gets Separator rendered as a disabled rule row (SDL has no separator
  flag) and ExpandTrayItems exposes the expansion. trayState tracks closed under
  a mutex so late SDL callbacks are ignored after replacement/cleanup; callbacks
  are retained until closed state because purego callbacks cannot be freed
  individually. Window stores the current tray and adds UpdateTrayMenu/
  SetTrayIcon/SetTrayWithOptions with bilinear 2x HiDPI upscale and macOS-style
  black-alpha template approximation. Interactive tray testing requires a real
  tray host, which this environment lacks (documented in PLAN).

- **Bidi caret geometry comes from shaped glyph clusters.** ShapeRuns now
  splits the whole line with bidi first, then splits each visual bidi run by
  font fallback, assigns byte Start offsets, and orders runs for the paragraph
  base direction (fixing emoji/Arabic segment reordering). Face.CaretMap builds
  cached ShapedCaretMap clusters (Start/End bytes, visual span, RTL edges) from
  glyph advances/TextIndex; CaretX/IndexAt/Stops/SelectionRanges use canonical
  CaretX tie handling. StyledCaretMap composes per-weight style runs for
  RichTextEditor; paint.List.CaretFace and interactor.caretFace thread the real
  face through paint/input, falling back to measured bidi helpers in headless
  tests. preeditCaretOffset follows shaped preedit visual order in fields,
  TextAreas and RichTextEditor. Logical copy/paste, word/paragraph selection and
  drag selection share the cluster hit map; remaining RTL exceptions are
  documented in guide/i18n.md.
\n

- **P2 release hardening closes docs and accessibility gaps.** Semantics now map
  Stepper/Step values, charts (role image, category/series summary),
  TreeTable cells, Shader/Model3D/CameraView default labels and error hints;
  tests cover roles/values/keyboard TransferList paths. Documentation pages for
  every new API/limit are updated, and RELEASE_NOTES.md records the unreleased
  changes and environment limits (HDR surface, physical devices, WNS/APNs,
  Web Push E2E, tray host, Windows/macOS update helpers, video recording, RTL
  exceptions). Android x86_64 APK compile/install/launch was re-verified through
  goi pack --os android after the Java/JNI additions. No tag/release is created
  without explicit request.

- **Release builds compile designs into generated Go registrations.** `goi build`
  and release packaging now run the asset loader and schema validation at build
  time, then write a temporary `goi_design_gen.go` in the entrypoint package.
  Every Window-rooted design is embedded as a gzip/gob compiled bundle registered
  through `ui.RegisterCompiledDesign`; the build adds the `goi_compiled` tag so
  release binaries restore the validated syntax tree without reading, parsing or
  validating `.goi` source on startup. Release embeds list only runtime assets
  and skip `.goi` files, and the compiled bundle omits diagnostic sources, so
  the built binary carries no raw design text. Development runs, `goi serve`,
  and dev Android builds keep the full asset container and interpreter path.

- **Supported setup and inline blocks compile to native Go packages.** `goi build`
  now asks `internal/setup.CompilePrograms` for native packages for every setup
  program that `programSource` can express, including store/props access,
  inline functions, lifecycle hooks and effects. The generated packages live
  temporarily under `goi_gen_setup/`, import the public `setupgen` bridge and
  register their factory by source path in `init`; the entrypoint blank-imports
  them. Function-valued setup variables and initializers that call setup
  functions are ordered by dependency inside the generated factory. Setup
  methods that read setup state are compiled as thin dispatchers that call a
  per-instance closure table, so methods stay isolated per fragment instance.
  At runtime `newProgram` chooses the registered native factory and attaches
  its runtime callbacks instead of compiling with Yaegi. Programs using
  unsupported patterns (such as a setup function taking a non-primitive
  parameter) make `goi build` fail with a clear native-setup error instead of
  shipping an interpreted fallback. Release builds add the
  `goi_compiled_setup` tag, which selects `internal/setupnative` and excludes
  `internal/setup` / Yaegi entirely; `goi run` still has the Yaegi interpreter
  for development.

- **The build-time setup generator is Yaegi-free, and release bundles omit Go
  bodies.** Shared source generation and declaration metadata live in
  `internal/setupcompile`, so `cmd/goi` does not link Yaegi; only the dev
  runtime packages do. Each generated setup package registers a
  `setupgen.Meta` (values, functions, hooks) alongside its factory, letting
  `internal/setupnative` stop reparsing setup Go source at runtime.
  `asset.EncodeCompiledBundle` temporarily blanks setup `Code` and inline
  `FuncLit.Body` while encoding (restoring them for the build's compile pass),
  so release binaries carry neither raw `.goi` text nor the Go bodies of
  compiled setup/inline blocks.


- **Default foregrounds adapt to the painted backdrop.** Paint tracks the
  effective background behind each node (component surfaces, `background`
  overrides, translucent fills and gradients composited in order). When a
  design leaves a text or icon colour unset, the component's default role is
  kept if it reaches a 4.5:1 WCAG contrast ratio (3:1 for icon glyphs); below
  that, the glyph switches to black or white, whichever contrasts more.
  Explicit foreground properties are preserved, and disabled/translucent and
  media-overlay defaults keep their intentional M3 treatment. Chart labels over
  filled tiles, funnel stages and heatmap cells use the same algorithm, and
  children inside a custom-filled container inherit its background context.

- **The terminal light ANSI palette follows the terminal background, not the
  scheme.** A light theme can still give a Terminal an authored dark
  `background` (#111318); mapping its ANSI colours to the light palette there
  darkened bright hues against black, so paint checks the actual resolved
  background luminance before remapping. The usual xterm colours stay on dark
  terminals in either scheme, while a default light terminal gets the readable
  light palette.

## iOS target (`feat-ios-support`)

- **cgo is mandatory for iOS, and only for iOS.** Go's iOS port has no
  cgo-free mode (`purego` itself refuses `GOOS=ios CGO_ENABLED=0`), so the app
  is built as a `c-archive` with `CGO_ENABLED=1` and Xcode's simulator/device
  clang. Desktop builds keep the existing `CGO_ENABLED=0`/purego rule.
- **SDL3 is linked and embedded as a dynamic `SDL3.framework`.** SDL publishes
  no iOS binary in its release assets, so goi downloads the pinned source
  (`3.4.20`, hash pinned) and builds `SDL3.framework` with `xcodebuild` once per
  SDK into its tool cache. A framework keeps `purego.Dlopen` unchanged and lets
  the app load it from `Frameworks/` via `@executable_path`; static linking
  would need exported symbols or a cgo shim for the whole SDL API. Requires
  Xcode's Metal toolchain (`xcodebuild -downloadComponent MetalToolchain`).
- **Entry is `main.m` → `SDL_RunApp` → exported `goiStart` → user `main()`.**
  SDL's UIKit backend owns `UIApplicationMain` and its scene/app delegate; the
  generated `goi_ios_gen.go` (`//go:build ios`) registers a dev design when
  `GOI_DEV_ASSETS` is set and runs the project's own `main()`. `main()` is not
  auto-run in a c-archive. Native Swift/ObjC code is not required for the app
  shell.
- **Native APIs are implemented with cgo Objective-C in `internal/platform`.**
  `ios_bridge.m` holds the UIKit/Security/CoreLocation/UserNotifications/
  CoreMotion/WebKit/MediaPlayer/BackgroundTasks calls and Go calls them from
  `ios_*.go`. Android queues requests for a Java activity poll; iOS presents
  them directly and blocks with the main run loop pumped
  (`CFRunLoopRunInMode`) for modal answers. The root view controller is found
  via `UIApplication.connectedScenes`, never a global keyWindow.
- **UIKit touch input is already converted to mouse events by SDL.**
  SDL sends touch events, and `SDL_HINT_TOUCH_MOUSE_EVENTS` is on by default on
  iOS, so its native touch handler already produces synthetic mouse events; the
  Go platform layer keeps translating `SDL_EVENT_MOUSE_*` and tested synthetic
  events through to button clicks and text input. No separate finger-event
  translation was added.
- **Insets/keyboard follow the existing Android contract.** Safe-area and
  keyboard-overlap heights are read from the SDL `UIWindow` in device
  pixels and fed to `platform.SetSystemInsets`/`ImeInset`; keyboard hide sends
  the one-shot hidden signal. `app.statusBarHeight`, `app.safeAreaLeft/Right`,
  `app.keyboardHeight` and `app.textScale` (fixed 1: iOS has no app-wide font
  scale) read the same cells as Android. Text scale is 1.
- **Generated `Info.plist`/entitlements carry a marker and refresh from
  `goi.yaml` while present.** Deleting the marker opts out, matching Android's
  “a directory a user tuned is never rewritten” rule. Build settings carry
  version/build number; icon is written as a single 1024×1024 `AppIcon`; a
  minimal `PrivacyInfo.xcprivacy` and `BGTaskSchedulerPermittedIdentifiers`
  (`<bundleid>.refresh`) are always emitted so background refresh registration
  cannot crash at launch.
- **Simulator builds are ad-hoc signed; device signing is Xcode automatic.**
  Keychain (`SecItemAdd`) returns `errSecMissingEntitlement (-34018)` on an
  unsigned simulator bundle, so `CODE_SIGN_IDENTITY=-` is passed for
  simulator builds. A physical device additionally needs
  `ios.team`; no device is available, so device packaging is implemented but
  marked unverified in `IOS_PLANS.md`.
- **Media playback on iOS uses AVFoundation, not ffmpeg.** An iOS app cannot
  spawn an `ffmpeg` executable, so `internal/media/media_ios.go` +
  `media_ios.m` provide the same decoder API through `AVURLAsset` and
  `AVAssetReader`: video frames are decoded to BGRA, scaled with Accelerate
  (`vImageScale_ARGB8888`) and swapped to RGBA; audio is decoded to 16-bit
  interleaved PCM for the existing SDL audio device. The player loop in
  `ui/media.go` stays unchanged (probing, looping, seek, track switching,
  pacing, buffering). Camera capture (`AVCaptureSession`) still needs a
  physical camera and is skipped in `IOS_PLANS.md`.
- **Physical-device-only features are skipped, not claimed.** APNs token
  registration, camera, real sensors/biometrics, device run/`goi run -d ios
  --ios-device device` and device `.ipa` verification are implemented behind
  the simulator path or marked skipped with the reason recorded in the plan.

- **iOS platform boundaries kept explicit.** A share target is a separate iOS
  Share Extension target (out of scope; apps use `ui.Share`'s
  `UIActivityViewController`), and iOS has no home-screen widget equivalent to
  Android's `AppWidgetProvider`; Dynamic Shortcuts map to
  `UIApplicationShortcutItem`. Push uses APNs, not FCM.

- **Development-only UI affordances use the `goi_dev` build tag.** `goi run`,
  `goi serve` and development Android/iOS builds add `goi_dev`; `goi build` and
  `goi pack` omit it. The inspector shortcut checks this build mode so release
  binaries do not react to `Ctrl/Cmd+Shift+I`, while `app.ShowInspector` remains
  available for apps that want to control the overlay from Go.

- **Hidden WebViews are destroyed, not kept hidden.** `syncWebviews` creates a
  native view only while its layout frame is visible and lets the missing view be
  destroyed when an ancestor hides or clips it; the view is recreated when shown
  again. A hidden Wayland WebView moved offscreen could leave a stray native
  surface that kept the window from painting (a WebView inside another hidden
  gallery page hid the whole gallery window), and recreating on show also
  refreshes bounds and clipping.

- **Open Select lists pin their branch above later siblings.** Layout syncs a
  Select's pinned flag with `Shown`, sharing the paint-order path open menus use
  so a later select field cannot paint over an earlier open list. Active rating
  stars use the filled icon face; stepper and timeline connectors stop at their
  indicator edges; Sankey bands pre-blend alpha into opaque overlapping strips
  to avoid vertical seams. The theme wipe uses a 30dp peak radius, 17 taps only
  inside the band (outside it returns one sharp sample), and 24 colour slices.

- **Partially visible WebViews are clipped and follow parent scrolling.**
  `webviewFrame` now returns both the full layout box and the intersection of
  every clipping ancestor instead of requiring full containment. On Wayland the
  GTK subsurface moves with the node and uses `wp_viewporter` to crop the visible
  source rectangle to the clip; the view keeps its full WebKit layout size, and
  pointer input is forwarded in full layout coordinates while cropped. The
  subsurface position is committed with its surface so scrolling updates take
  effect immediately. Platforms without native crop support fall back to the
  visible intersection.

- **CommandPalette commands may be declared in the design.** A `Command` child
  is authoring data like `ChartSeries`: the palette's `adopt` turns it into a
  `Command` item and detaches the node, so layout and id lookups never see it.
  Its cells stay as expression sources (kept alive in `Tree.retained` across
  `prune`) and dynamic palettes rebuild their item list in `ApplyExpressions`.
  `SetCommands` replaces design and Go commands; `AddCommands` appends after
  the design commands. This keeps the palette's existing Go API working while
  letting `.goi` files declare their own rows. Palette filtering is fuzzy:
  tokens match as ordered subsequences and rank word-start/consecutive matches
  first, with registration order breaking ties.

- **Inline HTML reloads its source; WebView `keepAlive` keeps views mounted.**
  WebKit's native reload drops a page loaded with `webkit_web_view_load_html`
  to a blank page, so an inline-HTML `WebView` reloads its stored HTML and base
  URL instead (including from the Linux context menu). `keepAlive: true` keeps
  an existing native view mounted and moves it offscreen while its node is
  outside the viewport or hidden, rather than destroying and recreating it on
  every scroll; removed nodes still destroy their view.

- **Chart geometry lives in `internal/chart`; `paint` only draws it.** Where a
  bar, point, slice or cell sits and what lies under a pointer is a pure
  function of the chart data and its box, so it sits in its own package that
  imports only `tree` and the standard library. That keeps it testable without
  a canvas or font, and `paint` cannot leak drawing state into hit-testing
  because the dependency runs one way.

- **Only the Android and iOS project folders are kept between builds.** The
  generated `android/` and `ios/` project directories are created once and
  updated only where their content changes (including `Info.plist`,
  entitlements, resources and generated project files). Build-time generated Go
  sources (`goi_embed_gen.go`, `goi_design_gen.go`, `goi_setup_gen.go`,
  `goi_android_gen.go`, `goi_ios_gen.go`) and the temporary `goi_gen_setup/`
  directory are still removed after every build, so nothing generated is left
  beside the project's own files. iOS simulator packaging also syncs the `.app`
  bundle in place instead of deleting and recopying unchanged files.

- **Dark map tiles follow the theme with hue rotation, not a plain inversion.**
  Inverting a light OSM tile turned its blue water red-brown. A dark theme now
  automatically inverts, rotates hue 180 degrees and mutes saturation in the
  bitmap shader, so one cached tile still serves both themes without a keyed
  dark provider; `reverseTileColors` is gone and the scheme decides.

- **Hidden pages release their bitmaps, and the image atlas starts over.**
  `shownInTree` treats a node as gone once it and every ancestor has left the
  tree or finished its exit effect (`TakesSpace`). Hidden `Image` and `SVG`
  nodes drop `Data`/`Anim`/`HDR`/fade state and their rendered markers, so the
  next show reloads from the LRU or disk; Go-owned `SetImage` bitmaps are kept
  because they have no source to reload from. The LRU's in-use set only counts
  shown nodes, and eviction runs when visibility changes. The renderer gets a
  forced reset (`GPU.ResetImageAtlas`) that empties and shrinks the atlas to the
  pixel budget of the next frame's visible bitmaps, breaking the old `regions`
  map's pointers to hidden bitmaps; a crossfade keeps its outgoing bitmap
  tracked until it ends.
- **Remote bytes live in the OS cache directory, not in the app data/config
  directory.** `platform.AppCacheDir` is XDG cache / Library/Caches /
  LocalAppData on desktop, Android's private cache directory and iOS's
  `NSCachesDirectory`. `fetchRemote` stores one file per URL named by its
  SHA-256 hash, with a JSON metadata line carrying expiry, TTL, ETag and
  Last-Modified before the compressed body; the URL itself never appears on
  disk. Freshness follows `Cache-Control`/`Expires` (24 h fallback), expired
  entries revalidate with conditional GET, transport errors reuse a stale copy,
  `no-store` removes the entry, and writes are atomic through a temp file plus
  rename. The cache maintains itself without an app hook: on the first access
  per root and at most once an hour it removes orphan temp files older than an
  hour, entries more than a week past expiry (stale copies stay usable for
  revalidation and offline fallback before that), and enforces the 128 MB mtime
  LRU. `ImageDiskCache(-1)` disables it; browsers use their own HTTP cache
  instead.

- **A hidden page drops its decoded pictures, not just its node references.**
  The first version left hidden bitmaps in the 64 MB LRU when it had room; a
  photo grid therefore kept most of its peak memory after switching pages.
  `finishShownImages` now calls `dropUnusedImages` (and the SVG twin) whenever
  the shown bitmap set loses an entry: entries no shown node uses are deleted
  immediately, independent of the budget, and the disk cache supplies the bytes
  when the page returns. A release above 4 MB or of four bitmaps runs
  `debug.FreeOSMemory` off the UI goroutine so the Go heap is returned to the OS
  instead of waiting for a later allocation-driven GC; smaller releases keep
  normal GC pacing.
- **Lazy elements with both sides declared wait for layout.** A freshly built
  gallery row has zero bounds before its first layout pass, and `lazyDeferred`
  used to treat every zero box as sized-by-content, so all rows fetched at once.
  With declared width and height (including a percentage width) the element now
  asks for the next frame and lets layout place it first; only the rows inside
  the viewport start loading. A lazy element with an auto side still loads
  immediately because its content is what gives it a size.

- **`goi install` installs directly below the user's home; it does not wrap
  `goi pack` on Linux.** Putting the binary, SDL3 and a `~/.local/bin` symlink
  below `~/.local/lib/<name>/` plus a desktop entry and icon makes a local
  install work without `appimagetool`, while the AppImage stays the portable
  package `goi pack` writes. macOS reuses the packed `.app` and syncs it into
  `~/Applications`; Windows runs the per-user NSIS installer silently with
  `/S`. Phone installs reuse the existing debug APK/simulator build paths and
  their build flags, installing for the connected device or chosen simulator
  without launching or watching; a physical iPhone needs signing and stays with
  `goi pack`.

- **`auto` always keeps the `net` tag.** Remote image and SVG URLs often come
  from Go data or an API response, so a scan of the `.goi` files cannot prove a
  build has none; a dynamic `Image` therefore used to build without `net` and
  draw placeholders while the API text loaded. `scanFeatures` now starts with
  `net` on and detects only the features a design can show statically.

- **Mouse back/forward buttons navigate the Router, and Back keeps forward
  history.** SDL mouse buttons 4/5 and DOM buttons 3/4 map to `Back`/`Forward`
  on the first visible router that can move that way, and their release is
  consumed so it does not click or drag the control under the pointer. `Back`
  now moves the history index instead of truncating it, so `Forward` can
  return to the page left behind; `Push` still discards forward entries like a
  browser.

- **`goi uninstall` mirrors `goi install` per user.** It validates `name`/`id`
  with `checkPackIdentity` before turning them into paths to remove, deletes the
  Linux symlink, lib directory, desktop entry and icon (or `~/Applications`
  bundle), runs the Windows per-user uninstaller with `/S`, and calls `adb
  uninstall` / `simctl uninstall` for `-d`. Running it when nothing is installed
  reports that and succeeds.

- **Browser builds fill in the web platform APIs instead of stubbing desktop
  features.** `window_js.go` maps DOM keydown without swallowing plain letters
  or AltGr text, reads the clipboard before Ctrl/Cmd+V, maps Ctrl+wheel and
  Safari gestures to pinch, handles line/page wheel deltas, prevents the native
  context menu, accepts dropped files under a `goi://picked/` src, and tracks
  fullscreen/maximize changes from the browser. Browser stubs now use the
  Notification, Vibration, Screen Wake Lock, Web Share and `prefers-reduced-motion`
  APIs; `NotifyAt` uses Go timers; SaveBytes/SavePDF/SavePhoto download the file;
  `MediaAvailable` is true and the browser media player pauses on a hidden tab
  and reports autoplay refusals; `WebView` is an iframe cropped over the canvas
  with a message bridge and queued callbacks on the UI goroutine. File dialogs
  that return a local path and secure keyring storage remain unsupported because
  a page has neither a path or a non-plaintext secure store; background jobs run
  in memory when `DataDir` is empty.

- **Custom Shaders expose goiParams and chain through GPU linear targets.** The
  WGSL header always declares `goiParams: array<vec4f, 64>` at binding 6 with a
  1 KB uniform buffer, written by `SetParams` without rebuilding the program,
  pipeline, bind group or textures. `SetLinear(true)` renders into a per-node
  persistent RGBA16Float target with no readback or bitmap, and `*Shader` inputs
  bind another stage's stored texture view directly (RGBA16Float when linear,
  RGBA8 uploaded frame otherwise). The UI scheduler topologically orders visible
  shaders by their input edges so parents render before children in one frame,
  each at most once; tree setters propagate dirty marks transitively through
  `Shader` dependents, and Tarjan SCC detection reports cycles through `OnError`
  and `Shader.Error` while skipping the blocked chain. Unreferenced or removed
  stages release their stored textures and uploaded input views.
