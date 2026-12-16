//go:build !android && !ios

package platform

// SetMediaState is a no-op on a platform without a system media session.
func SetMediaState(state MediaSessionState) {}

// TakeMediaState is empty on a platform without a system media session.
func TakeMediaState() string { return "" }

// SetMediaCommand drops transport commands on a platform without a session.
func SetMediaCommand(action string, position int64) {}

// TakeMediaCommand reports that this platform has no session.
func TakeMediaCommand() (string, int64, bool) { return "", 0, false }
