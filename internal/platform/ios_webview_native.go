//go:build ios && (webview || all)

package platform

/*
#include <stdlib.h>
void goi_ios_webview_create(void *uiwindow, int id, void **out);
void goi_ios_webview_set_bounds(void *view, double x, double y, double w, double h);
void goi_ios_webview_set_visible(void *view, int visible);
void goi_ios_webview_load_url(void *view, const char *url);
void goi_ios_webview_load_html(void *view, const char *html, const char *base);
void goi_ios_webview_reload(void *view);
int goi_ios_webview_go_back(void *view);
int goi_ios_webview_go_forward(void *view);
void goi_ios_webview_eval(void *view, const char *js);
void goi_ios_webview_set_zoom(void *view, double zoom);
void goi_ios_webview_set_user_agent(void *view, const char *ua);
void goi_ios_webview_focus(void *view);
void goi_ios_webview_destroy(void *view);
*/
import "C"

import "unsafe"

func iosWebviewCreate(win unsafe.Pointer, id int) unsafe.Pointer {
	var out unsafe.Pointer
	C.goi_ios_webview_create(win, C.int(id), &out)
	return out
}

func iosWebviewSetBounds(v unsafe.Pointer, x, y, w, h float64) {
	C.goi_ios_webview_set_bounds(v, C.double(x), C.double(y), C.double(w), C.double(h))
}
func iosWebviewSetVisible(v unsafe.Pointer, visible bool) {
	C.goi_ios_webview_set_visible(v, iosCBool(visible))
}
func iosWebviewLoadURL(v unsafe.Pointer, url string) {
	cu := C.CString(url)
	defer C.free(unsafe.Pointer(cu))
	C.goi_ios_webview_load_url(v, cu)
}
func iosWebviewLoadHTML(v unsafe.Pointer, html, base string) {
	ch, cb := C.CString(html), C.CString(base)
	defer C.free(unsafe.Pointer(ch))
	defer C.free(unsafe.Pointer(cb))
	C.goi_ios_webview_load_html(v, ch, cb)
}
func iosWebviewReload(v unsafe.Pointer) { C.goi_ios_webview_reload(v) }
func iosWebviewGoBack(v unsafe.Pointer) bool {
	return C.goi_ios_webview_go_back(v) != 0
}
func iosWebviewGoForward(v unsafe.Pointer) bool {
	return C.goi_ios_webview_go_forward(v) != 0
}
func iosWebviewEval(v unsafe.Pointer, js string) {
	cj := C.CString(js)
	defer C.free(unsafe.Pointer(cj))
	C.goi_ios_webview_eval(v, cj)
}
func iosWebviewSetZoom(v unsafe.Pointer, z float64) {
	C.goi_ios_webview_set_zoom(v, C.double(z))
}
func iosWebviewSetUserAgent(v unsafe.Pointer, ua string) {
	cu := C.CString(ua)
	defer C.free(unsafe.Pointer(cu))
	C.goi_ios_webview_set_user_agent(v, cu)
}
func iosWebviewFocus(v unsafe.Pointer)   { C.goi_ios_webview_focus(v) }
func iosWebviewDestroy(v unsafe.Pointer) { C.goi_ios_webview_destroy(v) }
