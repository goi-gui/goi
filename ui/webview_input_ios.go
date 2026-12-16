package ui

// webviewOwnsTextInput is true on iOS: WKWebView is its own editable surface
// and shows the keyboard for its form fields, so the engine must not start
// SDL's text input on top of it.
const webviewOwnsTextInput = true
