//go:build !js && !wasip1

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAndroidBackgroundTaskService(t *testing.T) {
	dir := t.TempDir()
	cfg := config{Name: "Tasks", ID: "com.example.tasks", Assets: "assets", Entrypoint: "."}
	project, err := ensureAndroidProject(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(project.dir, "app", "src", "main")
	manifestPath := filepath.Join(main, "AndroidManifest.xml")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	for _, want := range []string{
		`android:name="android.permission.FOREGROUND_SERVICE_DATA_SYNC"`,
		`android:name=".GoiTaskService"`,
		`android:foregroundServiceType="dataSync"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("manifest is missing %s:\n%s", want, text)
		}
	}
	servicePath := filepath.Join(main, "java", "com", "example", "tasks", "GoiTaskService.java")
	source, err := os.ReadFile(servicePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		androidGeneratedMark,
		"package com.example.tasks;",
		"public class GoiTaskService extends Service",
		"FOREGROUND_SERVICE_TYPE_DATA_SYNC",
		"MainActivity.goiTaskState()",
		"stopForeground(STOP_FOREGROUND_REMOVE)",
	} {
		if !strings.Contains(string(source), want) {
			t.Errorf("GoiTaskService.java is missing %s", want)
		}
	}

	// An older generated project without the service or permission picks both up
	// on the next run, while its hand-added parts stay.
	edited := strings.Replace(text, `    <uses-permission android:name="android.permission.FOREGROUND_SERVICE_DATA_SYNC" />`+"\n", "", 1)
	const taskServiceBlock = `        <service
            android:name=".GoiTaskService"
            android:exported="false"
            android:foregroundServiceType="dataSync" />
`
	if !strings.Contains(edited, taskServiceBlock) {
		t.Fatal("task service block not found")
	}
	edited = strings.Replace(edited, taskServiceBlock, "", 1)
	edited = strings.Replace(edited, "</application>", `        <meta-data android:name="kept" android:value="yes" />`+"\n    </application>", 1)
	if err := os.WriteFile(manifestPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(servicePath); err != nil {
		t.Fatal(err)
	}
	if err := ensureAndroidResources(dir, cfg, project); err != nil {
		t.Fatal(err)
	}
	manifest, err = os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	text = string(manifest)
	for _, want := range []string{
		`android:name="android.permission.FOREGROUND_SERVICE_DATA_SYNC"`,
		`android:name=".GoiTaskService"`,
		`android:name="kept"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("upgraded manifest is missing %s:\n%s", want, text)
		}
	}
	if _, err := os.Stat(servicePath); err != nil {
		t.Errorf("task service was not regenerated: %v", err)
	}
}
