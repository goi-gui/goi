# Unreleased release notes (draft)

This file records the changes and known limits for the next goi version. No tag
or release has been created yet; create one only on explicit request.

## Highlights

- **Printing and PDF**: dynamic multi-page PDF builder with A4/Letter/A3/Legal
  presets, metadata, JPEG/Flate images, alpha backgrounds, headers/footers and
  page numbers, slicing, atomic `SavePDFPages`, optional vector PDF with shapes,
  WinAnsi Helvetica text, bitmaps and link annotations, and `Window.Print` on
  Unix/Windows (browser download; Android unsupported).
- **Screenshots**: flexible `Window.Capture` with scale, region, transparent
  background, hidden debug overlays and full scrolled content; 16-bit/wide-gamut
  `Capture16`.
- **Push**: native push queue (`OnPushToken`, `OnPush`, `OnPushClick`,
  `DeliverPush`), Android FCM opt-in generation and lifecycle/click routing,
  PWA service worker push/click/resubscribe handling.
- **3D**: `Model3D` element with scene3d math, orbit camera, depth-buffered
  WebGPU renderer, materials/lighting/textures, wireframe, OBJ+MTL and glTF/GLB
  loaders, orbit/pan/zoom controls and click picking. See
  `../docs/src/content/docs/components/model3d.md`.
- **HDR and wide colour**: Radiance HDR linear decoding with exposure/tone-map
  (ACES, Reinhard, filmic, linear) controls on images and `Shader` HDR targets,
  16-bit PNG/TIFF decode, PNG/JPEG Display P3 ICC conversion, sRGB/P3/Rec.2020
  helpers, capability detection with SDR fallback, and 16-bit capture.
- **Camera**: `CameraView` component with facing/mirror/fit/zoom/resolution/fps
  props, automatic open/close on visibility and app lifecycle, permission/busy/
  disconnect states, photo capture PNG/JPEG, camera formats, digital zoom,
  browser `getUserMedia` backend, and clear video-recording/audio scope.
- **Sensors and location**: magnetometer, orientation quaternion, barometer,
  light and proximity through an Android SensorManager bridge, sample rate and
  batched reads, screen-rotation transform, coarse-only location, combined
  fine+coarse permission request, GPS-disabled status/settings, browser
  `navigator.geolocation`, and `WatchLocation` distance filter/geofences.
- **Background work**: per-task notifications with progress, Pause/Cancel
  actions and silent channel, persistent JSON job queue with retries/backoff,
  results, recovery on restart, Android JobScheduler wake service and
  `StartBackground`/`SetProgress`/`OnCancel`/`OnPause` APIs.
- **Android shortcuts and widget**: runtime dynamic shortcuts routed into
  `Router`, and a live RemoteViews widget with tokens, multiple click targets,
  dark/light theme, resizing and configuration activity.
- **Shader**: cached offscreen targets/readback, palette/frame/touch uniforms,
  custom vertex shaders, up to four texture inputs, render-to-texture chaining,
  compute shader helper, resolution scale, reload, visible error state,
  accessibility semantics and atlas stats.
- **Tray and auto-update**: simulated tray separators, runtime menu/icon update
  helpers, HiDPI/template icon options, safe callback teardown; Ed25519 manifest
  signatures, channels, high-water rollback protection, health checks/rollback,
  delta hook with full fallback, periodic checks and macOS `.app` bundle zip
  install with codesign verification.
- **Bidi text**: shaped glyph-cluster caret/selection/hit map across font
  fallback and bidi runs, RichTextEditor style-weight runs, visual-order IME
  preedit, word/drag selection and logical clipboard order.
- **Accessibility**: roles, names, values and states for the new components, and
  docs for the semantic tree.

## Known limitations

- **Windows WNS / macOS APNs** desktop push providers are not implemented:
  they need package identity, APNs entitlement/certificates, provider
  credentials and real Windows/macOS validation. Linux SSE/WebSocket and
  `DeliverPush` are the desktop fallback.
- **Real Web Push delivery** (including iOS PWA) was not verified in this
  environment: headless Chromium's push service is unavailable
  (`Registration failed - push service error`); subscription renewal, click
  routing and current-subscription APIs are implemented and unit/mock tested.
- **HDR presentation surfaces** are capability-probed and fall back to SDR
  RGBA8 today; the wgpu binding exposes no surface color-space metadata.
  Wayland color-management, Windows DXGI HDR, macOS EDR and Android HDR backend
  notes are documented, but real HDR display hardware was not available. HDR
  shader offscreen targets and tone mapping are tested; screenshots/PDF remain
  SDR by default.
- **Real Android hardware**: emulator testing covered APK compilation/install,
  camera permission flow, shortcuts/widget registration and UI screenshots;
  physical-device camera/sensors/background-service/widget/battery testing and
  Play Services FCM token delivery (emulator has no GMS) remain unverified.
- **System tray**: the test environment has no StatusNotifier/tray host, so
  interactive tray testing could not run (`SetTray` correctly returns an error);
  unit tests cover separators, icon helpers, callback teardown and handler
  routing. Test on a desktop with a tray host (macOS, Windows, KDE/GNOME with
  AppIndicator).
- **Auto-update helpers**: Windows `cmd` swap helper and macOS code signing/
  notarization/`codesign` verification were cross-compiled and unit tested on
  Linux, not run on those operating systems; real delta patch appliers are
  app-provided via `DeltaApplier`.
- **Camera video recording with audio** is intentionally not implemented and
  remains a separate encoder/audio/muxer feature.
- **Remaining RTL limits**: chart axes/geometry, carousel/timeline internal
  motion maths, terminal/code/Canvas text and WebView page CSS direction are not
  mirrored; documented in `guide/i18n.md`.
- **Desktop accessibility bridges** (AT-SPI/UIA) are not implemented; Android
  TalkBack bridge and the semantic tree are.
