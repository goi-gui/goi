//go:build js || (!all && !net)

package ui

func isolateTestCache() func() { return func() {} }
