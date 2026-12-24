//go:build ios

package platform

import (
	"errors"
	"os"
	"sync"
	"time"
)

const supportedPicker = true
const supportedPermissions = true

func init() {
	deliverShare = iosShare
	deliverAnnouncement = iosAnnounce
	applyDynamicShortcuts = iosShortcutsSet
	enableNativePush = iosPushEnable
	applyBackgroundTasks = func() {
		backgroundMu.Lock()
		active := len(backgroundTasks) > 0
		backgroundMu.Unlock()
		iosBgUpdate(active)
	}
	platformHaptic = func(strength float32, length uint32) bool {
		iosHaptic(strength, length)
		return true
	}
	pickNative = iosPickNative
	saveNative = iosSaveNative
	iosBgRegister("")
}

// --- Data directory --------------------------------------------------------

// AppDataDir is the app's private Application Support directory, the sandbox
// location that survives updates and needs no permission.
func AppDataDir() (string, error) {
	dir, err := iosDataDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// AppCacheDir is the app's private Caches directory, which iOS may purge when
// storage runs low.
func AppCacheDir() (string, error) {
	dir, err := iosCacheDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// --- Awake -----------------------------------------------------------------

// applyAwake keeps the screen from locking while the app is in front.
func applyAwake(on bool) { iosSetIdleTimer(on) }

// --- Share -----------------------------------------------------------------

// ShareSupported reports that the system share sheet is available.
func ShareSupported() bool { return true }

// --- File picker and save --------------------------------------------------

var iosPick struct {
	sync.Mutex
	ch chan pickResult
}

func iosPickNative(mime string, multiple bool) ([]string, bool) {
	ch := make(chan pickResult, 1)
	iosPick.Lock()
	iosPick.ch = ch
	iosPick.Unlock()
	iosPickFiles(mime, multiple)
	select {
	case r := <-ch:
		return r.paths, r.canceled
	case <-time.After(5 * time.Minute):
		return nil, true
	}
}

func goiPickDeliver(raw string, _ bool) {
	iosPick.Lock()
	ch := iosPick.ch
	iosPick.ch = nil
	iosPick.Unlock()
	if ch == nil {
		return
	}
	paths := decodeIOSPaths(raw)
	ch <- pickResult{paths: paths, canceled: len(paths) == 0}
}

func iosSaveNative(name, mime, path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	ch := make(chan bool, 1)
	iosSave.Lock()
	iosSave.ch = ch
	iosSave.Unlock()
	iosSaveFile(name, data)
	select {
	case ok := <-ch:
		return ok
	case <-time.After(5 * time.Minute):
		return false
	}
}

var iosSave struct {
	sync.Mutex
	ch chan bool
}

func goiIosSaveResult(ok bool) {
	iosSave.Lock()
	ch := iosSave.ch
	iosSave.ch = nil
	iosSave.Unlock()
	if ch != nil {
		ch <- ok
	}
}

// --- Notifications ---------------------------------------------------------

// IOSNotify posts a local notification now. The user is asked for notification
// permission the first time.
func IOSNotify(title, body string) error {
	iosNotify(title, body, 0, 0, false)
	return nil
}

// IOSNotifyAt schedules a local notification for id at when. id also cancels it.
func IOSNotifyAt(id int, title, body string, when time.Time) {
	iosNotify(title, body, when.UnixMilli(), id, false)
}

// IOSCancelNotification removes a scheduled or delivered notification by id.
func IOSCancelNotification(id int) {
	iosNotify("", "", 0, id, true)
}

// IOSSetBadge sets the app icon badge.
func IOSSetBadge(badge int) { iosNotifySetBadge(badge) }

// --- Permission ------------------------------------------------------------

// RequestPermissionIOS asks the system for one permission name and waits for
// the answer. Names are the short names from goi.yaml: camera, microphone,
// photos, location, notifications, contacts, calendar, reminders, motion,
// bluetooth, faceid.
func RequestPermissionIOS(name string) bool { return iosRequestPermission(name, 60) }

// PermissionStatusIOS reports 0 not determined, 1 granted, 2 denied, 3 restricted.
func PermissionStatusIOS(name string) int { return iosPermissionStatus(name) }

// --- Location --------------------------------------------------------------

// LocateWithOptions asks for one location fix with a 30 second limit.
func LocateWithOptions(opt LocationOptions) (Location, error) {
	return iosLocate(30, opt.CoarseOnly)
}

// Locate is LocateWithOptions with default accuracy.
func Locate() (Location, error) { return LocateWithOptions(LocationOptions{}) }

func TakeLocationRequest() int        { return 0 }
func TakeLocationRequestCoarse() bool { return false }
func CompleteLocationRequest(id int, latitude, longitude, accuracy float64, timestampMs int64, reason string) {
}
func OpenLocationSettings() error {
	if !iosOpenSettings() {
		return ErrLocationUnsupported
	}
	return nil
}
func TakeOpenLocationSettingsRequest() bool { return false }
func SetLocationEnabled(on bool)            {}
func LocationEnabled() bool                 { return iosLocationEnabled() }

// --- Printing --------------------------------------------------------------

var iosPrint struct {
	sync.Mutex
	ch chan bool
}

// PrintSupported reports that UIPrintInteractionController is available.
func PrintSupported() bool { return true }

// PrintPDF shows the system print sheet for a PDF. It waits until the sheet
// closes and reports whether the user printed.
func PrintPDF(name string, data []byte) error {
	if len(data) == 0 {
		return errEmptyPrint
	}
	ch := make(chan bool, 1)
	iosPrint.Lock()
	iosPrint.ch = ch
	iosPrint.Unlock()
	iosPrintPDF(name, data)
	select {
	case ok := <-ch:
		if !ok {
			return ErrPrintCanceled
		}
		return nil
	case <-time.After(5 * time.Minute):
		return ErrPrintCanceled
	}
}

func goiPrintDeliver(ok bool) {
	iosPrint.Lock()
	ch := iosPrint.ch
	iosPrint.ch = nil
	iosPrint.Unlock()
	if ch != nil {
		ch <- ok
	}
}

// --- Push ------------------------------------------------------------------

// --- Open URL --------------------------------------------------------------

// IOSOpenURL asks UIKit to open an external URL.
func IOSOpenURL(url string) error {
	if !iosOpenURL(url) {
		return os.ErrInvalid
	}
	return nil
}

// --- Background jobs -------------------------------------------------------

// IOSDocumentsDir returns the app's Documents directory.
func IOSDocumentsDir() (string, error) { return iosDocumentsDir() }

// ErrPrintCanceled reports that the user dismissed the print sheet.
var ErrPrintCanceled = errors.New("platform: printing was canceled")

var errEmptyPrint = errors.New("platform: PrintPDF needs PDF data")

// memoryWarningHooks let the framework react to UIKit's memory warning.
var memoryWarningHooks []func()

// SetMemoryWarningHook installs a callback run when iOS reports low memory.
func SetMemoryWarningHook(fn func()) { memoryWarningHooks = append(memoryWarningHooks, fn) }

func goiMemoryWarning() {
	for _, fn := range memoryWarningHooks {
		fn()
	}
}
