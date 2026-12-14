//go:build !js

package platform

import (
	"testing"

	sdl "github.com/Zyko0/go-sdl3/sdl"
)

func TestCameraFacing(t *testing.T) {
	for pos, want := range map[sdl.CameraPosition]string{
		sdl.CAMERA_POSITION_BACK_FACING:  "back",
		sdl.CAMERA_POSITION_FRONT_FACING: "front",
		sdl.CAMERA_POSITION_UNKNOWN:      "unknown",
	} {
		if got := cameraFacing(pos); got != want {
			t.Errorf("cameraFacing(%v) = %q, want %q", pos, got, want)
		}
	}
}
