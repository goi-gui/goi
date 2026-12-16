package platform

// accessibilityAction is set by the ui package so a native screen reader's
// activation reaches the tree without platform importing ui.
//
//lint:ignore U1000 read by ios_exports.go when GOOS=ios
var accessibilityAction func(id int, action, text string) bool

// SetAccessibilityActionHook installs the callback that performs a screen
// reader action by semantic id.
func SetAccessibilityActionHook(fn func(id int, action, text string) bool) {
	accessibilityAction = fn
}
