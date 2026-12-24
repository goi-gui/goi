//go:build (all || net) && js

package ui

import (
	"net/http"
	"time"
)

// A browser has no filesystem to keep a disk cache in; the browser's HTTP
// cache already serves repeat fetches, so these stubs keep the remote path
// compiling and make the disk cache a no-op.

const (
	defaultRemoteCacheBytes = 128 << 20
	defaultRemoteCacheTTL   = 24 * time.Hour
)

type remoteCacheMeta struct {
	V            int    `json:"v"`
	Expires      int64  `json:"expires"`
	TTL          int64  `json:"ttl"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Size         int    `json:"size"`
}

type remoteCacheEntry struct {
	body  []byte
	meta  remoteCacheMeta
	fresh bool
}

type remoteDiskCache struct{}

var remoteCache remoteDiskCache

func (c *remoteDiskCache) setMaxBytes(int64)                                 {}
func (c *remoteDiskCache) get(string) (remoteCacheEntry, bool)               { return remoteCacheEntry{}, false }
func (c *remoteDiskCache) put(string, []byte, time.Duration, string, string) {}
func (c *remoteDiskCache) remove(string)                                     {}

// There is no disk cache in a browser, so responses go through the browser's
// own HTTP cache.
func remoteCachePolicy(http.Header, time.Duration) (time.Duration, bool) { return 0, false }
