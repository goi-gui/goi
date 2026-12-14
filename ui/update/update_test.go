//go:build !js && !wasip1

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.3", "1.2.4", -1},
		{"1.2.4", "1.2.3", 1},
		{"v2.0", "1.9.9", 1},
		{"1.2", "1.2.0", 0},
		{"1.2.3-beta", "1.2.3", -1},
		{"1.2.3", "1.2.3-beta", 1},
		{"1.2.3+abc", "1.2.3+def", 0},
		{"1.2.3-rc.1", "1.2.3-rc.2", -1},
	}
	for _, tc := range cases {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q,%q): %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Errorf("CompareVersions(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	for _, bad := range []string{"", "dev", "1.x.3", "1.2.3.4.5"} {
		if _, err := CompareVersions(bad, "1.0.0"); err == nil {
			t.Errorf("CompareVersions(%q) accepted an invalid version", bad)
		}
	}
}

func shaHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func releaseServer(t *testing.T, payload []byte, mutate func(*Manifest)) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		manifest := Manifest{
			Version:   "2.0.0",
			Notes:     "Big release",
			Published: "2026-12-15",
			Assets: map[string]Asset{
				"test-arch": {URL: "/app.bin", SHA256: shaHex(payload), Size: int64(len(payload))},
			},
		}
		if mutate != nil {
			mutate(&manifest)
		}
		_ = json.NewEncoder(w).Encode(manifest)
	})
	mux.HandleFunc("/app.bin", func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestCheckUpdateAndErrors(t *testing.T) {
	payload := []byte("new binary payload")
	srv := releaseServer(t, payload, nil)
	u := &Updater{
		CurrentVersion: "1.0.0",
		ManifestURL:    srv.URL + "/manifest.json",
		Platform:       "test-arch",
	}
	rel, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "2.0.0" || rel.Notes != "Big release" || rel.Published != "2026-12-15" {
		t.Fatalf("release = %+v", rel)
	}
	if rel.Asset.URL != srv.URL+"/app.bin" {
		t.Fatalf("resolved asset URL = %q, want %q", rel.Asset.URL, srv.URL+"/app.bin")
	}
	if rel.Asset.Size != int64(len(payload)) || rel.Asset.SHA256 != shaHex(payload) {
		t.Fatalf("asset = %+v", rel.Asset)
	}

	for _, cur := range []string{"2.0.0", "2.1.0", "v2.0.0"} {
		u.CurrentVersion = cur
		if _, err := u.Check(context.Background()); !errors.Is(err, ErrNoUpdate) {
			t.Errorf("current %s Check = %v, want ErrNoUpdate", cur, err)
		}
	}

	u.CurrentVersion = "1.0.0"
	u.Platform = "missing-arch"
	if _, err := u.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "no asset for missing-arch") {
		t.Fatalf("missing platform Check = %v", err)
	}

	// HTTP is rejected outside localhost, both for the manifest and asset URLs.
	u.Platform = "test-arch"
	u.ManifestURL = "http://example.com/manifest.json"
	if _, err := u.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "must use HTTPS") {
		t.Fatalf("non-local HTTP manifest = %v", err)
	}
	u.ManifestURL = srv.URL + "/manifest.json"
	badAsset := releaseServer(t, payload, func(m *Manifest) {
		a := m.Assets["test-arch"]
		a.URL = "http://example.com/app.bin"
		m.Assets["test-arch"] = a
	})
	u.ManifestURL = badAsset.URL + "/manifest.json"
	if _, err := u.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "must use HTTPS") {
		t.Fatalf("non-local HTTP asset = %v", err)
	}

	if _, err := (&Updater{}).Check(context.Background()); err == nil {
		t.Fatal("Check accepted an empty config")
	}
}

func TestDownloadVerifiesAndStages(t *testing.T) {
	payload := []byte("#!/bin/sh\necho updated\n")
	srv := releaseServer(t, payload, nil)
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := &Updater{
		CurrentVersion: "1.0.0",
		ManifestURL:    srv.URL + "/manifest.json",
		Platform:       "test-arch",
		Executable:     exe,
	}
	rel, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	staged, err := u.Download(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(staged) != dir {
		t.Fatalf("staged path = %q, want in %q", staged, dir)
	}
	got, err := os.ReadFile(staged)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("staged content = %q err=%v", got, err)
	}
	info, err := os.Stat(staged)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("staged mode = %v, want executable", info.Mode())
	}
	if err := os.Remove(staged); err != nil {
		t.Fatal(err)
	}

	// A tampered payload fails the hash check and leaves no partial file.
	badPayload := append([]byte(nil), payload...)
	badPayload[0] = 'X'
	tampered := releaseServer(t, badPayload, func(m *Manifest) {
		a := m.Assets["test-arch"]
		a.SHA256 = shaHex(payload)
		a.Size = int64(len(payload))
		m.Assets["test-arch"] = a
	})
	u.ManifestURL = tampered.URL + "/manifest.json"
	rel, err = u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Download(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("tampered download = %v", err)
	}
	assertNoTemp(t, dir)
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("executable changed on failed download: %v", err)
	}

	// A size mismatch is rejected before accepting the staged file.
	wrongSize := releaseServer(t, payload, func(m *Manifest) {
		a := m.Assets["test-arch"]
		a.Size = int64(len(payload)) + 5
		m.Assets["test-arch"] = a
	})
	u.ManifestURL = wrongSize.URL + "/manifest.json"
	rel, err = u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Download(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "size") {
		t.Fatalf("wrong-size download = %v", err)
	}
	assertNoTemp(t, dir)
}

func assertNoTemp(t *testing.T, dir string) {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(dir, ".goi-update-*"))
	if len(matches) != 0 {
		t.Fatalf("staging files left behind: %v", matches)
	}
}
