//go:build (all || net) && !js

package ui

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

// defaultRemoteCacheBytes caps the compressed bytes kept on disk for remote
// images, map tiles and subtitles. The OS cache directory may be purged at any
// time; the cap is only what keeps a long gallery from filling the disk.
const defaultRemoteCacheBytes = 128 << 20

// defaultRemoteCacheTTL is how long a downloaded response without
// Cache-Control/Expires stays fresh.
const defaultRemoteCacheTTL = 24 * time.Hour

// Automatic disk-cache maintenance: orphan temp files older than this are
// removed, and an entry whose expiry passed longer than staleKeep ago is
// deleted. Entries are kept for a while after expiry so a revalidation or an
// offline fallback can still use them.
const (
	remoteCacheTempMaxAge    = time.Hour
	remoteCacheStaleKeep     = 7 * 24 * time.Hour
	remoteCacheMaintainEvery = time.Hour
)

const remoteCacheVersion = 1

// remoteCacheMeta travels in the first line of a cache file before the body.
// The URL itself is never stored: the filename is its SHA-256 hash, so query
// tokens do not show up in a directory listing.
type remoteCacheMeta struct {
	V            int    `json:"v"`
	Expires      int64  `json:"expires"` // unix nanoseconds
	TTL          int64  `json:"ttl"`     // nanoseconds, reused after a 304
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Size         int    `json:"size"`
}

type remoteCacheEntry struct {
	body  []byte
	meta  remoteCacheMeta
	fresh bool
}

// remoteCacheRoot is a variable so tests can point the cache at a temp dir.
var remoteCacheRoot = platform.AppCacheDir

type remoteDiskCache struct {
	mu           sync.Mutex
	root         string
	bytes        int64
	maxBytes     int64 // 0 means default, negative disables the cache
	lastMaintain time.Time
}

var remoteCache remoteDiskCache

func (c *remoteDiskCache) setMaxBytes(n int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n == 0 {
		n = defaultRemoteCacheBytes
	}
	c.maxBytes = n
	c.lastMaintain = time.Time{}
	if c.root != "" && n > 0 && c.bytes > n {
		c.pruneLocked()
	}
}

func (c *remoteDiskCache) limitLocked() int64 {
	if c.maxBytes == 0 {
		return defaultRemoteCacheBytes
	}
	if c.maxBytes < 0 {
		return 0
	}
	return c.maxBytes
}

func remoteCacheKey(src string) string {
	sum := sha256.Sum256([]byte(src))
	return hex.EncodeToString(sum[:])
}

func cacheRoot() (string, error) {
	base, err := remoteCacheRoot()
	if err != nil || base == "" {
		return "", err
	}
	return filepath.Join(base, "remote"), nil
}

// ensureLocked prepares the directory, runs the startup/periodic maintenance
// (orphan temp files, entries long past expiry, size cap) and keeps the tracked
// size in step when the root changes.
func (c *remoteDiskCache) ensureLocked(root string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	now := time.Now()
	if c.root != root {
		c.root = root
		c.bytes = 0
		c.lastMaintain = time.Time{}
	}
	if c.lastMaintain.IsZero() || now.Sub(c.lastMaintain) >= remoteCacheMaintainEvery {
		c.maintainLocked(now)
	}
	if limit := c.limitLocked(); limit > 0 && c.bytes > limit {
		c.pruneLocked()
	}
	return nil
}

// maintainLocked removes leftovers a previous crash or kill left behind and
// entries no validator or offline fallback can use anymore. It runs once per
// cache root and then at most once an hour while the app keeps fetching.
func (c *remoteDiskCache) maintainLocked(now time.Time) {
	c.lastMaintain = now
	if c.limitLocked() == 0 || c.root == "" {
		return
	}
	entries, err := os.ReadDir(c.root)
	if err != nil {
		return
	}
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		path := filepath.Join(c.root, e.Name())
		if strings.HasPrefix(e.Name(), ".tmp-") {
			if now.Sub(info.ModTime()) > remoteCacheTempMaxAge {
				_ = os.Remove(path)
			}
			continue
		}
		meta, err := readRemoteCacheHeader(path)
		if err != nil || now.UnixNano() > meta.Expires+int64(remoteCacheStaleKeep) {
			_ = os.Remove(path)
			continue
		}
		total += info.Size()
	}
	c.bytes = total
}

// readRemoteCacheHeader reads and validates just the metadata line of a cache
// file, so maintenance never reads image bodies.
func readRemoteCacheHeader(path string) (remoteCacheMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return remoteCacheMeta{}, err
	}
	defer f.Close()
	r := bufio.NewReader(io.LimitReader(f, 16<<10))
	line, err := r.ReadBytes('\n')
	if err != nil || len(line) < 2 {
		return remoteCacheMeta{}, errors.New("remote cache: missing header")
	}
	var meta remoteCacheMeta
	if err := json.Unmarshal(line[:len(line)-1], &meta); err != nil {
		return remoteCacheMeta{}, err
	}
	if meta.V != remoteCacheVersion || meta.Size < 0 || meta.Size > maxRemoteImageBytes {
		return remoteCacheMeta{}, errors.New("remote cache: corrupt header")
	}
	return meta, nil
}

