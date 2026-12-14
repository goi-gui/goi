package platform

// MediaSessionState is the lock-screen and notification view of the app's one
// audio player. The UI publishes it; the Android service polls the JSON form.
// Position and Duration are milliseconds.
type MediaSessionState struct {
	Enabled  bool   `json:"enabled"`
	Playing  bool   `json:"playing"`
	Position int64  `json:"position"`
	Duration int64  `json:"duration"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
}
