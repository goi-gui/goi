package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func serveManifest(t *testing.T, m Manifest, payload []byte, extra map[string][]byte) (*httptest.Server, *Updater) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(m)
	})
	mux.HandleFunc("/app", func(w http.ResponseWriter, r *http.Request) { w.Write(payload) })
	for path, data := range extra {
		d := data
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) { w.Write(d) })
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &Updater{CurrentVersion: "1.0.0", ManifestURL: srv.URL + "/manifest.json", Platform: "linux-amd64"}
}

func TestManifestSignatureAndChannels(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("new")
	m := Manifest{
		Version: "2.0.0",
		Assets:  map[string]Asset{"linux-amd64": {URL: "/app", SHA256: shaHex(payload), Size: int64(len(payload))}},
		Channels: map[string]Channel{
			"beta": {Version: "3.0.0-beta.1", Assets: map[string]Asset{"linux-amd64": {URL: "/app", SHA256: shaHex(payload), Size: int64(len(payload))}}},
		},
	}
	if err := SignManifest(&m, priv); err != nil {
		t.Fatal(err)
	}
	if err := VerifyManifest(m, pub); err != nil {
		t.Fatalf("VerifyManifest: %v", err)
	}
	srv, u := serveManifest(t, m, payload, nil)
	_ = srv
	u.PublicKey = pub
	rel, err := u.Check(context.Background())
	if err != nil || rel.Version != "2.0.0" {
		t.Fatalf("signed check = %+v, %v", rel, err)
	}
	// Tampered version fails signature.
	bad := m
	bad.Version = "9.9.9"
	if err := VerifyManifest(bad, pub); !errors.Is(err, ErrSignature) {
		t.Errorf("tampered manifest = %v", err)
	}
	// Channel selection.
	u.Channel = "beta"
	rel, err = u.Check(context.Background())
	if err != nil || rel.Version != "3.0.0-beta.1" {
		t.Errorf("beta check = %+v, %v", rel, err)
	}
	u.Channel = "nightly"
	if _, err := u.Check(context.Background()); !errors.Is(err, ErrChannelUnavailable) {
		t.Errorf("missing channel = %v", err)
	}
	// Missing PublicKey requirement rejects unsigned manifests.
	m2 := Manifest{Version: "2.0.0", Assets: m.Assets}
	srv2, u2 := serveManifest(t, m2, payload, nil)
	_ = srv2
	u2.PublicKey = pub
	if _, err := u2.Check(context.Background()); !errors.Is(err, ErrSignature) {
		t.Errorf("unsigned manifest with key = %v", err)
	}
}

func TestRollbackProtectionHealthAndBackup(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp")
	if err := os.WriteFile(exe, []byte("old-good"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("new-build")
	m := Manifest{Version: "2.0.0", Assets: map[string]Asset{"linux-amd64": {URL: "/app", SHA256: shaHex(payload), Size: int64(len(payload))}}}
	_, u := serveManifest(t, m, payload, nil)
	u.Executable = exe
	// High-water rollback guard.
	statePath := u.stateFile(exe)
	if err := writeUpdateState(statePath, updateState{HighWater: "3.0.0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Check(context.Background()); !errors.Is(err, ErrRollback) {
		t.Errorf("high-water check = %v", err)
	}
	if err := os.Remove(statePath); err != nil {
		t.Fatal(err)
	}
	// Pre-update health failure blocks the install.
	u.HealthCheck = func() error { return errors.New("disk failing") }
	rel, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := u.DownloadAndInstall(context.Background(), rel); err == nil {
		t.Error("pre health failure did not stop update")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old-good" {
		t.Fatalf("exe changed after pre health failure: %q", got)
	}
	// Post-install health failure rolls back.
	calls := 0
	u.HealthCheck = func() error {
		calls++
		if calls == 2 {
			return errors.New("new version unhealthy")
		}
		return nil
	}
	if err := u.DownloadAndInstall(context.Background(), rel); err == nil {
		t.Error("post-install health failure did not error")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old-good" {
		t.Fatalf("exe after rollback = %q", got)
	}
	if hw := u.HighWaterVersion(); hw != "1.0.0" {
		t.Fatalf("high water after rollback = %q, want 1.0.0", hw)
	}
	// Successful install records pending; ConfirmHealthy clears backup.
	u.HealthCheck = nil
	if err := u.DownloadAndInstall(context.Background(), rel); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != string(payload) {
		t.Fatalf("exe after install = %q", got)
	}
	pending, ok := u.PendingUpdate()
	if !ok || pending.Version != "2.0.0" || pending.Backup == "" {
		t.Errorf("pending = %+v ok=%v", pending, ok)
	}
	if err := u.ConfirmHealthy(); err != nil {
		t.Fatal(err)
	}
	if _, ok := u.PendingUpdate(); ok {
		t.Error("pending remained after ConfirmHealthy")
	}
	if _, err := os.Stat(exe + ".goi-backup"); !os.IsNotExist(err) {
		t.Error("backup not removed after ConfirmHealthy")
	}
	if u.HighWaterVersion() != "2.0.0" {
		t.Errorf("high water = %q", u.HighWaterVersion())
	}
	// Manual rollback without pending errors.
	if err := u.Rollback(); err == nil {
		t.Error("Rollback without pending succeeded")
	}
	if !isSystemManagedPath("/usr/bin/app") || isSystemManagedPath("/home/u/App.AppImage") {
		t.Error("managed path detection wrong")
	}
}

func TestDeltaDownloadAndPeriodic(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "myapp")
	old := []byte("old-binary-content")
	if err := os.WriteFile(exe, old, 0o755); err != nil {
		t.Fatal(err)
	}
	full := []byte("patched-binary-content")
	delta := []byte("old-binary-content=>patched-binary-content")
	m := Manifest{
		Version: "2.0.0",
		Assets:  map[string]Asset{"linux-amd64": {URL: "/app", SHA256: shaHex(full), Size: int64(len(full))}},
		Deltas:  []Delta{{FromVersion: "1.0.0", URL: "/delta", SHA256: shaHex(delta), Size: int64(len(delta))}},
	}
	_, u := serveManifest(t, m, full, map[string][]byte{"/delta": delta})
	u.Executable = exe
	u.DeltaApplier = func(oldBytes, d []byte) ([]byte, error) {
		if !bytes.Equal(oldBytes, old) {
			return nil, errors.New("wrong base")
		}
		return full, nil
	}
	rel, err := u.Check(context.Background())
	if err != nil || rel.Delta == nil {
		t.Fatalf("delta release = %+v err=%v", rel, err)
	}
	staged, err := u.Download(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(staged)
	if string(got) != string(full) {
		t.Errorf("delta staged = %q", got)
	}
	os.Remove(staged)
	// Fallback to full asset when DeltaApplier is nil.
	u.DeltaApplier = nil
	staged2, err := u.Download(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(staged2)
	if string(got) != string(full) {
		t.Errorf("full staged = %q", got)
	}
	os.Remove(staged2)
	// Periodic check calls onUpdate immediately and stops cleanly.
	var hits atomic.Int32
	done := make(chan struct{})
	stop := u.StartPeriodic(context.Background(), 20*time.Millisecond, func(r *Release) {
		if hits.Add(1) == 1 {
			close(done)
		}
	}, nil)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("periodic check did not fire")
	}
	stop()
	stop()
}
