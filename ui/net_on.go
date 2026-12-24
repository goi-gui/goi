//go:build all || net

package ui

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/goi-gui/goi/internal/img"
)

// maxRemoteImageBytes caps one download. A design may point at anything, and an
// image that decodes to a 20k by 20k bitmap would take the process down.
const maxRemoteImageBytes = 32 << 20

// remoteImageClient is shared by every window: it pools connections, and the
// timeout keeps a hanging host from leaving a placeholder pulsing forever.
var remoteImageClient = &http.Client{Timeout: 20 * time.Second}

// fetchRemoteImage downloads and decodes one URL. Decoding happens here, off the
// UI goroutine: a large JPEG takes long enough to drop a frame.
func fetchRemoteImage(src string) (*img.Data, *img.Anim, error) {
	b, err := fetchRemote(src)
	if err != nil {
		return nil, nil, err
	}
	d, anim, err := img.DecodeAnimated(b)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", src, err)
	}
	if anim == nil {
		d = capDecoded(d)
	}
	return d, anim, nil
}

// fetchRemote downloads one URL and returns its bytes. Image decodes them here
// too; SVG keeps them until the UI goroutine can parse and rasterize. The
// response is kept in the app's disk cache, so a page that comes back after its
// in-memory bitmap was dropped does not fetch it again.
func fetchRemote(src string) ([]byte, error) {
	var cached remoteCacheEntry
	haveCache := false
	if e, ok := remoteCache.get(src); ok {
		if e.fresh {
			return e.body, nil
		}
		cached, haveCache = e, true
	}
	req, err := http.NewRequest(http.MethodGet, src, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", src, err)
	}
	req.Header.Set("Accept", "image/*")
	// A tile service can refuse an anonymous client: OpenStreetMap's policy
	// asks for an identifying agent, and it is what turns a 403 into tiles. A
	// browser drops this header and sends its own, which is what its policy
	// expects anyway.
	req.Header.Set("User-Agent", "goi (+https://github.com/goi-gui/goi)")
	if haveCache {
		if cached.meta.ETag != "" {
			req.Header.Set("If-None-Match", cached.meta.ETag)
		}
		if cached.meta.LastModified != "" {
			req.Header.Set("If-Modified-Since", cached.meta.LastModified)
		}
	}
	resp, err := remoteImageClient.Do(req)
	if err != nil {
		if haveCache {
			return cached.body, nil
		}
		return nil, fmt.Errorf("%s: %w", src, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && haveCache {
		fallback := defaultRemoteCacheTTL
		if cached.meta.TTL >= 0 {
			fallback = time.Duration(cached.meta.TTL)
		}
		ttl, store := remoteCachePolicy(resp.Header, fallback)
		if store {
			etag := resp.Header.Get("ETag")
			if etag == "" {
				etag = cached.meta.ETag
			}
			lastMod := resp.Header.Get("Last-Modified")
			if lastMod == "" {
				lastMod = cached.meta.LastModified
			}
			remoteCache.put(src, cached.body, ttl, etag, lastMod)
		} else {
			remoteCache.remove(src)
		}
		return cached.body, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", src, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteImageBytes+1))
	if err != nil {
		if haveCache {
			return cached.body, nil
		}
		return nil, fmt.Errorf("%s: %w", src, err)
	}
	if len(b) > maxRemoteImageBytes {
		return nil, fmt.Errorf("%s: larger than %d bytes", src, maxRemoteImageBytes)
	}
	ttl, store := remoteCachePolicy(resp.Header, defaultRemoteCacheTTL)
	if store {
		remoteCache.put(src, b, ttl, resp.Header.Get("ETag"), resp.Header.Get("Last-Modified"))
	} else {
		remoteCache.remove(src)
	}
	return b, nil
}
