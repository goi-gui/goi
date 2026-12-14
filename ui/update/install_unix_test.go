//go:build !windows && !js && !wasip1

package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallAndDownloadAndInstall(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(dir, "staged")
	next := []byte("new binary")
	if err := os.WriteFile(staged, next, 0o600); err != nil {
		t.Fatal(err)
	}
	u := &Updater{Executable: exe}
	rel := &Release{Asset: Asset{SHA256: shaHex(next), Size: int64(len(next))}}
	if err := u.Install(nil, staged); err == nil {
		t.Fatal("Install accepted a nil release")
	}
	if err := u.Install(&Release{Asset: Asset{SHA256: shaHex([]byte("other"))}}, staged); err == nil {
		t.Fatal("Install accepted a mismatched staged file")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Fatalf("exe changed after failed install: %q", got)
	}
	if err := u.Install(rel, staged); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if got, err := os.ReadFile(exe); err != nil || string(got) != string(next) {
		t.Fatalf("exe after install = %q err=%v", got, err)
	}
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged file still exists after rename: %v", err)
	}

	// Full Check + Download + Install through httptest.
	payload := []byte("downloaded binary")
	mux := http.NewServeMux()
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": "2.0.0",
			"assets": map[string]any{
				"test-arch": map[string]any{"url": "/myapp", "sha256": shaHex(payload), "size": len(payload)},
			},
		})
	})
	mux.HandleFunc("/myapp", func(w http.ResponseWriter, r *http.Request) { w.Write(payload) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	u = &Updater{CurrentVersion: "1.0.0", ManifestURL: srv.URL + "/manifest.json", Platform: "test-arch", Executable: exe}
	rel2, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := u.DownloadAndInstall(context.Background(), rel2); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(exe); err != nil || string(got) != string(payload) {
		t.Fatalf("exe after DownloadAndInstall = %q err=%v", got, err)
	}
}
