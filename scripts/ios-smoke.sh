#!/bin/sh
# Builds a tiny goi app for the iOS Simulator, installs it on the first
# available iPhone simulator and checks that the process stays up and renders
# a first frame (the app prints a marker from Bind).
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/goi-ios-smoke.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

command -v xcrun >/dev/null 2>&1 || { echo "ios-smoke: xcrun not found (Xcode needed)"; exit 0; }
xcrun --sdk iphonesimulator --show-sdk-path >/dev/null 2>&1 || { echo "ios-smoke: no iOS Simulator SDK"; exit 0; }

APP="$WORK/app"
mkdir -p "$APP/cmd" "$APP/assets/ui"
cat > "$APP/go.mod" <<EOF
module example.com/goi-ios-smoke

go 1.27.3

require github.com/goi-gui/goi v0.0.0

replace github.com/goi-gui/goi => $ROOT
EOF
cp "$ROOT/go.sum" "$APP/go.sum"
cat > "$APP/goi.yaml" <<'EOF'
name: GoiSmoke
id: com.example.goismoke
icon: assets/icon.png
entrypoint: cmd
assets: assets
runFlags: [all]
buildFlags: [all]
version: "1.0.0"
ios:
  orientation: portrait
EOF
cp "$ROOT/icon.png" "$APP/assets/icon.png"
cat > "$APP/cmd/main.go" <<'EOF'
package main

import (
	"fmt"
	"os"

	"github.com/goi-gui/goi/ui"
)

func main() {
	app, err := ui.NewApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer app.Close()
	win, err := app.LoadWindow("ui/Main.goi")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := win.Bind(func(w *ui.Window) error {
		fmt.Println("goi-ios-smoke: bound")
		return nil
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
EOF
cat > "$APP/assets/ui/Main.goi" <<'EOF'
Window {
	title: "Goi smoke"
	theme: dark

	Column {
		width: 100%
		height: 100%
		mainAxisAlign: center
		crossAxisAlign: center

		Text {
			text: "goi iOS smoke"
			role: headlineMedium
		}
	}
}
EOF
(cd "$APP" && go mod tidy >/dev/null 2>&1)

(cd "$ROOT" && CGO_ENABLED=0 go build -tags "nofakecgo all" -o "$WORK/goi" ./cmd/goi)
echo "ios-smoke: packing simulator app"
(cd "$APP" && "$WORK/goi" pack --os ios >"$WORK/pack.log" 2>&1) || {
	tail -40 "$WORK/pack.log"
	exit 1
}
APP_BUNDLE="$APP/dist/ios-arm64/GoiSmoke.app"
[ -d "$APP_BUNDLE" ] || { echo "ios-smoke: no .app produced"; exit 1; }

UDID=$(xcrun simctl list devices available -j | python3 -c '
import json,sys
data=json.load(sys.stdin)["devices"]
for runtime in sorted(data):
    for d in data[runtime]:
        if d.get("isAvailable") and d.get("name","").startswith("iPhone"):
            print(d["udid"]); raise SystemExit
')
[ -n "$UDID" ] || { echo "ios-smoke: no iPhone simulator available"; exit 0; }
xcrun simctl boot "$UDID" >/dev/null 2>&1 || true
xcrun simctl bootstatus "$UDID" -b >/dev/null 2>&1 || true
xcrun simctl terminate "$UDID" com.example.goismoke >/dev/null 2>&1 || true
xcrun simctl install "$UDID" "$APP_BUNDLE"
xcrun simctl launch --console-pty "$UDID" com.example.goismoke >"$WORK/run.log" 2>&1 &
LAUNCH_PID=$!
tries=0
while [ "$tries" -lt 60 ] && ! grep -q "goi-ios-smoke: bound" "$WORK/run.log"; do
	sleep 1
	tries=$((tries + 1))
done
xcrun simctl terminate "$UDID" com.example.goismoke >/dev/null 2>&1 || true
kill "$LAUNCH_PID" >/dev/null 2>&1 || true
if ! grep -q "goi-ios-smoke: bound" "$WORK/run.log"; then
	echo "ios-smoke: app did not reach Bind"
	cat "$WORK/run.log"
	exit 1
fi
echo "ios-smoke: ok"
