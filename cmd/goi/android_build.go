//go:build !js && !wasip1

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// buildAndroidLibrary builds the app as the c-shared library SDLActivity loads.
// The design is embedded the same way goi build embeds it, so the APK works
// without a device directory; a development build overrides that with the files
// pushed below.
func buildAndroidLibrary(dir string, cfg config, flags resolvedFlags, tools androidTools, target androidTarget, stdout, stderr io.Writer) error {
	return buildAndroidLibraryWith(dir, cfg, flags, tools, target, true, false, stdout, stderr)
}

// buildAndroidLibraryWith is the same build for either entry: a development one
// that logs to the app's directory and reads the design pushed over adb, or a
// release one that keeps the embedded design and carries no log. strip drops
// the symbol table for the package.
func buildAndroidLibraryWith(dir string, cfg config, flags resolvedFlags, tools androidTools, target androidTarget, dev, strip bool, stdout, stderr io.Writer) error {
	if err := prepareEmbed(dir, cfg.Entrypoint, cfg.Assets, !dev); err != nil {
		return err
	}
	designCount := 0
	compiledSetup := false
	if !dev {
		count, skipped, err := prepareDesignCodegenDetailed(dir, cfg.Entrypoint, cfg.Assets)
		if err != nil {
			return err
		}
		designCount = count
		if len(skipped) > 0 {
			return fmt.Errorf("goi: setup cannot be compiled natively: %s", strings.Join(skipped, "; "))
		}
		compiledSetup = true
	}
	if err := prepareAndroidEntry(dir, cfg, dev); err != nil {
		return err
	}

	if err := installAndroidDeps(dir, tools, target, stdout); err != nil {
		return err
	}

	cc := filepath.Join(tools.ndk, "toolchains", "llvm", "prebuilt", hostTag(), "bin",
		fmt.Sprintf("%s%d-clang", target.Triple, androidMinAPI))
	so := filepath.Join(dir, "android", "app", "src", "main", "jniLibs", target.ABI, "libmain.so")
	fmt.Fprintln(stdout, "goi: building libmain.so")
	args := []string{"build"}
	tags := appendBuildTag(flags.Tags, "goi_embed")
	if dev {
		tags = appendBuildTag(tags, "goi_dev")
	}
	if designCount > 0 {
		tags = appendBuildTag(tags, "goi_compiled")
		if compiledSetup {
			tags = appendBuildTag(tags, "goi_compiled_setup")
		}
	}
	if tagLine := strings.Join(tags, ","); tagLine != "" {
		args = append(args, "-tags", tagLine)
	}
	if strip {
		args = append(args, "-trimpath", "-ldflags", "-s -w")
	}
	args = append(args, "-buildmode=c-shared", "-o", so, "./"+filepath.ToSlash(cfg.Entrypoint))

	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	env := envWith(os.Environ(), "CGO_ENABLED", "1")
	env = envWith(env, "GOOS", "android")
	env = envWith(env, "GOARCH", target.GOARCH)
	env = envWith(env, "CC", cc)
	cmd.Env = env
	var buildErr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = io.MultiWriter(stderr, &buildErr)
	if err := cmd.Run(); err != nil {
		// The entry goi writes calls the framework through its JNI exports, so
		// a CLI older than the goi module it builds produces code that does not
		// compile. Say which of the two is stale instead of leaving the
		// generated file's error alone.
		if strings.Contains(buildErr.String(), "goi_android_gen.go") {
			return fmt.Errorf("%w\nthe goi CLI is older than the goi module it builds; update it with `goi setup`", err)
		}
		return err
	}
	return nil
}

