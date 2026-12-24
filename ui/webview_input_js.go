//go:build js

package ui

// webviewOwnsTextInput is true in a browser: the iframe receives its own
// keyboard event when it has focus, so the canvas must not take it back.
const webviewOwnsTextInput = true
