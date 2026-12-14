//go:build !js && !darwin

package platform

import "unsafe"

func sdlMetalLayer(unsafe.Pointer) unsafe.Pointer { return nil }
func sdlFreeMetalView(unsafe.Pointer)             {}
func sdlExtraWindowFlags() uint64                 { return 0 }
