#!/bin/sh
# android-x86_64-deps.sh makes an x86_64 Android app possible.
#
# gogpu/wgpu registers its Vulkan backend only for android/arm64, and goffi has
# no errno shim for android/amd64, so an app built for an emulator on a Linux or
# Windows machine panics at the first frame ("no HAL instance available"). The
# goi-gui forks publish those patches, plus the Adreno shader workaround, as
# tagged module versions. Run this from the app directory to add the replaces.

set -eu

if [ ! -f go.mod ]; then
	echo "goi: run this from the app directory (no go.mod here)" >&2
	exit 1
fi

go mod edit -replace github.com/gogpu/wgpu=github.com/goi-gui/wgpu@v0.35.7-goi.2
go mod edit -replace github.com/go-webgpu/goffi=github.com/goi-gui/goffi@v0.6.8-goi.1

cat <<'EOF'
goi: added the patched GPU module replaces to go.mod:

  replace github.com/gogpu/wgpu => github.com/goi-gui/wgpu v0.35.7-goi.2
  replace github.com/go-webgpu/goffi => github.com/goi-gui/goffi v0.6.8-goi.1
EOF
