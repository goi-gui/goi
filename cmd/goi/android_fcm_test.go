//go:build !js && !wasip1

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeDummyGoogleServices(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "google-services.json")
	body := `{
  "project_info": {
    "project_number": "123456789012",
    "project_id": "goi-test",
    "storage_bucket": "goi-test.appspot.com"
  },
  "client": [
    {
      "client_info": {
        "mobilesdk_app_id": "1:123456789012:android:abcdef123456",
        "android_client_info": { "package_name": "com.example.pushapp" }
      },
      "oauth_client": [],
      "api_key": [{ "current_key": "AIzaSyDUMMYKEYFORBUILDONLY" }],
      "services": { "appinvite_service": { "other_platform_oauth_client": [] } }
    }
  ],
  "configuration_version": "1"
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAndroidFCMGeneration(t *testing.T) {
	dir := t.TempDir()
	writeDummyGoogleServices(t, dir)
	base := config{Name: "Push", ID: "com.example.pushapp", Assets: "assets", Entrypoint: "."}
	cfg := base
	cfg.Android.GoogleServices = "google-services.json"

	if err := validateAndroidPush(config{Android: android{Push: "apns"}}); err == nil {
		t.Error("unsupported push provider was accepted")
	}
	if err := validateAndroidPush(config{Android: android{Push: "fcm"}}); err == nil {
		t.Error("push: fcm without googleServices was accepted")
	}

	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := ensureAndroidResources(dir, cfg, project); err != nil {
			t.Fatal(err)
		}
	}
	mainDir := filepath.Join(project.dir, "app", "src", "main")
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	manifest := read(filepath.Join(mainDir, "AndroidManifest.xml"))
	for _, want := range []string{androidPushStart, `.GoiFirebaseMessagingService`, `com.google.firebase.MESSAGING_EVENT`, `goi_push`} {
		if !strings.Contains(manifest, want) {
			t.Errorf("manifest missing %q:\n%s", want, manifest)
		}
	}
	if n := strings.Count(manifest, androidPushStart); n != 1 {
		t.Errorf("push manifest block appears %d times", n)
	}
	service := read(filepath.Join(mainDir, "java", "com", "example", "pushapp", "GoiFirebaseMessagingService.java"))
	for _, want := range []string{
		androidGeneratedMark,
		"package com.example.pushapp;",
		"extends FirebaseMessagingService",
		"requestToken(Context context)",
		"onNewToken",
		"onMessageReceived",
		"getData()",
		"goi_push_route",
		"MainActivity.goiPushMessage",
	} {
		if !strings.Contains(service, want) {
			t.Errorf("service missing %q", want)
		}
	}
	if got := read(filepath.Join(project.dir, "app", "google-services.json")); !strings.Contains(got, "com.example.pushapp") {
		t.Errorf("google-services.json was not copied: %q", got)
	}
	rootGradle := read(filepath.Join(project.dir, "build.gradle"))
	if !strings.Contains(rootGradle, "com.google.gms.google-services") {
		t.Errorf("root build.gradle lacks google-services plugin:\n%s", rootGradle)
	}
	appGradle := read(filepath.Join(project.dir, "app", "build.gradle"))
	for _, want := range []string{"id 'com.google.gms.google-services'", "com.google.firebase:firebase-messaging:" + androidFirebaseMsg} {
		if !strings.Contains(appGradle, want) {
			t.Errorf("app/build.gradle lacks %q:\n%s", want, appGradle)
		}
	}
	activity := read(filepath.Join(mainDir, "java", "com", "example", "pushapp", "MainActivity.java"))
	for _, want := range []string{"GoiFirebaseMessagingService.requestToken(MainActivity.this);", "goiPushEnabled()", "goiPushClick", "goi_push_route"} {
		if !strings.Contains(activity, want) {
			t.Errorf("MainActivity lacks %q", want)
		}
	}
	entry := androidEntrySource(cfg.ID, cfg, true)
	for _, want := range []string{"ui.EnableNativePush()", "goiPushEnabled", "goiPushToken", "goiPushMessage", "goiPushClick", "ui.QueueNativePush"} {
		if !strings.Contains(entry, want) {
			t.Errorf("generated entry lacks %q", want)
		}
	}

	// Disabling removes the generated service, copied JSON and manifest block,
	// and refreshes Gradle/MainActivity without FCM references.
	if err := ensureAndroidResources(dir, base, project); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(mainDir, "java", "com", "example", "pushapp", "GoiFirebaseMessagingService.java")); !os.IsNotExist(err) {
		t.Errorf("FCM service file was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project.dir, "app", "google-services.json")); !os.IsNotExist(err) {
		t.Errorf("google-services.json copy was not removed: %v", err)
	}
	manifest = read(filepath.Join(mainDir, "AndroidManifest.xml"))
	if strings.Contains(manifest, "GoiFirebaseMessagingService") || strings.Contains(manifest, androidPushStart) {
		t.Errorf("manifest kept FCM entries:\n%s", manifest)
	}
	if root := read(filepath.Join(project.dir, "build.gradle")); strings.Contains(root, "google-services") {
		t.Errorf("root build.gradle kept google-services:\n%s", root)
	}
	if app := read(filepath.Join(project.dir, "app", "build.gradle")); strings.Contains(app, "firebase") || strings.Contains(app, "google-services") {
		t.Errorf("app/build.gradle kept FCM:\n%s", app)
	}
	activity = read(filepath.Join(mainDir, "java", "com", "example", "pushapp", "MainActivity.java"))
	if strings.Contains(activity, "GoiFirebaseMessagingService") {
		t.Errorf("MainActivity kept FCM token call")
	}
	if strings.Contains(androidEntrySource(base.ID, base, true), "ui.EnableNativePush()") {
		t.Error("non-FCM entry enabled native push")
	}
}

func TestAndroidFCMNeedsGoogleServicesFile(t *testing.T) {
	dir := t.TempDir()
	cfg := config{Name: "Push", ID: "com.example.pushapp", Assets: "assets", Entrypoint: ".", Android: android{GoogleServices: "missing.json"}}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureAndroidResources(dir, cfg, project); err == nil || !strings.Contains(err.Error(), "missing.json") {
		t.Fatalf("missing google-services error = %v", err)
	}
}
