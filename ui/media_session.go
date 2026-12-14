package ui

import (
	"path"
	"strings"
	"time"

	"github.com/goi-gui/goi/internal/platform"
	"github.com/goi-gui/goi/internal/tree"
)

// mediaSessionAudio picks the player an OS media session shows: a playing
// audio wins over a paused one, otherwise the first session-enabled player.
func (a *App) mediaSessionAudio() (*tree.Audio, tree.Node) {
	if a == nil || a.win == nil || a.win.tree == nil {
		return nil, nil
	}
	var first *tree.Audio
	var firstNode tree.Node
	a.win.tree.Walk(func(n tree.Node) {
		audio, ok := n.(*tree.Audio)
		if !ok || !audio.Session.Get() {
			return
		}
		playing := audio.Playing && !audio.Paused
		if first == nil || (playing && !(first.Playing && !first.Paused)) {
			first, firstNode = audio, n
		}
	})
	return first, firstNode
}

// hasMediaSession reports whether the window publishes an audio player.
func (a *App) hasMediaSession() bool {
	audio, _ := a.mediaSessionAudio()
	return audio != nil
}

// syncMediaSession publishes the selected player to the OS media session and
// applies the transport commands from its lock screen and notification. The
// commands run on the UI goroutine, like every other media action.
func (a *App) syncMediaSession() {
	audio, node := a.mediaSessionAudio()
	if audio == nil {
		platform.SetMediaState(platform.MediaSessionState{Enabled: false})
		for {
			if _, _, ok := platform.TakeMediaCommand(); !ok {
				break
			}
		}
		return
	}
	// The service appears once the player was started, not merely because a
	// design names a session; a stopped player takes it away again.
	started := audio.Playing || audio.Paused || audio.Position > 0 || audio.Ended
	if !started {
		platform.SetMediaState(platform.MediaSessionState{Enabled: false})
		for {
			if _, _, ok := platform.TakeMediaCommand(); !ok {
				break
			}
		}
		return
	}
	for {
		action, position, ok := platform.TakeMediaCommand()
		if !ok {
			break
		}
		switch action {
		case "play":
			a.playMedia(node)
		case "pause":
			a.pauseMedia(node)
		case "stop":
			a.stopMedia(node)
		case "seek":
			a.seekMedia(node, time.Duration(position)*time.Millisecond)
		}
	}
	title := strings.TrimSpace(audio.Title.Get())
	if title == "" {
		title = mediaTitle(audio.Src.Get())
	}
	position, duration := audio.Position, audio.Duration
	if position < 0 {
		position = 0
	}
	if duration < 0 {
		duration = 0
	}
	platform.SetMediaState(platform.MediaSessionState{
		Enabled:  true,
		Playing:  audio.Playing && !audio.Paused,
		Position: position.Milliseconds(),
		Duration: duration.Milliseconds(),
		Title:    title,
		Artist:   strings.TrimSpace(audio.Artist.Get()),
	})
}

// mediaTitle is the file name a session shows when the design names no title.
func mediaTitle(src string) string {
	src = strings.TrimSpace(src)
	if src == "" {
		return "Audio"
	}
	if i := strings.IndexAny(src, "?#"); i >= 0 {
		src = src[:i]
	}
	name := path.Base(src)
	if ext := path.Ext(name); ext != "" {
		name = strings.TrimSuffix(name, ext)
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" {
		return "Audio"
	}
	return name
}
