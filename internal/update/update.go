// Package update installs newer versions of the app from GitHub releases.
//
// A download is used only if its SHA-256 is in the list of the release. This
// finds a damaged file. It does not protect against a person who can publish a
// release in the GitHub project, because the list comes from the same place.
// The installation runs without administrator rights.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Source is the place of the releases.
type Source struct {
	Releases string // address of the releases page
	Agent    string // name and version of the app
}

// Release is the newest version.
type Release struct {
	Version string
	Page    string // for people, to download by hand
	name    string
	url     string
	sha256  string
}

// maxSize is far above the size of a release file.
const maxSize = 300 << 20

var errDigest = errors.New("the download is damaged")

// Latest returns the newest release. It returns nil if that is not newer than
// the current version, or if it has no file for this computer.
//
// It reads the list of checksums and not the GitHub API. The API allows only 60
// requests per hour for one internet address, and many people can share one.
func (s Source) Latest(ctx context.Context, current string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := s.open(ctx, s.Releases+"/latest/download/SHA256SUMS.txt")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	text, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return nil, err
	}
	for _, m := range sumLine.FindAllStringSubmatch(string(text), -1) {
		if sum, name, version := m[1], m[2], m[3]; m[4] == fileType && newer(version, current) {
			return &Release{
				Version: version, name: name, sha256: strings.ToLower(sum),
				Page: s.Releases + "/tag/v" + version,
				url:  s.Releases + "/download/v" + version + "/" + name,
			}, nil
		}
	}
	return nil, nil
}

var sumLine = regexp.MustCompile(`(?m)^([0-9a-fA-F]{64}) [ *](SubPas-(\d+\.\d+\.\d+)-([\w.-]+))\r?$`)

// newer compares versions such as 1.10.0 and 1.9.2.
func newer(a, b string) bool {
	x, okX := parse(a)
	y, okY := parse(b)
	if !okX || !okY {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func parse(version string) (out [3]int, ok bool) {
	parts := strings.Split(version, ".")
	if len(parts) != len(out) {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func (s Source) open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", s.Agent)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, res.Status)
	}
	return res.Body, nil
}

// Update is a release that is ready to install.
type Update struct {
	*Release
	dir  string
	path string
}

// Download gets the file of a release, or uses the one from an earlier start.
// Only this file stays in dir.
func (s Source) Download(ctx context.Context, r *Release, dir string) (*Update, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	u := &Update{Release: r, dir: dir, path: filepath.Join(dir, r.name)}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Name() != r.name && e.Name() != filepath.Base(u.counter()) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	if u.check() == nil {
		return u, nil
	}

	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	body, err := s.open(ctx, r.url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	tmp, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, io.LimitReader(body, maxSize))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), u.path); err != nil {
		return nil, err
	}
	if err := u.check(); err != nil {
		_ = os.Remove(u.path)
		return nil, err
	}
	return u, nil
}

func (u *Update) check() error {
	f, err := os.Open(u.path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != u.sha256 {
		return errDigest
	}
	return nil
}

// Each try is counted in a file, because the app is closed when an installation
// fails. After two tries the user must install the version by hand.
func (u *Update) counter() string { return filepath.Join(u.dir, "tries-"+u.Version) }

// Failed tells if the installation of this version did not work before.
func (r *Release) Failed(dir string) bool {
	data, _ := os.ReadFile((&Update{Release: r, dir: dir}).counter())
	return len(data) >= 2
}

// Apply installs the update in place of the app. On Windows, the installer
// waits until this app is closed, so call Apply last.
func (u *Update) Apply(app string, restart bool) error {
	if systemCloses() {
		return errors.New("the computer shuts down now, so the update waits for the next time")
	}
	f, err := os.OpenFile(u.counter(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString("x")
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	// The file waited on the disk, so check it again.
	if err := u.check(); err != nil {
		return err
	}
	return install(u.path, app, restart)
}

// writable tells if this user can change the files in a folder.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".subpas-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}
