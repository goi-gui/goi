//go:build android

package platform

import (
	"encoding/json"
	"sync"
)

var (
	mediaMu   sync.Mutex
	mediaJSON string
	mediaCmd  []mediaCommand
)

type mediaCommand struct {
	action   string
	position int64
}

// SetMediaState publishes the media session state for the Android service. An
// unchanged state is not rewritten, so an idle player does not wake anything.
func SetMediaState(state MediaSessionState) {
	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	next := string(data)
	mediaMu.Lock()
	if mediaJSON == next {
		mediaMu.Unlock()
		return
	}
	mediaJSON = next
	mediaMu.Unlock()
}

// TakeMediaState returns the state JSON for the service, or "" when none was
// published yet.
func TakeMediaState() string {
	mediaMu.Lock()
	defer mediaMu.Unlock()
	return mediaJSON
}

// SetMediaCommand queues a transport command from the notification, the lock
// screen or a headset button. It wakes the frame loop so a paused app applies
// it even without a surface.
func SetMediaCommand(action string, position int64) {
	if action == "" {
		return
	}
	mediaMu.Lock()
	if len(mediaCmd) >= 16 {
		mediaCmd = mediaCmd[1:]
	}
	mediaCmd = append(mediaCmd, mediaCommand{action: action, position: position})
	mediaMu.Unlock()
	PostEmptyEvent()
}

// TakeMediaCommand pops the oldest transport command.
func TakeMediaCommand() (string, int64, bool) {
	mediaMu.Lock()
	defer mediaMu.Unlock()
	if len(mediaCmd) == 0 {
		return "", 0, false
	}
	cmd := mediaCmd[0]
	mediaCmd = mediaCmd[1:]
	return cmd.action, cmd.position, true
}
