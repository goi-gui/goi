//go:build ios

package platform

import "sync"

var (
	iosMediaMu   sync.Mutex
	iosMediaCmds []iOSMediaCommand
	iosMediaLast MediaSessionState
)

// iOSMediaCommand is one transport action delivered by the lock screen or
// control centre.
type iOSMediaCommand struct {
	Action   string
	Position int64
}

// SetMediaState publishes the playing item to MPNowPlayingInfoCenter and
// registers the remote command handlers.
func SetMediaState(state MediaSessionState) {
	iosMediaMu.Lock()
	iosMediaLast = state
	iosMediaMu.Unlock()
	iosMediaSet(state.Enabled, state.Playing, state.Position, state.Duration, state.Title, state.Artist)
}

// TakeMediaState returns the last published title (kept for parity with
// Android's poll entry).
func TakeMediaState() string {
	iosMediaMu.Lock()
	defer iosMediaMu.Unlock()
	return iosMediaLast.Title
}

// SetMediaCommand queues a transport command for TakeMediaCommand.
func SetMediaCommand(action string, position int64) {
	iosMediaMu.Lock()
	iosMediaCmds = append(iosMediaCmds, iOSMediaCommand{Action: action, Position: position})
	iosMediaMu.Unlock()
	PostEmptyEvent()
}

// TakeMediaCommand pops the next remote command.
func TakeMediaCommand() (string, int64, bool) {
	iosMediaMu.Lock()
	defer iosMediaMu.Unlock()
	if len(iosMediaCmds) == 0 {
		return "", 0, false
	}
	c := iosMediaCmds[0]
	iosMediaCmds = iosMediaCmds[1:]
	return c.Action, c.Position, true
}
