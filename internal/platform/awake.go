package platform

import "sync/atomic"

// awake is what an app asked for with ui.SetAwake: the screen stays on while
// the window is in front. A desktop applies it to SDL's screen saver at once;
// the Android activity reads it through AwakeBits and keeps its own flag.
var awake atomic.Bool

// SetAwake keeps the screen from sleeping, or lets it sleep again.
func SetAwake(on bool) {
	awake.Store(on)
	applyAwake(on)
}

// AwakeBits reports the request to the Android activity: 1 keeps the screen on,
// 0 lets the system turn it off.
func AwakeBits() int {
	if awake.Load() {
		return 1
	}
	return 0
}
