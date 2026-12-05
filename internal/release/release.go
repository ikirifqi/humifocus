// Package release checks the package registry for a newer humifocus and
// replaces the running binary with it.
//
// The registry keeps one package per platform, named <os>_<arch>, with one
// raw binary per version named like the release asset, humifocus_<os>_<arch>.
// Its "latest" is the most recently published version, not the highest, so
// the updater never installs anything that does not sort above the running
// version.
package release

import (
	"context"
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
	"strings"
	"time"
)

// Bounds on every registry call and on the downloaded binary.
const (
	checkTimeout    = 15 * time.Second
	downloadTimeout = 10 * time.Minute
	verifyTimeout   = 30 * time.Second
	maxBinaryBytes  = 512 << 20
)

// Errors the updater returns, wrapped with the status or path involved.
var (
	// ErrDisabled means no read key is configured.
	ErrDisabled = errors.New("updating from the app is disabled: HUMIFOCUS_DEVREPO_READ_KEY is not set")
	// ErrUpToDate means the registry offers nothing newer than the running version.
	ErrUpToDate = errors.New("already up to date")
	// ErrDowngrade means the registry's latest sorts below the running version.
	// It wraps ErrUpToDate: nothing is installed either way.
	ErrDowngrade = fmt.Errorf("%w: the registry offers an older version", ErrUpToDate)
	// ErrRefused means the registry rejected the read key.
	ErrRefused = errors.New("the registry refused the read key")
	// ErrUnavailable means the registry could not be reached or answered badly.
	ErrUnavailable = errors.New("the registry is unavailable")
	// ErrNotWritable means the binary's directory cannot take the new file.
	ErrNotWritable = errors.New("the binary's directory is not writable")
	// ErrVerify means the downloaded binary did not report the expected version.
	ErrVerify = errors.New("the downloaded binary failed verification")
)

// Check is what the registry reported for the running version.
type Check struct {
	Current   string
	Latest    string
	Available bool
}

// Updater checks for and installs newer binaries of this platform.
type Updater struct {
	// BaseURL is the registry repository, such as https://host/shinobi/humifocus.
	BaseURL string
	// Token is the read key, sent as HTTP basic auth; empty disables updates.
	Token string
	// Current is the running version.
	Current string
	// Executable is the binary to replace; empty means os.Executable.
	Executable string
	// Client makes the registry calls; nil means http.DefaultClient.
	Client *http.Client
	// Verify runs the downloaded file and returns the version it reports;
	// nil runs `<path> version --json`.
	Verify func(ctx context.Context, path string) (string, error)
}

// Enabled reports whether a read key is configured.
func (u *Updater) Enabled() bool { return u.Token != "" }

// Package is the registry package of this platform, such as darwin_arm64.
func (u *Updater) Package() string { return runtime.GOOS + "_" + runtime.GOARCH }

// File is the binary's name in the registry and in the GitHub release.
func (u *Updater) File() string { return "humifocus_" + u.Package() }

// Check asks the registry for its latest version of this platform.
func (u *Updater) Check(ctx context.Context) (Check, error) {
	if !u.Enabled() {
		return Check{}, ErrDisabled
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	target := u.packageURL() + "/versions?current_version=" + url.QueryEscape(u.Current)
	resp, err := u.get(ctx, target)
	if err != nil {
		return Check{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	var body struct {
		LatestVersion string `json:"latest_version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil {
		return Check{}, fmt.Errorf("%w: GET %s: decode answer: %w", ErrUnavailable, target, err)
	}
	if _, ok := parseVersion(body.LatestVersion); !ok {
		return Check{}, fmt.Errorf("%w: GET %s: latest version %q is not semver", ErrUnavailable, target, body.LatestVersion)
	}
	latest := strings.TrimPrefix(body.LatestVersion, "v")
	return Check{Current: u.Current, Latest: latest, Available: newer(latest, u.Current)}, nil
}

// Update installs the registry's latest version over the running binary and
// returns that version. Any failure leaves the running binary untouched.
func (u *Updater) Update(ctx context.Context) (string, error) {
	check, err := u.Check(ctx)
	if err != nil {
		return "", err
	}
	if !check.Available {
		if cmp, ok := compareVersions(check.Latest, u.Current); ok && cmp < 0 {
			return "", fmt.Errorf("%w: %s is below the running %s", ErrDowngrade, check.Latest, u.Current)
		}
		return "", fmt.Errorf("%w: the registry offers %s and %s is running", ErrUpToDate, check.Latest, u.Current)
	}

	target, err := u.executable()
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".humifocus-update-*")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotWritable, err)
	}
	installed := false
	defer func() {
		_ = tmp.Close()
		if !installed {
			_ = os.Remove(tmp.Name())
		}
	}()

	if err := u.download(ctx, check.Latest, tmp); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("write %s: %w", tmp.Name(), err)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotWritable, err)
	}

	verify := u.Verify
	if verify == nil {
		verify = runVersion
	}
	vctx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	reported, err := verify(vctx, tmp.Name())
	if err != nil {
		return "", fmt.Errorf("%w: run %s: %w", ErrVerify, tmp.Name(), err)
	}
	if strings.TrimPrefix(reported, "v") != check.Latest {
		return "", fmt.Errorf("%w: %s reports %q, want %q", ErrVerify, tmp.Name(), reported, check.Latest)
	}

	if err := os.Rename(tmp.Name(), target); err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotWritable, err)
	}
	installed = true
	return check.Latest, nil
}

// download writes the binary of version into f, bounded in time and size.
func (u *Updater) download(ctx context.Context, version string, f *os.File) error {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	target := u.packageURL() + "/" + url.PathEscape(version) + "/" + u.File()
	resp, err := u.get(ctx, target)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	n, err := io.Copy(f, io.LimitReader(resp.Body, maxBinaryBytes+1))
	switch {
	case err != nil:
		return fmt.Errorf("%w: GET %s: read body: %w", ErrUnavailable, target, err)
	case n == 0:
		return fmt.Errorf("%w: GET %s: empty body", ErrUnavailable, target)
	case n > maxBinaryBytes:
		return fmt.Errorf("%w: GET %s: body over %d bytes", ErrUnavailable, target, maxBinaryBytes)
	}
	return nil
}

// get sends an authenticated GET and returns the response only on 200.
func (u *Updater) get(ctx context.Context, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	req.SetBasicAuth("token", u.Token)
	client := u.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		// The error names the URL, which carries no secret: the key is a header.
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%w: GET %s answered %d", ErrRefused, target, resp.StatusCode)
	}
	return nil, fmt.Errorf("%w: GET %s answered %d", ErrUnavailable, target, resp.StatusCode)
}

func (u *Updater) packageURL() string {
	return strings.TrimSuffix(u.BaseURL, "/") + "/" + u.Package()
}

// executable resolves the file to replace, following symlinks so an install
// behind a link replaces the file and keeps the link.
func (u *Updater) executable() (string, error) {
	path := u.Executable
	if path == "" {
		var err error
		if path, err = os.Executable(); err != nil {
			return "", fmt.Errorf("locate the running binary: %w", err)
		}
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	return resolved, nil
}

// runVersion runs `<path> version --json` and returns the version it prints.
func runVersion(ctx context.Context, path string) (string, error) {
	out, err := exec.CommandContext(ctx, path, "version", "--json").Output()
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("decode %q: %w", out, err)
	}
	return v.Version, nil
}
