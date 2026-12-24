//go:build !android && !ios && !js

package platform

func ShareSupported() bool { return false }