// installAndroidDeps puts SDL3 where Gradle and SDLActivity want it: the AAR
// with the Java classes in app/libs, and the device's shared library in
// jniLibs. The AAR carries the library only as a prefab package, which a project
// without prefab would leave out of the APK.
func installAndroidDeps(dir string, tools androidTools, target androidTarget, stdout io.Writer) error {
	libs := filepath.Join(dir, "android", "app", "libs")
	jniLibs := filepath.Join(dir, "android", "app", "src", "main", "jniLibs")
	if err := installAndroidLibs(jniLibs, target); err != nil {
		return err
	}
	if err := installAndroidFFmpeg(dir, tools, target, stdout); err != nil {
		return err
	}
	jni := filepath.Join(jniLibs, target.ABI)
	aar := filepath.Join(libs, filepath.Base(tools.sdl3))
	if !isFile(aar) {
		if err := os.MkdirAll(libs, 0o755); err != nil {
			return err
		}
		if err := copyFile(tools.sdl3, aar, 0o644); err != nil {
			return err
		}
	}
	so := filepath.Join(jni, "libSDL3.so")
	if isFile(so) {
		return nil
	}
	r, err := zip.OpenReader(tools.sdl3)
	if err != nil {
		return fmt.Errorf("%s: %w", tools.sdl3, err)
	}
	defer r.Close()
	name := "prefab/modules/SDL3-shared/libs/android." + target.ABI + "/libSDL3.so"
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		if err := os.MkdirAll(jni, 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		out, err := os.Create(so)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
	return fmt.Errorf("%s has no %s", tools.sdl3, name)
}

// installAndroidLibs keeps one ABI in jniLibs. A directory left by a build for
// another target would otherwise be packaged into this APK, and the library the
// device cannot run is what turns an install into INSTALL_FAILED_NO_MATCHING_ABIS.
func installAndroidLibs(jniLibs string, target androidTarget) error {
	for _, other := range androidTargets {
		if other.ABI == target.ABI {
			continue
		}
		if err := os.RemoveAll(filepath.Join(jniLibs, other.ABI)); err != nil {
			return err
		}
	}
	return os.MkdirAll(filepath.Join(jniLibs, target.ABI), 0o755)
}

// prepareAndroidEntry updates the generated SDL_main entry an Android build
// needs unless the project already has one of its own.
func prepareAndroidEntry(dir string, cfg config, dev bool) error {
	pkgDir := resolvePath(dir, cfg.Entrypoint)
	has, err := packageHasSDLMain(pkgDir)
	if err != nil || has {
		if err == nil && has {
			// The user added an entry of their own; drop any generated one a
			// previous build left behind so Android does not compile two.
			file := filepath.Join(pkgDir, "goi_android_gen.go")
			if hasGeneratedMark(file, androidGeneratedMark) {
				_ = os.Remove(file)
			}
		}
		return err
	}
	file := filepath.Join(pkgDir, "goi_android_gen.go")
	return writeGeneratedFile(file, androidEntrySource(cfg.ID, cfg, dev), androidGeneratedMark, 0o644)
}

// androidEntrySource is what SDLActivity calls. It runs the project's own main,
// after handing ui the design pushed over adb when there is one: a development
// build then reads the design from the device instead of the embedded copy. A
// release build keeps the embedded copy and writes no debug log.
//
// The arguments are the JNI names the activity calls, which carry the app id, so
// one project's entry cannot be copied to another.
func androidEntrySource(id string, cfg config, dev bool) string {
	base := "Java_" + strings.ReplaceAll(id, ".", "_") + "_MainActivity_"
	devMain := ""
	if dev {
		devMain = "	goiDevLog()\n	if dir := goiDevDesign(); dir != \"\" {\n		ui.RegisterAssets(ui.DirAssets(dir))\n	}\n"
	}
	orientation := ""
	if v := strings.TrimSpace(cfg.Android.Orientation); v != "" {
		orientation = "	ui.SetOrientation(\"" + v + "\")\n"
	}
	pushInit := ""
	if androidFCMEnabled(cfg) {
		pushInit = "	ui.EnableNativePush()\n"
	}
	return fmt.Sprintf(androidEntryTemplate, base+"goiBack", base+"goiImeHidden", base+"goiInsets", base+"goiBarIcons", base+"goiInputType", devMain,
		base+"goiShare", orientation, base+"goiNotification", base+"goiPermissionRequest", base+"goiPermissionResult",
		base+"goiFileRequest", base+"goiFileResult", base+"goiFontScale",
		base+"goiWebviewCommand", base+"goiWebviewMessage",
		base+"goiAwake", base+"goiNetwork", base+"goiIncoming",
		base+"goiSaveRequest", base+"goiSaveResult", base+"goiNativeDir",
		base+"goiAnnouncement", base+"goiA11yTree", base+"goiA11yAction",
		base+"goiReducedMotion", base+"goiSecureRequest", base+"goiSecureResult",
		base+"goiMediaState", base+"goiMediaCommand",
		base+"goiScheduledNotification", base+"goiAutofill",
		base+"goiLocationRequest", base+"goiLocationResult", base+"goiTaskState",
		base+"goiPushEnabled", base+"goiPushToken", base+"goiPushMessage", base+"goiPushClick", pushInit,
		base+"goiLocationCoarse", base+"goiLocationSettings", base+"goiLocationEnabled", base+"goiSensorsWanted", base+"goiSensorValues",
		base+"goiTaskAction", base+"goiJobRequest",
		base+"goiShortcutRequest", base+"goiWidgetRequest", base+"goiShortcutClick",
		base+"goiCameraDetails", base+"goiCameraFormat",
		base+"goiBackStart", base+"goiBackProgress", base+"goiBackCancel", base+"goiBackInvoke", base+"goiAccentColor")
}

const androidEntryTemplate = `// Code generated by goi run -d android. DO NOT EDIT.

//go:build android

package main

/*
#include <jni.h>
#include <stdlib.h>

// goiNewString builds a Java string from a C one, which NewStringUTF is a
// function of the JNI environment goi cannot call without this shim.
static jstring goiNewString(JNIEnv *env, const char *s) {
	return (*env)->NewStringUTF(env, s);
}

// goiCString reads a Java string as C; the caller releases it with
// goiFreeCString, which keeps the JNI reference counting in one place.
static const char *goiCString(JNIEnv *env, jstring s) {
	return (*env)->GetStringUTFChars(env, s, NULL);
}

static void goiFreeCString(JNIEnv *env, jstring s, const char *c) {
	(*env)->ReleaseStringUTFChars(env, s, c);
}
*/
import "C"

import (
	"os"
	"strings"
	"time"
	"unsafe"

	"github.com/goi-gui/goi/ui"
)

// %[1]s is what MainActivity.onBackPressed calls. Android would otherwise
// finish the activity, which leaves a design no way to close what it opened
// first; ui.RequestBack hands the press to the frame instead.
//
//export %[1]s
func %[1]s(env *C.JNIEnv, thiz C.jobject) {
	ui.RequestBack()
}

// %[2]s tells the app the system took the keyboard away on its own, which a
// phone does when back is pressed while typing. The field that owned it lets go,
// so the keyboard does not come back with no way to type.
//
//export %[2]s
func %[2]s(env *C.JNIEnv, thiz C.jobject) {
	ui.NotifyImeHidden()
}

// %[3]s reports the system bars and the keyboard, in device pixels. A design
// reads the bars in logical pixels as app.statusBarHeight,
// app.navigationBarHeight and app.safeAreaLeft/app.safeAreaRight, and pads with
// them when it does not want to draw under the bars. Left and right are the
// display cutout on a phone held sideways. The keyboard height is what the frame
// loop eases the design's layout up by.
//
//export %[3]s
func %[3]s(env *C.JNIEnv, thiz C.jobject, left C.jint, top C.jint, right C.jint, bottom C.jint, ime C.jint) {
	ui.SetSystemInsets(float64(left), float64(top), float64(right), float64(bottom), float64(ime))
}

// %[4]s is what Java asks for the bar icon colour: -1 leaves it to the system,
// bit 0 is light status icons, bit 1 light navigation icons.
//
//export %[4]s
func %[4]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	return C.jint(ui.BarIconBits())
}

// %[5]s is the keyboard the focused field asks for, as an Android InputType, or
// 0 when no field has focus. Java puts it on SDL's hidden text view, which SDL
// only does when it shows the keyboard: moving focus between two fields keeps
// the same keyboard open, so the type has to be pushed.
//
//export %[5]s
func %[5]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	return C.jint(ui.TextInputType())
}

// %[9]s is the notification ui.Notify queued, as "title\nbody", or null.
//
//export %[9]s
func %[9]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	note := ui.TakeNotification()
	if note == "" {
		var none C.jstring
		return none
	}
	s := C.CString(note)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[10]s is the runtime permission ui.RequestPermission is waiting on, or null.
//
//export %[10]s
func %[10]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	name := ui.TakePermissionRequest()
	if name == "" {
		var none C.jstring
		return none
	}
	s := C.CString(name)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[15]s is the next command for the activity's native web view, or null.
//
//export %[15]s
func %[15]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	cmd := ui.TakeWebviewCommand()
	if cmd == "" {
		var none C.jstring
		return none
	}
	s := C.CString(cmd)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[16]s is a message a page posted through its bridge.
//
//export %[16]s
func %[16]s(env *C.JNIEnv, thiz C.jobject, id C.jint, message C.jstring) {
	c := C.goiCString(env, message)
	defer C.goiFreeCString(env, message, c)
	ui.QueueWebviewMessage(int(id), C.GoString(c))
}

// %[14]s carries the phone's font-size setting to Go: 1 is the design's own
// sizes, and a design reads it as app.textScale.
//
//export %[14]s
func %[14]s(env *C.JNIEnv, thiz C.jobject, scale C.jfloat) {
	ui.SetTextScale(float64(scale))
}

// %[12]s is the file picker request, "mime\n1" for several files and "mime\n0"
// for one, or null when there is nothing to pick.
//
//export %[12]s
func %[12]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	request := ui.TakeFileRequest()
	if request == "" {
		var none C.jstring
		return none
	}
	s := C.CString(request)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[13]s is the picked paths, newline separated, or null when the user
// canceled. The activity copies each document into the app's cache, so these
// are paths a design can read.
//
//export %[13]s
func %[13]s(env *C.JNIEnv, thiz C.jobject, paths C.jstring) {
	c := C.goiCString(env, paths)
	defer C.goiFreeCString(env, paths, c)
	text := C.GoString(c)
	if text == "" {
		ui.CompleteFiles(nil)
		return
	}
	ui.CompleteFiles(strings.Split(text, "\n"))
}

// %[11]s is the user's answer to a permission dialog.
//
//export %[11]s
func %[11]s(env *C.JNIEnv, thiz C.jobject, granted C.jint) {
	ui.CompletePermission(granted != 0)
}

// %[7]s is the text ui.Share queued, or null when there is nothing to share.
// Java starts the chooser with it; the poll is what carries the request from Go
// to the activity.
//
//export %[7]s
func %[7]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	text := ui.TakeShare()
	if text == "" {
		var none C.jstring
		return none
	}
	s := C.CString(text)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[17]s is 1 while a design asked the screen to stay on, and 0 when it did
// not. Java keeps the window flag in step with it.
//
//export %[17]s
func %[17]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	return C.jint(ui.AwakeBits())
}

// %[18]s tells Go whether the phone has internet access, which a design reads
// as ui.Online. Java sends it when the answer changes.
//
//export %[18]s
func %[18]s(env *C.JNIEnv, thiz C.jobject, online C.jboolean) {
	ui.SetNetworkState(online != 0)
}

// %[19]s carries the link or the shared text the activity was opened with, or
// received while it was open. Either may be null.
//
//export %[19]s
func %[19]s(env *C.JNIEnv, thiz C.jobject, url C.jstring, text C.jstring) {
	ui.QueueIncoming(goiJavaString(env, url), goiJavaString(env, text))
}

// goiJavaString reads a Java string the activity passes for a link or a share.
// Java sends "" rather than null, so there is always a string to read.
func goiJavaString(env *C.JNIEnv, s C.jstring) string {
	c := C.goiCString(env, s)
	defer C.goiFreeCString(env, s, c)
	return C.GoString(c)
}

// %[20]s is the save ui.SaveBytes queued, as "name\nmime\npath", or null when
// there is nothing to save.
//
//export %[20]s
func %[20]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	request := ui.TakeSaveRequest()
	if request == "" {
		var none C.jstring
		return none
	}
	s := C.CString(request)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[21]s is the user's answer to the create-document dialog: 1 when the file
// was saved, 0 when the dialog was dismissed.
//
//export %[21]s
func %[21]s(env *C.JNIEnv, thiz C.jobject, saved C.jint) {
	ui.CompleteSave(saved != 0)
}

// %[22]s is the directory the APK's native libraries were extracted into. goi
// ships its ffmpeg there, because Android only lets an app execute a binary from
// that directory, not from its own files.
//
//export %[22]s
func %[22]s(env *C.JNIEnv, thiz C.jobject, dir C.jstring) {
	lib := goiJavaString(env, dir)
	if lib == "" {
		return
	}
	bin := lib + "/libffmpeg.so"
	if info, err := os.Stat(bin); err == nil && info.Mode().IsRegular() {
		os.Setenv("GOI_FFMPEG", bin)
	}
}

// %[23]s is the accessibility announcement ui.Announce queued, or null.
//
//export %[23]s
func %[23]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	text := ui.TakeAnnouncement()
	if text == "" {
		var none C.jstring
		return none
	}
	s := C.CString(text)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[24]s is the semantic tree as JSON for the activity's accessibility view.
//
//export %[24]s
func %[24]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	snapshot := ui.AccessibilitySnapshot()
	if snapshot == "" {
		var none C.jstring
		return none
	}
	s := C.CString(snapshot)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[25]s carries a screen-reader action back to the node it names.
//
//export %[25]s
func %[25]s(env *C.JNIEnv, thiz C.jobject, id C.jint, action C.jstring, text C.jstring) {
	ui.PerformAccessibilityAction(int(id), goiJavaString(env, action), goiJavaString(env, text))
}

// %[26]s carries the system's remove-animations setting to Go.
//
//export %[26]s
func %[26]s(env *C.JNIEnv, thiz C.jobject, on C.jboolean) {
	ui.SetPlatformReducedMotion(on != 0)
}

// %[27]s is the next secure storage or biometrics request, or null.
//
//export %[27]s
func %[27]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	line := ui.TakeSecureRequest()
	if line == "" {
		var none C.jstring
		return none
	}
	s := C.CString(line)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[28]s carries the activity's answer to the waiting secure call.
//
//export %[28]s
func %[28]s(env *C.JNIEnv, thiz C.jobject, id C.jint, value C.jstring, reason C.jstring) {
	ui.CompleteSecureRequest(int(id), goiJavaString(env, value), goiJavaString(env, reason))
}

// %[29]s is the current media session state as JSON, or null.
//
//export %[29]s
func %[29]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	state := ui.TakeMediaState()
	if state == "" {
		var none C.jstring
		return none
	}
	s := C.CString(state)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[30]s carries a play, pause, seek or stop from the media session.
//
//export %[30]s
func %[30]s(env *C.JNIEnv, thiz C.jobject, action C.jstring, position C.jlong) {
	ui.SetMediaCommand(goiJavaString(env, action), int64(position))
}

// %[31]s is the next ui.NotifyAt schedule or cancel request, as JSON, or null.
//
//export %[31]s
func %[31]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	req := ui.TakeScheduledNotification()
	if req == "" {
		var none C.jstring
		return none
	}
	s := C.CString(req)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[32]s is the focused field's autofill description as JSON, or null when no
// hinted field has focus.
//
//export %[32]s
func %[32]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	info := ui.TextAutofill()
	if info == "" {
		var none C.jstring
		return none
	}
	s := C.CString(info)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[33]s is the pending location request id, or 0 when none is waiting.
//
//export %[33]s
func %[33]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	return C.jint(ui.TakeLocationRequest())
}

// %[34]s carries the activity's location fix or error code back to Go.
//
//export %[34]s
func %[34]s(env *C.JNIEnv, thiz C.jobject, id C.jint, lat C.jdouble, lon C.jdouble, accuracy C.jfloat, timestamp C.jlong, reason C.jstring) {
	ui.CompleteLocationRequest(int(id), float64(lat), float64(lon), float64(accuracy), int64(timestamp), goiJavaString(env, reason))
}

// %[35]s is the active background task summary as JSON, or null.
//
//export %[35]s
func %[35]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	state := ui.TakeTaskState()
	if state == "" {
		var none C.jstring
		return none
	}
	s := C.CString(state)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[36]s is 1 when FCM push is enabled in goi.yaml.
//
//export %[36]s
func %[36]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	return C.jint(ui.AndroidPushEnabled())
}

// %[37]s carries a new FCM registration token.
//
//export %[37]s
func %[37]s(env *C.JNIEnv, thiz C.jobject, token C.jstring) {
	ui.QueueNativePushToken(goiJavaString(env, token))
}

// %[38]s carries an incoming FCM message as JSON.
//
//export %[38]s
func %[38]s(env *C.JNIEnv, thiz C.jobject, raw C.jstring) {
	ui.QueueNativePushMessage(goiJavaString(env, raw))
}

// %[39]s carries a notification click route.
//
//export %[39]s
func %[39]s(env *C.JNIEnv, thiz C.jobject, route C.jstring) {
	ui.QueueNativePushClick(goiJavaString(env, route))
}

// %[41]s reports whether the pending location request is coarse-only.
//
//export %[41]s
func %[41]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	if ui.TakeLocationRequestCoarse() {
		return 1
	}
	return 0
}

// %[42]s is 1 when the app asked to open the system location settings.
//
//export %[42]s
func %[42]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	if platformTakeLocationSettings() {
		return 1
	}
	return 0
}

// %[43]s carries the phone's location-provider enabled state to Go.
//
//export %[43]s
func %[43]s(env *C.JNIEnv, thiz C.jobject, on C.jboolean) {
	if on != 0 {
		ui.SetLocationEnabled(true)
	} else {
		ui.SetLocationEnabled(false)
	}
}

// %[44]s is 1 while an open Sensors handle wants Android extra sensors.
//
//export %[44]s
func %[44]s(env *C.JNIEnv, thiz C.jobject) C.jint {
	if ui.AndroidSensorsWanted() {
		return 1
	}
	return 0
}

// platformTakeLocationSettings reads the queued settings request from ui.
func platformTakeLocationSettings() bool { return ui.TakeOpenLocationSettingsRequest() }

// %[45]s carries one Android SensorManager reading to Go.
//
//export %[45]s
func %[45]s(env *C.JNIEnv, thiz C.jobject, kind C.jint, a C.jfloat, b C.jfloat, c C.jfloat, d C.jfloat) {
	ui.UpdateAndroidSensor(int(kind), float64(a), float64(b), float64(c), float64(d))
}

// %[46]s carries a notification Pause/Cancel action back to Go.
//
//export %[46]s
func %[46]s(env *C.JNIEnv, thiz C.jobject, id C.jint, action C.jstring) {
	ui.ExecuteBackgroundTaskAction(int(id), goiJavaString(env, action))
}

// %[47]s is the next persistent background-job schedule/cancel request as JSON,
// or null.
//
//export %[47]s
func %[47]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	req := ui.TakeBackgroundJobRequest()
	if req == "" {
		var none C.jstring
		return none
	}
	s := C.CString(req)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[48]s is the next dynamic shortcut ShortcutManager operation as JSON, or
// null.
//
//export %[48]s
func %[48]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	req := ui.TakeDynamicShortcutRequest()
	if req == "" {
		var none C.jstring
		return none
	}
	s := C.CString(req)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[49]s is the next live widget update as JSON, or null.
//
//export %[49]s
func %[49]s(env *C.JNIEnv, thiz C.jobject) C.jstring {
	req := ui.TakeWidgetUpdate()
	if req == "" {
		var none C.jstring
		return none
	}
	s := C.CString(req)
	defer C.free(unsafe.Pointer(s))
	return C.goiNewString(env, s)
}

// %[50]s carries a dynamic shortcut tap (id, url) to Go.
//
//export %[50]s
func %[50]s(env *C.JNIEnv, thiz C.jobject, id C.jstring, url C.jstring) {
	cid := C.goiCString(env, id)
	cur := C.goiCString(env, url)
	ui.QueueShortcutClick(C.GoString(cid), C.GoString(cur))
	C.goiFreeCString(env, id, cid)
	C.goiFreeCString(env, url, cur)
}

// %[51]s carries one camera's id, sensor rotation and geometry to Go.
//
//export %[51]s
func %[51]s(env *C.JNIEnv, thiz C.jobject, id C.jstring, facing C.jint, rotation C.jint, focal C.jfloat, physW C.jfloat, physH C.jfloat, minFocus C.jfloat) {
	ui.SetCameraDetails(goiJavaString(env, id), int(facing), int(rotation), float64(focal), float64(physW), float64(physH), float64(minFocus))
}

// %[52]s carries one camera's supported preview size to Go.
//
//export %[52]s
func %[52]s(env *C.JNIEnv, thiz C.jobject, id C.jstring, width C.jint, height C.jint, fps C.jint) {
	ui.SetCameraFormat(goiJavaString(env, id), int(width), int(height), int(fps))
}

// %[53]s starts an Android predictive back gesture; edge is 0 left, 1 right.
//
//export %[53]s
func %[53]s(env *C.JNIEnv, thiz C.jobject, edge C.jint) {
	ui.SystemBackStart(int(edge))
}

// %[54]s carries the predictive back progress, 0 to 1.
//
//export %[54]s
func %[54]s(env *C.JNIEnv, thiz C.jobject, progress C.jfloat) {
	ui.SystemBackProgress(float64(progress))
}

// %[55]s cancels a predictive back gesture.
//
//export %[55]s
func %[55]s(env *C.JNIEnv, thiz C.jobject) {
	ui.SystemBackCancel()
}

// %[56]s invokes the back action at the end of the gesture.
//
//export %[56]s
func %[56]s(env *C.JNIEnv, thiz C.jobject) {
	ui.SystemBackInvoke()
}

// %[57]s carries the system accent colour, 0 when the platform has none.
//
//export %[57]s
func %[57]s(env *C.JNIEnv, thiz C.jobject, color C.jint) {
	v := uint32(color)
	ui.SetPlatformAccent(int((v>>16)&255), int((v>>8)&255), int(v&255))
}

//export SDL_main
func SDL_main(argc C.int, argv **C.char) C.int {
	goiTmpDir()
%[8]s%[6]s%[40]s	goiDismissSplash()
	main()
	return 0
}

// goiDevLog sends the app's output to a file in its own directory, because an
// Android app has no console: the framework's debug lines and the app's own
// prints land in files/goi.log, which adb shows with run-as.
func goiDevLog() {
	dir, ok := goiFilesDir()
	if !ok {
		return
	}
	f, err := os.OpenFile(dir+"/goi.log", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	os.Stdout = f
	os.Stderr = f
	os.Setenv("GOI_DEBUG", "TRUE")
}

// goiTmpDir gives the app a writable temporary directory: Android has no /tmp,
// and a goi:// design is extracted before the web view can load it.
func goiTmpDir() {
	dir, ok := goiFilesDir()
	if !ok {
		return
	}
	tmp := dir + "/tmp"
	if os.MkdirAll(tmp, 0o755) != nil {
		return
	}
	os.Setenv("TMPDIR", tmp)
}

// goiFilesDir is the app's private directory. An Android app cannot read the
// environment, and /proc/self/cmdline is its package name.
func goiFilesDir() (string, bool) {
	b, err := os.ReadFile("/proc/self/cmdline")
	if err != nil {
		return "", false
	}
	pkg := strings.Trim(string(b), "\x00")
	if pkg == "" || strings.ContainsAny(pkg, "/ ") {
		return "", false
	}
	return "/data/user/0/" + pkg + "/files", true
}

// goiDevDesign is the directory goi run -d android pushes the design into, or
// "" when the app is not a development build.
func goiDevDesign() string {
	dir, ok := goiFilesDir()
	if !ok {
		return ""
	}
	dir += "/goi"
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir
	}
	return ""
}

// goiDismissSplash takes the splash screen down once the app has drawn a frame.
// MainActivity keeps it up until then, so the window never shows a bare surface
// while the design loads.
func goiDismissSplash() {
	dir, ok := goiFilesDir()
	if !ok {
		return
	}
	go func() {
		for ui.FrameCount() == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		os.Remove(dir + "/goi-splash")
	}()
}
`

// packageHasSDLMain reports whether the entrypoint already exports SDL_main, as
// an app written before goi run -d android does.
func packageHasSDLMain(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return false, err
		}
		if entry.Name() == "goi_android_gen.go" && strings.Contains(string(b), androidGeneratedMark) {
			continue
		}
		if strings.Contains(string(b), "SDL_main") {
			return true, nil
		}
	}
	return false, nil
}

