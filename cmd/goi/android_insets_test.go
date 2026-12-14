package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAndroidInsetsAndBarIconsWiring: Java calls the two natives through their
// exact names, so a rename on either side is a crash on the phone and nothing
// else. The activity and the generated entry have to agree.
func TestAndroidInsetsAndBarIconsWiring(t *testing.T) {
	dir := t.TempDir()
	cfg := config{Name: "Counter", ID: "com.example.counter", Assets: "assets", Entrypoint: "."}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	activity, err := os.ReadFile(filepath.Join(project.dir, "app", "src", "main", "java", "com", "example", "counter", "MainActivity.java"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"goiInsets(bars.left, bars.top, bars.right, bars.bottom, ime.bottom);",
		"startSystemPoll();",
		"setDecorFitsSystemWindows(false);",
		"private static native void goiInsets(int left, int top, int right, int bottom, int ime);",
		"private static native int goiBarIcons();",
		"private static native int goiInputType();",
		"applyInputType(goiInputType());",
		"private static native String goiShare();",
		"shareText(share);",
		"private static native String goiNotification();",
		"private static native String goiAnnouncement();",
		"announceForAccessibility(announcement);",
		"private static native String goiA11yTree();",
		"private static native void goiA11yAction(int id, String action, String text);",
		"private static native void goiReducedMotion(boolean on);",
		"reduceMotionEnabled()",
		"ANIMATOR_DURATION_SCALE",
		"private static native String goiSecureRequest();",
		"private static native void goiSecureResult(int id, String value, String error);",
		"static native String goiMediaState();",
		"static native void goiMediaCommand(String action, long position);",
		"private static native String goiScheduledNotification();",
		"handleScheduledNotification(scheduled);",
		"new org.libsdl.app.GoiTextEdit(this)",
		"private static native String goiAutofill();",
		"setGoiAutofill(autofill)",
		"public static void goiAutofillAction(int id, String action, String text)",
		"scheduleNotificationAlarm(",
		"cancelScheduledNotification(",
		"GoiAlarmReceiver.class",
		"GoiMediaService.running",
		"startForegroundService(new Intent(MainActivity.this, GoiMediaService.class))",
		"while ((secure = goiSecureRequest()) != null)",
		"goiSecureSet(",
		"BiometricPrompt",
		"KeyGenParameterSpec",
		"getAccessibilityNodeProvider()",
		"class GoiA11yView extends View",
		"a11yView.setTree(a11y);",
		"private static native String goiPermissionRequest();",
		"private static native void goiPermissionResult(int granted);",
		"postNotification(note);",
		"onRequestPermissionsResult(int requestCode",
		"private static native String goiFileRequest();",
		"private static native void goiFileResult(String paths);",
		"private static native void goiFontScale(float scale);",
		"onConfigurationChanged(Configuration newConfig)",
		"private static native String goiWebviewCommand();",
		"private static native void goiWebviewMessage(int id, String message);",
		"createWebview(id);",
		"applyWebviewCommand(command);",
		"\"goiHost\"",
		"openFilePicker(pick);",
		"copyPicked(android.net.Uri uri)",
	} {
		if !strings.Contains(string(activity), want) {
			t.Errorf("the activity does not carry %q", want)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(project.dir, "app", "src", "main", "AndroidManifest.xml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"android.permission.USE_BIOMETRIC",
		"android.permission.FOREGROUND_SERVICE_MEDIA_PLAYBACK",
		"android.permission.WAKE_LOCK",
		"GoiMediaService",
		`android:foregroundServiceType="mediaPlayback"`,
		"GoiAlarmReceiver",
	} {
		if !strings.Contains(string(manifest), want) {
			t.Errorf("the manifest does not carry %q", want)
		}
	}
	service, err := os.ReadFile(filepath.Join(project.dir, "app", "src", "main", "java",
		"com", "example", "counter", "GoiMediaService.java"))
	if err != nil {
		t.Fatal(err)
	}
	edit, err := os.ReadFile(filepath.Join(project.dir, "app", "src", "main", "java",
		"org", "libsdl", "app", "GoiTextEdit.java"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"class GoiTextEdit extends SDLDummyEdit",
		"void setGoiAutofill(String json)",
		"public void onProvideAutofillStructure(ViewStructure structure, int flags)",
		"public void autofill(AutofillValue value)",
		`"emailAddress"`, `"password"`, `"smsOTP"`,
		"com.example.counter.MainActivity.goiAutofillAction(",
	} {
		if !strings.Contains(string(edit), want) {
			t.Errorf("the autofill edit does not carry %q", want)
		}
	}
	receiver, err := os.ReadFile(filepath.Join(project.dir, "app", "src", "main", "java",
		"com", "example", "counter", "GoiAlarmReceiver.java"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"class GoiAlarmReceiver extends BroadcastReceiver",
		"context.checkSelfPermission(\"android.permission.POST_NOTIFICATIONS\")",
		"R.drawable.ic_stat_goi",
		"manager.notify(id, builder.build());",
	} {
		if !strings.Contains(string(receiver), want) {
			t.Errorf("the alarm receiver does not carry %q", want)
		}
	}
	for _, want := range []string{
		"class GoiMediaService extends Service",
		"MainActivity.goiMediaState()",
		"MainActivity.goiMediaCommand(",
		"startForeground(1, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK)",
		`new MediaSession(this, "goi")`,
		"buildNotification(",
	} {
		if !strings.Contains(string(service), want) {
			t.Errorf("the media service does not carry %q", want)
		}
	}
	entry := androidEntrySource(cfg.ID, cfg, true)
	for _, want := range []string{
		"Java_com_example_counter_MainActivity_goiInsets",
		"Java_com_example_counter_MainActivity_goiBarIcons",
		"Java_com_example_counter_MainActivity_goiInputType",
		"Java_com_example_counter_MainActivity_goiShare",
		"Java_com_example_counter_MainActivity_goiNotification",
		"Java_com_example_counter_MainActivity_goiAnnouncement",
		"ui.TakeAnnouncement()",
		"Java_com_example_counter_MainActivity_goiA11yTree",
		"ui.AccessibilitySnapshot()",
		"Java_com_example_counter_MainActivity_goiA11yAction",
		"ui.PerformAccessibilityAction(",
		"Java_com_example_counter_MainActivity_goiReducedMotion",
		"ui.SetPlatformReducedMotion(",
		"Java_com_example_counter_MainActivity_goiSecureRequest",
		"ui.TakeSecureRequest()",
		"Java_com_example_counter_MainActivity_goiSecureResult",
		"ui.CompleteSecureRequest(",
		"Java_com_example_counter_MainActivity_goiMediaState",
		"ui.TakeMediaState()",
		"Java_com_example_counter_MainActivity_goiMediaCommand",
		"ui.SetMediaCommand(",
		"Java_com_example_counter_MainActivity_goiScheduledNotification",
		"ui.TakeScheduledNotification()",
		"Java_com_example_counter_MainActivity_goiAutofill",
		"ui.TextAutofill()",
		"Java_com_example_counter_MainActivity_goiPermissionRequest",
		"Java_com_example_counter_MainActivity_goiPermissionResult",
		"Java_com_example_counter_MainActivity_goiFileRequest",
		"Java_com_example_counter_MainActivity_goiFileResult",
		"Java_com_example_counter_MainActivity_goiFontScale",
		"Java_com_example_counter_MainActivity_goiWebviewCommand",
		"Java_com_example_counter_MainActivity_goiWebviewMessage",
		"ui.SetSystemInsets(",
		"ui.BarIconBits()",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the entry does not carry %q", want)
		}
	}
}
