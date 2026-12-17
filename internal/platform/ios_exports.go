//go:build ios

package platform

/*
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

//export goiIosPickDone
func goiIosPickDone(json *C.char) {
	raw := ""
	if json != nil {
		raw = C.GoString(json)
	}
	goiPickDeliver(raw, false)
}

//export goiIosSaveDone
func goiIosSaveDone(ok C.int) {
	goiIosSaveResult(ok != 0)
}

//export goiIosNotificationTap
func goiIosNotificationTap(route *C.char) {
	if route == nil {
		return
	}
	if s := C.GoString(route); s != "" {
		QueuePushClick(s)
	}
}

//export goiIosPrintDone
func goiIosPrintDone(ok C.int) {
	goiPrintDeliver(ok != 0)
}

//export goiIosWake
func goiIosWake() {
	PostEmptyEvent()
}

//export goiIosMediaCommand
func goiIosMediaCommand(action *C.char, position C.longlong) {
	if action == nil {
		return
	}
	a := C.GoString(action)
	if a == "toggle" {
		iosMediaMu.Lock()
		playing := iosMediaLast.Playing
		iosMediaMu.Unlock()
		if playing {
			a = "pause"
		} else {
			a = "play"
		}
	}
	SetMediaCommand(a, int64(position))
}

//export goiIosMemoryWarning
func goiIosMemoryWarning() {
	goiMemoryWarning()
}

//export goiIosPushToken
func goiIosPushToken(hex *C.char) {
	if hex != nil {
		QueuePushToken(C.GoString(hex))
	}
}

//export goiIosPushError
func goiIosPushError(msg *C.char) {
	_ = msg
}

//export goiIosPushMessage
func goiIosPushMessage(json *C.char) {
	if json != nil {
		QueuePushMessageJSON(C.GoString(json))
	}
}

//export goiIosShortcutClick
func goiIosShortcutClick(id, url *C.char) {
	QueueShortcutClick(iosGoString(id), iosGoString(url))
}

//export goiIosBackgroundWake
func goiIosBackgroundWake() {
	PostEmptyEvent()
}

//export goiIosA11yAction
func goiIosA11yAction(id C.int, action, text *C.char) {
	if accessibilityAction != nil {
		accessibilityAction(int(id), iosGoString(action), iosGoString(text))
	}
}

//export goiIosOpenURL
func goiIosOpenURL(url *C.char) {
	if url != nil {
		QueueIncoming(C.GoString(url), "")
	}
}

// iosCBool converts a Go bool to C's int, used in cgo call arguments.
func iosCBool(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

// iosCString copies a Go string into a C allocation the caller frees.
func iosCString(s string) *C.char {
	return C.CString(s)
}

func iosFree(p unsafe.Pointer) { C.free(p) }

func iosGoString(p *C.char) string {
	if p == nil {
		return ""
	}
	return C.GoString(p)
}

// decodeIOSPaths parses the JSON array the picker delegate reports.
func decodeIOSPaths(raw string) []string {
	var paths []string
	if raw == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), &paths); err != nil {
		return nil
	}
	return paths
}

//export goiIosBackStart
func goiIosBackStart(edge C.int) {
	EmitSystemBack(SystemBackStart, 0, int(edge))
}

//export goiIosBackProgress
func goiIosBackProgress(progress C.double) {
	EmitSystemBack(SystemBackProgress, float64(progress), 0)
}

//export goiIosBackCancel
func goiIosBackCancel() {
	EmitSystemBack(SystemBackCancel, 0, 0)
}

//export goiIosBackInvoke
func goiIosBackInvoke() {
	EmitSystemBack(SystemBackInvoke, 0, 0)
}
