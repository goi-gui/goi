//go:build !js

package ui

import "github.com/goi-gui/goi/internal/media"

func mediaAvailable() bool { return media.Available() }
