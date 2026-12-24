//go:build !android && !ios && !js

package ui

// webviewOwnsTextInput is false on a desktop: the engine shares the window with
// SDL, so Go keeps SDL's text input on for the page's fields.
const webviewOwnsTextInput = false
