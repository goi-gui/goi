package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Security and channel errors.
var (
	ErrSignature          = errors.New("update: manifest signature is missing or invalid")
	ErrRollback           = errors.New("update: refusing to install a version older than the recorded high-water version")
	ErrChannelUnavailable = errors.New("update: requested channel is not in the manifest")
	ErrManagedInstall     = errors.New("update: executable is managed by a system package manager; update through it")
	ErrDeltaUnsupported   = errors.New("update: delta download requires a DeltaApplier")
)

// Channel overrides the top-level manifest version/assets for a named channel
// (for example "stable" or "beta").
type Channel struct {
	Version   string           `json:"version"`
	Notes     string           `json:"notes,omitempty"`
	Published string           `json:"published,omitempty"`
	Assets    map[string]Asset `json:"assets"`
}

// Delta describes an optional binary patch from one installed version.
type Delta struct {
	FromVersion string `json:"fromVersion"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size,omitempty"`
}

func canonicalManifest(m Manifest) ([]byte, error) {
	copyM := m
	copyM.Signature = ""
	return json.Marshal(copyM)
}

// SignManifest signs m's canonical JSON (without Signature) with an Ed25519
// private key and installs the base64 signature in m.Signature.
func SignManifest(m *Manifest, priv ed25519.PrivateKey) error {
	if m == nil {
		return errors.New("update: nil manifest")
	}
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("update: invalid Ed25519 private key")
	}
	raw, err := canonicalManifest(*m)
	if err != nil {
		return err
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	return nil
}

// VerifyManifest checks m.Signature against m's canonical JSON and pub. It is
// exported so release tools and tests can verify manifests without an Updater.
func VerifyManifest(m Manifest, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: invalid public key", ErrSignature)
	}
	if strings.TrimSpace(m.Signature) == "" {
		return fmt.Errorf("%w: missing signature", ErrSignature)
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.Signature))
	if err != nil {
		return fmt.Errorf("%w: malformed signature", ErrSignature)
	}
	raw, err := canonicalManifest(m)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, raw, sig) {
		return fmt.Errorf("%w: signature check failed", ErrSignature)
	}
	return nil
}

type updateState struct {
	HighWater       string    `json:"highWaterVersion,omitempty"`
	PendingVersion  string    `json:"pendingVersion,omitempty"`
	PreviousVersion string    `json:"previousVersion,omitempty"`
	Backup          string    `json:"backup,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt,omitempty"`
}

// PendingUpdate reports the last installed-but-not-confirmed version and the
// backup path kept for Rollback.
type PendingUpdate struct {
	Version   string
	Previous  string
	Backup    string
	HighWater string
}

func (u *Updater) stateFile(exe string) string {
	if u != nil && u.StateFile != "" {
		return u.StateFile
	}
	return exe + ".goi-update.json"
}

