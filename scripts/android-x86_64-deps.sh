#!/bin/sh
# android-x86_64-deps.sh makes an x86_64 Android app possible.
#
# gogpu/wgpu registers its Vulkan backend only for android/arm64, and goffi has
# no errno shim for android/amd64, so an app built for an emulator on a Linux or
# Windows machine panics at the first frame ("no HAL instance available"). This
# copies both modules into ~/android-deps once, widens those build tags, and
# prints the replace lines the app's go.mod needs.
#
# Run it from the app directory. An existing patched copy is updated in place,
# so a wgpu kept for the Adreno workaround keeps its changes.

set -eu

wgpu="${WGPU_DIR:-$HOME/android-deps/wgpu-patched}"
goffi="${GOFFI_DIR:-$HOME/android-deps/goffi-patched}"

materialize() { # $1 target directory, $2 module path
	if [ -d "$1" ]; then
		return
	fi
	version=$(go list -m -f '{{.Version}}' "$2")
	if [ -z "$version" ] || [ "$version" = "none" ]; then
		echo "goi: $2 is not a dependency of this module; run this in the app directory" >&2
		exit 1
	fi
	mkdir -p "$(dirname "$1")"
	rm -rf "$1"
	cp -r "$(go env GOMODCACHE)/$2@$version" "$1"
	chmod -R u+w "$1"
}

rewrite() { # $1 file, then sed arguments
	file=$1
	shift
	sed "$@" "$file" > "$file.goi-tmp"
	mv "$file.goi-tmp" "$file"
}

materialize "$wgpu" github.com/gogpu/wgpu
materialize "$goffi" github.com/go-webgpu/goffi

# wgpu: register the backends for android/amd64 as well as arm64.
for file in backends_vulkan.go backends_gles.go backends_software.go \
	internal/hal/allbackends/register_android.go \
	internal/hal/vulkan/api_android.go internal/hal/vulkan/init_android.go \
	internal/hal/vulkan/platform_android.go; do
	rewrite "$wgpu/$file" 's/android && arm64/android \&\& (arm64 || amd64)/'
done

# goffi: the same, plus the amd64 syscall and dl files that skip android (which
# otherwise match through the linux build tag Android implies).
rewrite "$goffi/ffi/dl_android.go" 's/android && arm64/android \&\& (arm64 || amd64)/'
rewrite "$goffi/internal/dl/dl_android.go" 's/android && arm64/android \&\& (arm64 || amd64)/'
rewrite "$goffi/internal/syscall/errno_android_cgo.go" 's/android && cgo && arm64/android \&\& cgo \&\& (arm64 || amd64)/'
rewrite "$goffi/internal/dl/dl_android_cgo.go" 's/android && cgo && arm64/android \&\& cgo \&\& (arm64 || amd64)/'
# The System V amd64 syscall implementation has to include android, while the
# two Go assembly files must skip it: android defines the linux tag and a
# package cannot mix cgo with Go assembly.
rewrite "$goffi/internal/syscall/syscall_unix_amd64.go" 's/(linux || darwin || freebsd) && amd64/(linux || darwin || freebsd || android) \&\& amd64/'
for file in internal/dl/dl_stubs_unix.s internal/dl/dl_wrappers_unix.s; do
	rewrite "$goffi/$file" 's/(linux || darwin || freebsd) && amd64/((linux \&\& !android) || darwin || freebsd) \&\& amd64/'
done

cat <<EOF
goi: patched $wgpu and $goffi. Add these to the app's go.mod:

  replace github.com/gogpu/wgpu => $wgpu
  replace github.com/go-webgpu/goffi => $goffi
EOF
