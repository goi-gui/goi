// Package update implements desktop auto-update: check a JSON manifest,
// download the platform asset with SHA-256 verification, and install it.
//
// The manifest lists one asset per platform key (GOOS-GOARCH, such as
// "linux-amd64"):
//
//	{
//	  "version": "1.2.0",
//	  "notes": "What changed",
//	  "published": "2026-12-15",
//	  "assets": {
//	    "linux-amd64": {
//	      "url": "https://example.com/app-1.2.0-linux-amd64",
//	      "sha256": "…64 hex characters…",
//	      "size": 12345678
//	    }
//	  }
//	}
//
// HTTPS is expected for remote hosts; plain HTTP is accepted only for
// localhost/127.0.0.1/[::1] so local tests and development servers work.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ErrNoUpdate is returned by Check when the manifest version is not newer than
// the current version.
var ErrNoUpdate = errors.New("update: already up to date")

// ErrUnsupported is returned when installing an update is not available on the
// current platform, such as Android, the browser, or a macOS .app bundle.
var ErrUnsupported = errors.New("update: installing updates is not supported on this platform")

// maxManifestSize caps the manifest response; maxDownloadSize caps an asset
// whose manifest did not give a size.
const (
	maxManifestSize = 1 << 20
	maxDownloadSize = 512 << 20
)

// Asset is one downloadable build in a manifest.
type Asset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	// Size is the exact byte length in bytes. Zero skips the exact-size check;
	// a non-zero value is enforced.
	Size int64 `json:"size,omitempty"`
}

// Manifest is the JSON document an update server publishes.
type Manifest struct {
	Version   string           `json:"version"`
	Notes     string           `json:"notes,omitempty"`
	Published string           `json:"published,omitempty"`
	Assets    map[string]Asset `json:"assets"`
	// Signature is an optional base64 Ed25519 signature over the canonical
	// manifest JSON without this field. Required when Updater.PublicKey is set.
	Signature string `json:"signature,omitempty"`
	// Channels optionally override Version/Notes/Published/Assets per channel
	// ("stable", "beta", ...). The top-level fields are the legacy stable entry.
	Channels map[string]Channel `json:"channels,omitempty"`
	// Deltas optionally lists binary patches keyed by FromVersion.
	Deltas []Delta `json:"deltas,omitempty"`
}

// Release is the checked update for one platform, with its asset URL resolved
// against the manifest URL.
type Release struct {
	Version   string
	Notes     string
	Published string
	Platform  string
	Asset     Asset
	// Delta is an optional patch from CurrentVersion to this release.
	Delta *Delta
}

// Updater checks, downloads and installs updates for one app. Zero optional
// fields choose sensible defaults.
type Updater struct {
	// CurrentVersion is the running app version, such as "1.2.0" or "v1.2.0".
	CurrentVersion string
	// ManifestURL is the HTTPS (or localhost HTTP) URL of the JSON manifest.
	ManifestURL string
	// Platform overrides the asset key, default GOOS-GOARCH (for example
	// "linux-amd64"). Tests and cross-platform release tools can set it.
	Platform string
	// Executable overrides the binary to replace; default os.Executable().
	Executable string
	// Client overrides the HTTP client; default 30s timeout.
	Client *http.Client
	// PublicKey enables mandatory Ed25519 manifest signature verification.
	// When nil, unsigned manifests are accepted for backward compatibility.
	PublicKey ed25519.PublicKey
	// Channel selects "stable" (default) or "beta" / another manifest channel.
	Channel string
	// HealthCheck runs before Install swaps the binary and again after
	// DownloadAndInstall succeeds; a failure rolls back an installed update.
	HealthCheck func() error
	// DeltaApplier patches the current executable with a manifest delta. Nil
	// skips delta downloads and uses the full asset.
	DeltaApplier func(old, delta []byte) ([]byte, error)
	// StateFile overrides the JSON state path (default exe+".goi-update.json").
	StateFile string
	// SkipSystemCheck allows writing over package-managed paths such as
	// /usr/bin (not recommended; package managers may overwrite it).
	SkipSystemCheck bool
}

