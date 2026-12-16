//go:build ios

package platform

// platformStartup delivers a cold-start URL captured by the scene watcher
// before Go ran, so TakeOpenURL in Bind sees it.
func platformStartup() {
	iosRuntimeReady()
	if url := iosTakeLaunchURL(); url != "" {
		QueueIncoming(url, "")
	}
}
