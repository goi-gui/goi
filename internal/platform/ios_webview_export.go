//go:build ios && (webview || all)

package platform

/*
#include <stdlib.h>
*/
import "C"

//export goiIosWebviewMessage
func goiIosWebviewMessage(id C.int, msg *C.char) {
	if msg == nil {
		return
	}
	iosWebviewDeliver(int(id), C.GoString(msg))
}