// androidAssemble runs Gradle and returns the debug APK.
func androidAssemble(project androidProject, tools androidTools, stdout, stderr io.Writer) (string, error) {
	fmt.Fprintln(stdout, "goi: assembling the APK")
	cmd := exec.Command(tools.gradle, "-q", "-p", project.dir, ":app:assembleDebug")
	env := envWith(os.Environ(), "ANDROID_HOME", tools.sdk)
	env = envWith(env, "ANDROID_SDK_ROOT", tools.sdk)
	if tools.java != "" {
		env = envWith(env, "JAVA_HOME", tools.java)
	}
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("gradle: %w", err)
	}
	apk := filepath.Join(project.dir, "app", "build", "outputs", "apk", "debug", "app-debug.apk")
	if !isFile(apk) {
		return "", fmt.Errorf("gradle wrote no APK to %s", apk)
	}
	return apk, nil
}

// adbRun runs one adb command against the selected device, keeping its stderr
// for the error.
func adbRun(stdout io.Writer, tools androidTools, device androidDevice, args ...string) error {
	cmd := exec.Command(tools.adb, append([]string{"-s", device.Serial}, args...)...)
	var errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &errBuf
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errBuf.String()); msg != "" {
			return fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("adb %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// pushAndroidDesign copies the design to the app's private directory, where the
// running app reloads it. run-as is what makes that writable from a computer;
// it needs the debug build goi installs.
func pushAndroidDesign(assets, id string, tools androidTools, device androidDevice, stdout io.Writer) error {
	archive, err := tarDir(assets)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, "goi: pushing the design")
	if err := adbRun(stdout, tools, device, "shell", "run-as", id, "mkdir", "-p", devDesignDir); err != nil {
		return err
	}
	cmd := exec.Command(tools.adb, "-s", device.Serial, "shell", "run-as", id, "tar", "-x", "-C", devDesignDir, "-f", "-")
	cmd.Stdin = bytes.NewReader(archive)
	var errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &errBuf
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errBuf.String()); msg != "" {
			return fmt.Errorf("push design: %w: %s", err, msg)
		}
		return fmt.Errorf("push design: %w", err)
	}
	return nil
}

// devDesignDir is where the pushed design lands, relative to the app's data
// directory, which is where run-as starts.
const devDesignDir = "files/goi"

// tarDir packs the design tree, so one adb command carries every file.
func tarDir(root string) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		if entry.IsDir() {
			header.Name += "/"
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// hostTag is the NDK's prebuilt directory for this computer.
func hostTag() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		return "linux-x86_64"
	case "linux/arm64":
		return "linux-aarch64"
	case "darwin/amd64":
		return "darwin-x86_64"
	case "darwin/arm64":
		return "darwin-arm64"
	}
	return "windows-x86_64"
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// newestMatch returns the highest sorted name matching pattern in dir, which is
// how the newest NDK or Gradle install is picked without a config file.
func newestMatch(dir, pattern string) string {
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	return matches[len(matches)-1]
}

func newestFile(dir, suffix string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), suffix) {
			names = append(names, filepath.Join(dir, entry.Name()))
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return names[len(names)-1]
}