// get returns a cached response. The caller decides whether a fresh body is
// enough or stale validators should revalidate it.
func (c *remoteDiskCache) get(src string) (remoteCacheEntry, bool) {
	root, err := cacheRoot()
	if err != nil {
		return remoteCacheEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limitLocked() == 0 {
		return remoteCacheEntry{}, false
	}
	if err := c.ensureLocked(root); err != nil {
		return remoteCacheEntry{}, false
	}
	path := filepath.Join(root, remoteCacheKey(src))
	data, err := os.ReadFile(path)
	if err != nil {
		return remoteCacheEntry{}, false
	}
	nl := bytes.IndexByte(data, '\n')
	if nl <= 0 {
		c.removePathLocked(path)
		return remoteCacheEntry{}, false
	}
	var meta remoteCacheMeta
	if err := json.Unmarshal(data[:nl], &meta); err != nil {
		c.removePathLocked(path)
		return remoteCacheEntry{}, false
	}
	body := data[nl+1:]
	if meta.V != remoteCacheVersion || meta.Size != len(body) || len(body) > maxRemoteImageBytes {
		c.removePathLocked(path)
		return remoteCacheEntry{}, false
	}
	now := time.Now()
	// Touch on use so pruning keeps what was read recently.
	_ = os.Chtimes(path, now, now)
	return remoteCacheEntry{
		body:  body,
		meta:  meta,
		fresh: now.UnixNano() < meta.Expires,
	}, true
}

// put writes one response atomically: a temp file in the cache directory is
// renamed into place, so a crash or two goroutines never leave half a body.
func (c *remoteDiskCache) put(src string, body []byte, ttl time.Duration, etag, lastModified string) {
	if len(body) > maxRemoteImageBytes {
		return
	}
	root, err := cacheRoot()
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limitLocked() == 0 {
		return
	}
	if err := c.ensureLocked(root); err != nil {
		return
	}
	now := time.Now()
	meta := remoteCacheMeta{
		V:            remoteCacheVersion,
		Expires:      now.Add(ttl).UnixNano(),
		TTL:          int64(ttl),
		ETag:         etag,
		LastModified: lastModified,
		Size:         len(body),
	}
	head, err := json.Marshal(meta)
	if err != nil {
		return
	}
	content := make([]byte, 0, len(head)+1+len(body))
	content = append(content, head...)
	content = append(content, '\n')
	content = append(content, body...)

	path := filepath.Join(root, remoteCacheKey(src))
	var oldSize int64
	if info, err := os.Stat(path); err == nil {
		oldSize = info.Size()
	}
	f, err := os.CreateTemp(root, ".tmp-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if _, err = f.Write(content); err != nil {
		_ = f.Close()
		return
	}
	if err = f.Close(); err != nil {
		return
	}
	if err = os.Chmod(tmp, 0o600); err != nil {
		return
	}
	if err = os.Rename(tmp, path); err != nil {
		// Windows can refuse replacing an existing file; remove and retry once.
		_ = os.Remove(path)
		if err = os.Rename(tmp, path); err != nil {
			return
		}
	}
	ok = true
	if info, err := os.Stat(path); err == nil {
		c.bytes += info.Size() - oldSize
	}
	if limit := c.limitLocked(); limit > 0 && c.bytes > limit {
		c.pruneLocked()
	}
}

func (c *remoteDiskCache) remove(src string) {
	root, err := cacheRoot()
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removePathLocked(filepath.Join(root, remoteCacheKey(src)))
}

func (c *remoteDiskCache) removePathLocked(path string) {
	if info, err := os.Stat(path); err == nil {
		c.bytes -= info.Size()
		if c.bytes < 0 {
			c.bytes = 0
		}
	}
	_ = os.Remove(path)
}

// pruneLocked scans the directory for the real sizes (another process may have
// written too) and drops the least recently used entries until under 90% of the
// cap.
func (c *remoteDiskCache) pruneLocked() {
	limit := c.limitLocked()
	if limit <= 0 || c.root == "" {
		return
	}
	type item struct {
		path  string
		size  int64
		mtime time.Time
	}
	var items []item
	var total int64
	_ = filepath.WalkDir(c.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".tmp-") {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		total += info.Size()
		items = append(items, item{path: path, size: info.Size(), mtime: info.ModTime()})
		return nil
	})
	target := limit * 9 / 10
	sort.Slice(items, func(i, j int) bool { return items[i].mtime.Before(items[j].mtime) })
	for _, it := range items {
		if total <= target {
			break
		}
		if err := os.Remove(it.path); err == nil {
			total -= it.size
		}
	}
	c.bytes = total
}

// remoteCachePolicy reads the freshness a response asks for. It returns store
// false for no-store or Vary: *.
func remoteCachePolicy(h http.Header, fallback time.Duration) (ttl time.Duration, store bool) {
	if strings.TrimSpace(h.Get("Vary")) == "*" {
		return 0, false
	}
	ttl = fallback
	hasFreshness := false
	noCache := false
	cc := strings.ToLower(h.Get("Cache-Control"))
	for _, part := range strings.Split(cc, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "no-store":
			return 0, false
		case part == "no-cache":
			noCache = true
		case strings.HasPrefix(part, "max-age="):
			n, err := strconv.Atoi(strings.TrimPrefix(part, "max-age="))
			if err == nil {
				if n < 0 {
					n = 0
				}
				ttl, hasFreshness = time.Duration(n)*time.Second, true
			}
		}
	}
	if noCache {
		ttl, hasFreshness = 0, true
	}
	if !hasFreshness {
		if exp := h.Get("Expires"); exp != "" {
			if t, err := http.ParseTime(exp); err == nil {
				ttl = time.Until(t)
				if ttl < 0 {
					ttl = 0
				}
				hasFreshness = true
			}
		}
	}
	if !hasFreshness {
		ttl = fallback
	}
	return ttl, true
}
