package ui

import "strings"

// normalisePermission turns the short name goi.yaml writes into the manifest
// name Android's requestPermissions takes: "camera" becomes
// "android.permission.CAMERA", a dotted name is already one.
func normalisePermission(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, ".") {
		return name
	}
	return "android.permission." + strings.ToUpper(name)
}
