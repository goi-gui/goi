//go:build ios

package platform

/*
#include "ios_bridge.h"
#include <stdlib.h>
*/
import "C"

import "unsafe"

// SetIOSA11ySnapshot replaces the VoiceOver element tree with the framework's
// semantic snapshot JSON. It runs on the UI goroutine.
func SetIOSA11ySnapshot(json string) {
	win := iosUIWindow(activeWindowRef())
	if win == nil {
		return
	}
	cs := C.CString(json)
	defer C.free(unsafe.Pointer(cs))
	C.goi_ios_a11y_update(cs, win)
}
