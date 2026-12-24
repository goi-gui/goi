//go:build (all || net) && !js

package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeCacheFixture writes one raw cache file the way put does, without going
// through the cache so tests can set an old expiry or a corrupt header.
func writeCacheFixture(t *testing.T, root, url string, meta remoteCacheMeta, body string) string {
	t.Helper()
	cacheDir := filepath.Join(root, "remote")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta.V = remoteCacheVersion
	meta.Size = len(body)
	head, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cacheDir, remoteCacheKey(url))
	if err := os.WriteFile(path, append(append(head, '\n'), body...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func tempRemoteCache(t *testing.T) string {
	t.Helper()
	oldRoot := remoteCacheRoot
	dir := t.TempDir()
	remoteCacheRoot = func() (string, error) { return dir, nil }
	t.Cleanup(func() { remoteCacheRoot = oldRoot })
	return dir
}

// TestRemoteDiskCacheServesSecondFetchWithoutNetwork: a repeat visit reads the
// stored bytes from disk instead of hitting the server again.
func TestRemoteDiskCacheServesSecondFetchWithoutNetwork(t *testing.T) {
	dir := tempRemoteCache(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Cache-Control", "max-age=60")
		w.Write([]byte("image-bytes"))
	}))
	defer srv.Close()

	first, err := fetchRemote(srv.URL + "/a.png")
	if err != nil {
		t.Fatal(err)
	}
	second, err := fetchRemote(srv.URL + "/a.png")
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != "image-bytes" || string(second) != "image-bytes" {
		t.Fatalf("bodies = %q and %q", first, second)
	}
	if hits != 1 {
		t.Fatalf("server hits = %d, want 1", hits)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "remote"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache dir entries = %v, err = %v", entries, err)
	}
	if entries[0].Name() == "a.png" || entries[0].Name() == srv.URL+"/a.png" {
		t.Fatalf("cache filename leaked the URL: %q", entries[0].Name())
	}
}

// TestRemoteDiskCacheRevalidatesWithETag: an expired entry sends a conditional
// request, and a 304 reuses the stored body and refreshes its freshness.
func TestRemoteDiskCacheRevalidatesWithETag(t *testing.T) {
	tempRemoteCache(t)
	hits, notModified := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("If-None-Match") == `"v1"` {
			notModified++
			w.Header().Set("Cache-Control", "max-age=60")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Cache-Control", "max-age=0")
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte("etag-body"))
	}))
	defer srv.Close()

	for i := 0; i < 3; i++ {
		body, err := fetchRemote(srv.URL + "/e.png")
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "etag-body" {
			t.Fatalf("pass %d body = %q", i, body)
		}
	}
	if hits != 2 || notModified != 1 {
		t.Fatalf("hits = %d, 304s = %d, want 2 and 1", hits, notModified)
	}
}

// TestRemoteDiskCacheFallsBackWhenOffline: after the server goes away an expired
// entry is still usable instead of failing the image.
func TestRemoteDiskCacheFallsBackWhenOffline(t *testing.T) {
	tempRemoteCache(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=0")
		w.Write([]byte("offline-body"))
	}))
	url := srv.URL + "/offline.png"
	if _, err := fetchRemote(url); err != nil {
		t.Fatal(err)
	}
	srv.Close()

	got, err := fetchRemote(url)
	if err != nil {
		t.Fatalf("offline fetch failed: %v", err)
	}
	if string(got) != "offline-body" {
		t.Fatalf("body = %q", got)
	}
}

// TestRemoteDiskCacheHonorsNoStore keeps private or forbidden responses off the
// disk.
func TestRemoteDiskCacheHonorsNoStore(t *testing.T) {
	dir := tempRemoteCache(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte("private"))
	}))
	defer srv.Close()

	for i := 0; i < 2; i++ {
		if _, err := fetchRemote(srv.URL + "/p.png"); err != nil {
			t.Fatal(err)
		}
	}
	if hits != 2 {
		t.Fatalf("server hits = %d, want 2", hits)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "remote"))
	if len(entries) != 0 {
		t.Fatalf("no-store response wrote %d cache files", len(entries))
	}
}

// TestRemoteDiskCacheRejectsCorruptEntry: a torn or garbage file is dropped
// and the next fetch starts cleanly.
func TestRemoteDiskCacheRejectsCorruptEntry(t *testing.T) {
	dir := tempRemoteCache(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Cache-Control", "max-age=60")
		w.Write([]byte("fresh"))
	}))
	defer srv.Close()
	url := srv.URL + "/corrupt.png"
	cacheDir := filepath.Join(dir, "remote")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, remoteCacheKey(url)), []byte("not json\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := fetchRemote(url)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "fresh" {
		t.Fatalf("body = %q, want fresh", got)
	}
	if _, err := fetchRemote(url); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("hits = %d, want 1 after the repaired entry is cached", hits)
	}
}

