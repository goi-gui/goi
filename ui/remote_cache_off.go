//go:build !all && !net

package ui

// ImageDiskCache has no effect in a build without network support.
func (a *App) ImageDiskCache(int) {}
