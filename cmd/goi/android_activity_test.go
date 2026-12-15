package main

import (
	"strings"
	"testing"
)

func TestActivityWidgetSyncOnlyWhenEnabled(t *testing.T) {
	without := androidActivitySourceFor("com.example.camera", false, false)
	if strings.Contains(without, "GoiWidgetProvider") {
		t.Fatal("widget-disabled activity references GoiWidgetProvider")
	}
	with := androidActivitySourceFor("com.example.camera", false, true)
	if !strings.Contains(with, "GoiWidgetProvider.applyUpdate") {
		t.Fatal("widget-enabled activity does not drain live widget updates")
	}
}