func readUpdateState(path string) updateState {
	var st updateState
	b, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func writeUpdateState(path string, st updateState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HighWaterVersion returns the highest version recorded as installed or
// healthy for this executable.
func (u *Updater) HighWaterVersion() string {
	exe, err := u.executable()
	if err != nil {
		return ""
	}
	return readUpdateState(u.stateFile(exe)).HighWater
}

// PendingUpdate returns the installed update awaiting ConfirmHealthy/Rollback.
func (u *Updater) PendingUpdate() (PendingUpdate, bool) {
	exe, err := u.executable()
	if err != nil {
		return PendingUpdate{}, false
	}
	st := readUpdateState(u.stateFile(exe))
	if st.PendingVersion == "" && st.Backup == "" {
		return PendingUpdate{}, false
	}
	return PendingUpdate{Version: st.PendingVersion, Previous: st.PreviousVersion, Backup: st.Backup, HighWater: st.HighWater}, true
}

// ConfirmHealthy marks the pending update healthy, updates the high-water
// version and removes the previous binary backup. Call it after the restarted
// app completes its own startup health check.
func (u *Updater) ConfirmHealthy() error {
	exe, err := u.executable()
	if err != nil {
		return err
	}
	path := u.stateFile(exe)
	st := readUpdateState(path)
	if st.PendingVersion != "" {
		st.HighWater = st.PendingVersion
	}
	st.PendingVersion, st.PreviousVersion = "", ""
	if st.Backup != "" {
		_ = os.Remove(st.Backup)
		st.Backup = ""
	}
	st.UpdatedAt = time.Now()
	return writeUpdateState(path, st)
}

// Rollback restores the previous executable backup (written by Install) and
// clears the pending update. It errors when no backup is recorded or present.
func (u *Updater) Rollback() error {
	exe, err := u.executable()
	if err != nil {
		return err
	}
	path := u.stateFile(exe)
	st := readUpdateState(path)
	if st.Backup == "" {
		return errors.New("update: no pending update to roll back")
	}
	b, err := os.ReadFile(st.Backup)
	if err != nil {
		return fmt.Errorf("update: read backup: %w", err)
	}
	tmp := exe + ".goi-rollback.tmp"
	if err := os.WriteFile(tmp, b, 0o755); err != nil {
		return fmt.Errorf("update: stage rollback: %w", err)
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("update: rollback replace: %w", err)
	}
	_ = os.Remove(st.Backup)
	prev := st.PreviousVersion
	st.Backup = ""
	st.PendingVersion = ""
	st.PreviousVersion = ""
	// A rolled-back install was never healthy, so it must not become the
	// high-water version; keep the previous good version instead.
	if prev != "" && (st.HighWater == "" || compareNoErr(st.HighWater, prev) > 0) {
		st.HighWater = prev
	}
	st.UpdatedAt = time.Now()
	return writeUpdateState(path, st)
}

func compareNoErr(a, b string) int {
	cmp, err := CompareVersions(a, b)
	if err != nil {
		return 0
	}
	return cmp
}

func isSystemManagedPath(exe string) bool {
	clean := filepath.ToSlash(filepath.Clean(exe))
	lower := strings.ToLower(clean)
	if strings.Contains(lower, ".appimage") {
		return false
	}
	for _, prefix := range []string{"/usr/bin/", "/usr/sbin/", "/usr/lib/", "/usr/lib64/", "/bin/", "/sbin/", "/snap/", "/nix/store/", "/opt/homebrew/"} {
		if strings.HasPrefix(clean, prefix) {
			return true
		}
	}
	return false
}

// CheckChannel validates and selects the manifest channel, returning its
// effective version, notes, published and assets.
func resolveManifestChannel(m Manifest, channel string) (string, string, string, map[string]Asset, error) {
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		ch = "stable"
	}
	if ch != "stable" {
		c, ok := m.Channels[ch]
		if !ok {
			return "", "", "", nil, fmt.Errorf("%w: %s", ErrChannelUnavailable, ch)
		}
		return c.Version, c.Notes, c.Published, c.Assets, nil
	}
	if c, ok := m.Channels["stable"]; ok {
		return c.Version, c.Notes, c.Published, c.Assets, nil
	}
	return m.Version, m.Notes, m.Published, m.Assets, nil
}

func resolveDeltaURL(base *url.URL, delta *Delta) error {
	if delta == nil || delta.URL == "" {
		return nil
	}
	parsed, err := url.Parse(delta.URL)
	if err != nil {
		return fmt.Errorf("update: invalid delta URL: %w", err)
	}
	resolved := base.ResolveReference(parsed)
	if _, err := validateURL(resolved.String()); err != nil {
		return err
	}
	delta.URL = resolved.String()
	delta.SHA256 = strings.ToLower(strings.TrimSpace(delta.SHA256))
	if len(delta.SHA256) != 64 {
		return errors.New("update: delta sha256 must be 64 hex characters")
	}
	if _, err := hex.DecodeString(delta.SHA256); err != nil {
		return errors.New("update: delta sha256 is not valid hex")
	}
	if delta.Size < 0 {
		return errors.New("update: delta size cannot be negative")
	}
	return nil
}

// DownloadDelta fetches a delta patch, checks its SHA-256, applies it through
// u.DeltaApplier to the current executable and verifies the resulting binary
// against rel's full asset hash. It returns the staged full binary path.
func (u *Updater) DownloadDelta(ctx context.Context, rel *Release) (string, error) {
	if u == nil || rel == nil || rel.Delta == nil {
		return "", ErrDeltaUnsupported
	}
	if u.DeltaApplier == nil {
		return "", ErrDeltaUnsupported
	}
	if _, err := validateURL(rel.Delta.URL); err != nil {
		return "", err
	}
	exe, err := u.executable()
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.Delta.URL, nil)
	if err != nil {
		return "", err
	}
	resp, err := u.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("update: download delta: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("update: delta download returned %s", resp.Status)
	}
	limit := int64(maxDownloadSize + 1)
	if rel.Delta.Size > 0 {
		limit = rel.Delta.Size + 1
	}
	delta, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", fmt.Errorf("update: read delta: %w", err)
	}
	if rel.Delta.Size > 0 && int64(len(delta)) != rel.Delta.Size {
		return "", fmt.Errorf("update: delta size %d does not match %d", len(delta), rel.Delta.Size)
	}
	sum := sha256.Sum256(delta)
	if hex.EncodeToString(sum[:]) != strings.ToLower(rel.Delta.SHA256) {
		return "", errors.New("update: delta sha256 mismatch")
	}
	old, err := os.ReadFile(exe)
	if err != nil {
		return "", fmt.Errorf("update: read current executable: %w", err)
	}
	patched, err := u.DeltaApplier(old, delta)
	if err != nil {
		return "", fmt.Errorf("update: apply delta: %w", err)
	}
	sum = sha256.Sum256(patched)
	if hex.EncodeToString(sum[:]) != strings.ToLower(rel.Asset.SHA256) {
		return "", errors.New("update: patched binary sha256 mismatch")
	}
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".goi-update-delta-*.tmp")
	if err != nil {
		return "", err
	}
	path := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			tmp.Close()
			os.Remove(path)
		}
	}()
	if _, err := tmp.Write(patched); err != nil {
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return "", err
	}
	keep = true
	return path, nil
}

// StartPeriodic checks for updates immediately and then every interval until
// ctx is cancelled. onUpdate runs for each newer release found; onError gets
// check failures (ErrNoUpdate is not reported as an error). The returned stop
// function cancels the loop and waits for it to finish. Callers remain
// responsible for showing a "restart to update" prompt and calling
// DownloadAndInstall/Restart after the user confirms.
func (u *Updater) StartPeriodic(ctx context.Context, interval time.Duration, onUpdate func(*Release), onError func(error)) (stop func()) {
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		check := func() {
			rel, err := u.Check(runCtx)
			if err != nil {
				if !errors.Is(err, ErrNoUpdate) && onError != nil {
					onError(err)
				}
				return
			}
			if onUpdate != nil {
				onUpdate(rel)
			}
		}
		check()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				check()
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

// CurrentExecutablePlatform reports the default platform key for docs/tests.
func CurrentExecutablePlatform() string { return runtime.GOOS + "-" + runtime.GOARCH }
