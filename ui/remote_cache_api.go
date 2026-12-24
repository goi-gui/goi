//go:build all || net

package ui

// ImageDiskCache sets how many compressed remote bytes are kept on disk; 0
// keeps the default (128 MB) and a negative value disables the disk cache.
// Responses honour Cache-Control/Expires, conditional requests and a fallback
// to the last copy when the network is unavailable.
func (a *App) ImageDiskCache(bytes int) {
	remoteCache.setMaxBytes(int64(bytes))
}
