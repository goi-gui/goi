//go:build !js && !android

package platform

func androidExtraSensorsPossible() bool { return false }
