//go:build ios

package platform

/*
#cgo CFLAGS: -fobjc-arc -I${SRCDIR}
#cgo LDFLAGS: -framework UIKit -framework CoreBluetooth -framework Foundation -framework Security -framework LocalAuthentication -framework AVFoundation -framework Photos -framework CoreLocation -framework UserNotifications -framework UniformTypeIdentifiers -framework Contacts -framework EventKit -framework CoreMotion -framework CoreHaptics -framework MediaPlayer -framework WebKit -framework BackgroundTasks -framework CoreGraphics -framework CoreMedia -framework QuartzCore -framework Metal -framework CoreServices
#include "ios_bridge.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"time"
	"unsafe"
)

// iosGetInsets reads the window's safe area and keyboard height in device
// pixels. It also consumes the one-shot keyboard-hidden flag.
func iosGetInsets(window unsafe.Pointer) (left, top, right, bottom, ime, textScale float64, hidden bool) {
	var l, t, r, b, i, ts C.double
	var hid C.int
	C.goi_ios_get_insets(window, &l, &t, &r, &b, &i, &hid, &ts)
	return float64(l), float64(t), float64(r), float64(b), float64(i), float64(ts), hid != 0
}

func iosInstallKeyboard()                      { C.goi_ios_install_keyboard() }
func iosInstallBackGesture(win unsafe.Pointer) { C.goi_ios_install_back_gesture(win) }
func iosSetStatusBar(light bool) {
	C.goi_ios_set_status_bar(iosCBool(light))
}
func iosSetIdleTimer(disabled bool) {
	C.goi_ios_set_idle_timer(iosCBool(disabled))
}

func iosDataDir() (string, error) {
	p := C.goi_ios_data_dir()
	if p == nil {
		return "", errors.New("platform: cannot read the app data directory")
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), nil
}

func iosCacheDir() (string, error) {
	p := C.goi_ios_cache_dir()
	if p == nil {
		return "", errors.New("platform: cannot read the app cache directory")
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), nil
}

func iosDocumentsDir() (string, error) {
	p := C.goi_ios_documents_dir()
	if p == nil {
		return "", errors.New("platform: cannot read the documents directory")
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), nil
}

func iosHaptic(strength float32, length uint32) {
	C.goi_ios_haptic(C.float(strength), C.uint(length))
}

func iosShare(text string) {
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	C.goi_ios_share(cs)
}

func iosOpenURL(url string) bool {
	cs := C.CString(url)
	defer C.free(unsafe.Pointer(cs))
	return C.goi_ios_open_url(cs) != 0
}

func iosOpenSettings() bool { return C.goi_ios_open_settings() != 0 }

func iosPickFiles(mime string, multiple bool) {
	cs := C.CString(mime)
	defer C.free(unsafe.Pointer(cs))
	C.goi_ios_pick_files(cs, iosCBool(multiple))
}

func iosSaveFile(name string, data []byte) {
	cs := C.CString(name)
	defer C.free(unsafe.Pointer(cs))
	var ptr unsafe.Pointer
	if len(data) > 0 {
		ptr = unsafe.Pointer(&data[0])
	}
	C.goi_ios_save_file(cs, ptr, C.size_t(len(data)))
}

func iosNotify(title, body string, fireUnixMs int64, ident int, cancel bool) {
	ct := C.CString(title)
	defer C.free(unsafe.Pointer(ct))
	cb := C.CString(body)
	defer C.free(unsafe.Pointer(cb))
	C.goi_ios_notify(ct, cb, C.longlong(fireUnixMs), C.int(ident), iosCBool(cancel))
}

func iosNotifySetBadge(badge int) { C.goi_ios_notify_set_badge(C.int(badge)) }

func iosPermissionStatus(name string) int {
	cn := C.CString(name)
	defer C.free(unsafe.Pointer(cn))
	return int(C.goi_ios_permission_status(cn))
}

func iosRequestPermission(name string, timeoutSec float64) bool {
	cn := C.CString(name)
	defer C.free(unsafe.Pointer(cn))
	return C.goi_ios_request_permission(cn, C.double(timeoutSec)) != 0
}

func iosKeychainSet(service, key, value string) int {
	cs, ck, cv := C.CString(service), C.CString(key), C.CString(value)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ck))
	defer C.free(unsafe.Pointer(cv))
	return int(C.goi_ios_keychain_set(cs, ck, cv))
}

func iosKeychainGet(service, key string) (string, bool) {
	cs, ck := C.CString(service), C.CString(key)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ck))
	p := C.goi_ios_keychain_get(cs, ck)
	if p == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), true
}

func iosKeychainDelete(service, key string) int {
	cs, ck := C.CString(service), C.CString(key)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(ck))
	return int(C.goi_ios_keychain_delete(cs, ck))
}

func iosBiometricAvailable() bool { return C.goi_ios_biometric_available() != 0 }

func iosAuthenticate(reason string, timeoutSec float64) int {
	cr := C.CString(reason)
	defer C.free(unsafe.Pointer(cr))
	return int(C.goi_ios_authenticate(cr, C.double(timeoutSec)))
}

func iosLocationEnabled() bool { return C.goi_ios_location_enabled() != 0 }

func iosLocate(timeoutSec float64, coarse bool) (Location, error) {
	var lat, lon, acc C.double
	var when C.longlong
	var reason [128]C.char
	code := C.goi_ios_locate(C.double(timeoutSec), iosCBool(coarse), &lat, &lon, &acc, &when, &reason[0], C.size_t(len(reason)))
	if code == 0 {
		return Location{
			Latitude:  float64(lat),
			Longitude: float64(lon),
			Accuracy:  float64(acc),
			Time:      time.UnixMilli(int64(when)),
		}, nil
	}
	r := C.GoString(&reason[0])
	switch r {
	case "denied":
		return Location{}, ErrLocationDenied
	case "disabled":
		return Location{}, ErrLocationDisabled
	case "timeout":
		return Location{}, ErrLocationTimeout
	default:
		return Location{}, ErrLocationUnavailable
	}
}

func iosSensorsStart() bool { return C.goi_ios_sensors_start() != 0 }
func iosSensorsStop()       { C.goi_ios_sensors_stop() }

func iosSensorsRead() (accel, gyro, mag [3]float64, quat [4]float64, pressure float64, flags int) {
	var a, g, m [3]C.double
	var q [4]C.double
	var p C.double
	var f C.int
	C.goi_ios_sensors_read(&a[0], &g[0], &m[0], &q[0], &p, &f)
	for i := 0; i < 3; i++ {
		accel[i], gyro[i], mag[i] = float64(a[i]), float64(g[i]), float64(m[i])
	}
	for i := 0; i < 4; i++ {
		quat[i] = float64(q[i])
	}
	return accel, gyro, mag, quat, float64(p), int(f)
}

func iosPrintPDF(name string, data []byte) {
	cn := C.CString(name)
	defer C.free(unsafe.Pointer(cn))
	var ptr unsafe.Pointer
	if len(data) > 0 {
		ptr = unsafe.Pointer(&data[0])
	}
	C.goi_ios_print(ptr, C.size_t(len(data)), cn)
}

func iosMediaSet(enabled, playing bool, positionMs, durationMs int64, title, artist string) {
	ct, ca := C.CString(title), C.CString(artist)
	defer C.free(unsafe.Pointer(ct))
	defer C.free(unsafe.Pointer(ca))
	C.goi_ios_media_set(iosCBool(enabled), iosCBool(playing), C.longlong(positionMs), C.longlong(durationMs), ct, ca)
}

func iosPushEnable() { C.goi_ios_push_enable() }
func iosShortcutsSet(raw string) {
	cs := C.CString(raw)
	defer C.free(unsafe.Pointer(cs))
	C.goi_ios_shortcuts_set(cs)
}
func iosAnnounce(text string) {
	ct := C.CString(text)
	defer C.free(unsafe.Pointer(ct))
	C.goi_ios_announce(ct)
}
func iosBgUpdate(active bool) { C.goi_ios_bg_update(iosCBool(active)) }
func iosBgRegister(identifier string) {
	cs := C.CString(identifier)
	defer C.free(unsafe.Pointer(cs))
	C.goi_ios_bg_register(cs)
}

func iosTakeLaunchURL() string {
	p := C.goi_ios_take_launch_url()
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}

func iosRuntimeReady() { C.goi_ios_runtime_ready() }