// TestRemoteDiskCacheMaintainsOnStartup: the first cache use in a run clears
// orphan temp files and entries long past expiry, while keeping recent stale
// entries for revalidation and offline fallback.
func TestRemoteDiskCacheMaintainsOnStartup(t *testing.T) {
	root := tempRemoteCache(t)
	cacheDir := filepath.Join(root, "remote")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	oldTmp := filepath.Join(cacheDir, ".tmp-old")
	recentTmp := filepath.Join(cacheDir, ".tmp-recent")
	if err := os.WriteFile(oldTmp, []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recentTmp, []byte("active"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-remoteCacheTempMaxAge - time.Minute)
	_ = os.Chtimes(oldTmp, old, old)

	deadURL := "https://example.invalid/dead.png"
	deadPath := writeCacheFixture(t, root, deadURL, remoteCacheMeta{
		Expires: now.Add(-remoteCacheStaleKeep - time.Hour).UnixNano(),
		TTL:     int64(time.Hour),
	}, "dead")
	recentURL := "https://example.invalid/recent.png"
	writeCacheFixture(t, root, recentURL, remoteCacheMeta{
		Expires: now.Add(-time.Hour).UnixNano(),
		TTL:     int64(time.Hour),
	}, "recent")
	freshURL := "https://example.invalid/fresh.png"
	writeCacheFixture(t, root, freshURL, remoteCacheMeta{
		Expires: now.Add(time.Hour).UnixNano(),
		TTL:     int64(time.Hour),
	}, "fresh")

	// Any read runs the once-per-run maintenance before reading the entry.
	entry, ok := remoteCache.get(freshURL)
	if !ok || entry.body == nil || string(entry.body) != "fresh" || !entry.fresh {
		t.Fatalf("fresh entry = %+v, ok = %v", entry, ok)
	}
	if _, err := os.Stat(oldTmp); !os.IsNotExist(err) {
		t.Fatal("old temp file survived startup maintenance")
	}
	if _, err := os.Stat(recentTmp); err != nil {
		t.Fatal("recent temp file was removed")
	}
	if _, err := os.Stat(deadPath); !os.IsNotExist(err) {
		t.Fatal("long-expired entry survived startup maintenance")
	}
	if stale, ok := remoteCache.get(recentURL); !ok || stale.fresh {
		t.Fatalf("recent stale entry = %+v, ok = %v, want kept but stale", stale, ok)
	}
}

// TestRemoteDiskCacheMaintainsPeriodically: a long-running app runs the same
// cleanup at most once an hour without an explicit call.
func TestRemoteDiskCacheMaintainsPeriodically(t *testing.T) {
	root := tempRemoteCache(t)
	now := time.Now()
	staleURL := "https://example.invalid/stale.png"
	stalePath := writeCacheFixture(t, root, staleURL, remoteCacheMeta{
		Expires: now.Add(-remoteCacheStaleKeep - time.Hour).UnixNano(),
		TTL:     int64(time.Hour),
	}, "stale")

	// First access arms the maintenance for this root.
	if _, ok := remoteCache.get(staleURL); ok {
		t.Fatal("long-expired entry was served")
	}
	// A stale file created later waits until the hourly pass; then it goes.
	writeCacheFixture(t, root, staleURL, remoteCacheMeta{
		Expires: now.Add(-remoteCacheStaleKeep - time.Hour).UnixNano(),
		TTL:     int64(time.Hour),
	}, "stale")
	remoteCache.mu.Lock()
	remoteCache.lastMaintain = now.Add(-2 * remoteCacheMaintainEvery)
	remoteCache.mu.Unlock()
	if _, ok := remoteCache.get("https://example.invalid/trigger.png"); ok {
		t.Fatal("unexpected cache hit")
	}
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatal("periodic maintenance did not remove the stale entry")
	}
}

// TestRemoteDiskCachePrunesToLimit: exceeding the byte limit drops old entries
// instead of growing forever.
func TestRemoteDiskCachePrunesToLimit(t *testing.T) {
	tempRemoteCache(t)
	remoteCache.setMaxBytes(8)
	defer remoteCache.setMaxBytes(defaultRemoteCacheBytes)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Cache-Control", "max-age=60")
		w.Write([]byte("0123456789"))
	}))
	defer srv.Close()

	for i := 0; i < 2; i++ {
		if _, err := fetchRemote(srv.URL + "/big.png"); err != nil {
			t.Fatal(err)
		}
	}
	if hits != 2 {
		t.Fatalf("over-limit entry was served from disk (hits=%d)", hits)
	}
}