func (u *Updater) platform() string {
	if u != nil && u.Platform != "" {
		return u.Platform
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func (u *Updater) client() *http.Client {
	if u != nil && u.Client != nil {
		return u.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (u *Updater) executable() (string, error) {
	if u != nil && u.Executable != "" {
		return u.Executable, nil
	}
	return os.Executable()
}

// validateURL accepts HTTPS, and HTTP only for loopback hosts.
func validateURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("update: invalid URL %q", raw)
	}
	if parsed.Scheme == "https" {
		return parsed, nil
	}
	if parsed.Scheme == "http" {
		host := parsed.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return parsed, nil
		}
	}
	return nil, fmt.Errorf("update: URL %q must use HTTPS (HTTP is allowed only for localhost)", raw)
}

// CompareVersions compares two dotted versions, optionally prefixed with "v"
// and with prerelease/build suffixes. It returns -1, 0 or 1. Non-numeric core
// parts are an error.
func CompareVersions(a, b string) (int, error) {
	ac, ap, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	bc, bp, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 4; i++ {
		if ac[i] < bc[i] {
			return -1, nil
		}
		if ac[i] > bc[i] {
			return 1, nil
		}
	}
	if ap == "" && bp != "" {
		return 1, nil
	}
	if ap != "" && bp == "" {
		return -1, nil
	}
	if ap != bp {
		return strings.Compare(ap, bp), nil
	}
	return 0, nil
}

func parseVersion(v string) ([4]int, string, error) {
	var out [4]int
	s := strings.TrimSpace(v)
	if s == "" {
		return out, "", errors.New("update: empty version")
	}
	if s[0] == 'v' || s[0] == 'V' {
		s = s[1:]
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	pre := ""
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	parts := 0
	for i := 0; i < len(s); {
		if parts >= 4 {
			return out, "", fmt.Errorf("update: invalid version %q", v)
		}
		part := s[i:]
		if j := strings.IndexByte(part, '.'); j >= 0 {
			part, i = part[:j], i+j+1
		} else {
			i = len(s)
		}
		if part == "" {
			return out, "", fmt.Errorf("update: invalid version %q", v)
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return out, "", fmt.Errorf("update: invalid version %q", v)
		}
		out[parts] = n
		parts++
	}
	if parts == 0 {
		return out, "", fmt.Errorf("update: invalid version %q", v)
	}
	return out, pre, nil
}

// Get reads the manifest and returns the asset for the updater's platform. It
// returns ErrNoUpdate when the manifest version is not newer than
// CurrentVersion.
func (u *Updater) Check(ctx context.Context) (*Release, error) {
	if u == nil || u.ManifestURL == "" {
		return nil, errors.New("update: ManifestURL is required")
	}
	if u.CurrentVersion == "" {
		return nil, errors.New("update: CurrentVersion is required")
	}
	base, err := validateURL(u.ManifestURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.ManifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := u.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("update: fetch manifest: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("update: manifest request returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestSize+1))
	if err != nil {
		return nil, fmt.Errorf("update: read manifest: %w", err)
	}
	if len(body) > maxManifestSize {
		return nil, errors.New("update: manifest is too large")
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return nil, fmt.Errorf("update: decode manifest: %w", err)
	}
	if len(u.PublicKey) > 0 {
		if err := VerifyManifest(manifest, u.PublicKey); err != nil {
			return nil, err
		}
	}
	version, notes, published, assets, err := resolveManifestChannel(manifest, u.Channel)
	if err != nil {
		return nil, err
	}
	if version == "" {
		return nil, errors.New("update: manifest has no version")
	}
	cmp, err := CompareVersions(u.CurrentVersion, version)
	if err != nil {
		return nil, err
	}
	if cmp >= 0 {
		return nil, ErrNoUpdate
	}
	// Rollback protection: refuse anything below the recorded high-water
	// version even if CurrentVersion was manually downgraded.
	if exe, err := u.executable(); err == nil {
		if hw := readUpdateState(u.stateFile(exe)).HighWater; hw != "" {
			if hcmp, herr := CompareVersions(hw, version); herr == nil && hcmp > 0 {
				return nil, ErrRollback
			}
		}
	}
	platform := u.platform()
	asset, ok := assets[platform]
	if !ok {
		return nil, fmt.Errorf("update: manifest has no asset for %s", platform)
	}
	if asset.URL == "" {
		return nil, fmt.Errorf("update: asset for %s has no URL", platform)
	}
	assetURL, err := url.Parse(asset.URL)
	if err != nil {
		return nil, fmt.Errorf("update: invalid asset URL: %w", err)
	}
	assetURL = base.ResolveReference(assetURL)
	if _, err := validateURL(assetURL.String()); err != nil {
		return nil, err
	}
	asset.URL = assetURL.String()
	asset.SHA256 = strings.ToLower(strings.TrimSpace(asset.SHA256))
	if len(asset.SHA256) != 64 {
		return nil, errors.New("update: asset sha256 must be 64 hex characters")
	}
	if _, err := hex.DecodeString(asset.SHA256); err != nil {
		return nil, errors.New("update: asset sha256 is not valid hex")
	}
	if asset.Size < 0 {
		return nil, errors.New("update: asset size cannot be negative")
	}
	var delta *Delta
	for i := range manifest.Deltas {
		d := manifest.Deltas[i]
		if d.FromVersion == u.CurrentVersion && d.URL != "" {
			if err := resolveDeltaURL(base, &d); err == nil {
				delta = &d
			}
			break
		}
	}
	return &Release{
		Version:   version,
		Notes:     notes,
		Published: published,
		Platform:  platform,
		Asset:     asset,
		Delta:     delta,
	}, nil
}

// Download fetches rel's asset, verifies its SHA-256 (and size when given),
// and writes an executable staged file in the executable's directory so the
// final replace is an atomic rename. It returns the staged path. A failed
// download or verification removes the partial file.
func (u *Updater) Download(ctx context.Context, rel *Release) (string, error) {
	if rel == nil {
		return "", errors.New("update: no release")
	}
	if rel.Delta != nil && u != nil && u.DeltaApplier != nil {
		if staged, err := u.DownloadDelta(ctx, rel); err == nil {
			return staged, nil
		}
		// A failed delta falls back to the full asset, which is verified
		// against the same final SHA-256.
	}
	if _, err := validateURL(rel.Asset.URL); err != nil {
		return "", err
	}
	if len(rel.Asset.SHA256) != 64 {
		return "", errors.New("update: release asset has no valid sha256")
	}
	exe, err := u.executable()
	if err != nil {
		return "", fmt.Errorf("update: locate executable: %w", err)
	}
	dir := filepath.Dir(exe)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.Asset.URL, nil)
	if err != nil {
		return "", err
	}
	resp, err := u.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("update: download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("update: download returned %s", resp.Status)
	}
	tmp, err := os.CreateTemp(dir, ".goi-update-*.tmp")
	if err != nil {
		return "", fmt.Errorf("update: create staging file: %w", err)
	}
	path := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			tmp.Close()
			os.Remove(path)
		}
	}()
	h := sha256.New()
	limit := int64(maxDownloadSize + 1)
	exact := rel.Asset.Size > 0
	if exact {
		limit = rel.Asset.Size + 1
	}
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", fmt.Errorf("update: download: %w", err)
	}
	if exact && n != rel.Asset.Size {
		return "", fmt.Errorf("update: download size %d does not match manifest size %d", n, rel.Asset.Size)
	}
	if !exact && n > maxDownloadSize {
		return "", errors.New("update: download exceeds the size limit")
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != strings.ToLower(rel.Asset.SHA256) {
		return "", fmt.Errorf("update: sha256 mismatch: got %s, want %s", got, rel.Asset.SHA256)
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

// DownloadAndInstall downloads and verifies rel (delta when available and a
// DeltaApplier is configured, otherwise the full asset), runs HealthCheck when
// set, then installs it. On failure the staged file is removed; a post-install
// health failure rolls back to the previous executable.
func (u *Updater) DownloadAndInstall(ctx context.Context, rel *Release) error {
	if u != nil && u.HealthCheck != nil {
		if err := u.HealthCheck(); err != nil {
			return fmt.Errorf("update: pre-update health check failed: %w", err)
		}
	}
	staged, err := u.Download(ctx, rel)
	if err != nil {
		return err
	}
	if err := u.Install(rel, staged); err != nil {
		os.Remove(staged)
		return err
	}
	if u != nil && u.HealthCheck != nil {
		if err := u.HealthCheck(); err != nil {
			if rbErr := u.Rollback(); rbErr != nil {
				return fmt.Errorf("update: post-install health check failed (%v) and rollback failed: %w", err, rbErr)
			}
			return fmt.Errorf("update: post-install health check failed and rolled back: %w", err)
		}
	}
	return nil
}

func verifyStaged(staged string, asset Asset) error {
	f, err := os.Open(staged)
	if err != nil {
		return fmt.Errorf("update: open staged update: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("update: staged update is not a regular file")
	}
	if asset.Size > 0 && info.Size() != asset.Size {
		return fmt.Errorf("update: staged size %d does not match manifest size %d", info.Size(), asset.Size)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("update: hash staged update: %w", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != strings.ToLower(asset.SHA256) {
		return fmt.Errorf("update: staged sha256 mismatch: got %s, want %s", got, asset.SHA256)
	}
	return nil
}

// Install verifies staged (again) and replaces the executable with it.
//
// On Linux/Unix it renames staged over the executable atomically; the running
// process keeps the old code until it exits, so Restart (then quit the app) can
// start the new version. On Windows the running executable cannot be replaced,
// so Install writes and launches a small cmd helper that waits for this
// process to exit, swaps the binary and starts the new one; quit the app after
// Install. It returns ErrUnsupported on Android, the browser, and macOS .app
// bundles (which must be replaced/notarized as a bundle).
func (u *Updater) Install(rel *Release, staged string) error {
	if rel == nil {
		return errors.New("update: no release")
	}
	if u == nil {
		u = &Updater{}
	}
	if runtime.GOOS == "android" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		return ErrUnsupported
	}
	exe, err := u.executable()
	if err != nil {
		return fmt.Errorf("update: locate executable: %w", err)
	}
	if !u.SkipSystemCheck && isSystemManagedPath(exe) {
		return ErrManagedInstall
	}
	if err := verifyStaged(staged, rel.Asset); err != nil {
		return err
	}
	path := u.stateFile(exe)
	st := readUpdateState(path)
	if st.HighWater != "" && rel.Version != "" {
		if cmp, err := CompareVersions(st.HighWater, rel.Version); err == nil && cmp > 0 {
			return ErrRollback
		}
	}
	// Back up the running binary so Rollback can restore it before the new
	// version is confirmed healthy.
	oldBytes, err := os.ReadFile(exe)
	if err == nil {
		backup := exe + ".goi-backup"
		if err := os.WriteFile(backup, oldBytes, 0o755); err != nil {
			return fmt.Errorf("update: write backup: %w", err)
		}
		st.PreviousVersion = u.CurrentVersion
		st.PendingVersion = rel.Version
		st.Backup = backup
		if st.HighWater == "" || compareNoErr(rel.Version, st.HighWater) > 0 {
			st.HighWater = rel.Version
		}
		st.UpdatedAt = time.Now()
		if err := writeUpdateState(path, st); err != nil {
			return fmt.Errorf("update: write state: %w", err)
		}
	}
	if err := installStaged(exe, staged); err != nil {
		return err
	}
	return nil
}

// Restart starts a fresh process of the current executable with the same
// arguments, without waiting for it. It is intended for Unix after Install;
// on Windows Install already launches the new build after the swap.
func (u *Updater) Restart() error {
	exe, err := u.executable()
	if err != nil {
		return fmt.Errorf("update: locate executable: %w", err)
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Start()
}
