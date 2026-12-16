//go:build !android && !ios

package platform

func ShareSupported() bool { return false }
