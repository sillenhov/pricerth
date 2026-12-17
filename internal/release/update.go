// Package release installs opt-in Windows updates from the project's
// immutable GitHub releases. No user credentials are sent.
package release

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"pricerth/internal/filelock"
)

const (
	api       = "https://api.github.com/repos/sillenhov/pricerth"
	assetName = "pricerth-windows-amd64.exe"
	maxSize   = 150 << 20
)

type asset struct {
	Name, State, Digest string
	ID, Size            int64
}
type publication struct {
	Tag                          string `json:"tag_name"`
	Draft, Prerelease, Immutable bool
	Assets                       []asset
}
type revision struct {
	SHA    string
	Commit struct{ Committer struct{ Date time.Time } }
}
type build struct {
	hash string
	at   time.Time
}
type updater struct {
	client  *http.Client
	inspect func(string) (build, error)
}

var stable = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)

func Update(ctx context.Context, exe string) (message string, installed bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	u := updater{&http.Client{CheckRedirect: redirect}, inspect}
	return u.run(ctx, exe)
}

func redirect(req *http.Request, via []*http.Request) error {
	if len(via) > 3 || req.URL.Scheme != "https" || req.URL.User != nil {
		return fmt.Errorf("unsafe update redirect")
	}
	switch req.URL.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github.com":
		return nil
	}
	return fmt.Errorf("unexpected update host")
}
func inspect(path string) (build, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return build{}, fmt.Errorf("cannot verify executable metadata")
	}
	m := map[string]string{}
	for _, s := range info.Settings {
		m[s.Key] = s.Value
	}
	at, err := time.Parse(time.RFC3339, m["vcs.time"])
	hash := m["vcs.revision"]
	b, e := hex.DecodeString(hash)
	if err != nil || e != nil || len(b) != 20 || info.Path != "pricerth" || m["GOARCH"] != "amd64" || m["GOOS"] != "windows" || m["vcs.modified"] != "false" || m["vcs"] != "git" {
		return build{}, fmt.Errorf("updates require a clean Windows x64 build of Pricerth with a Git revision")
	}
	return build{hash, at}, nil
}

var missing = errors.New("release unavailable")

func (u updater) get(ctx context.Context, path string, binary bool) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Pricerth-Windows-Updater")
	req.Header.Set("Accept", "application/vnd.github+json")
	if binary {
		req.Header.Set("Accept", "application/octet-stream")
	}
	res, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub update connection failed")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, missing
		}
		return nil, fmt.Errorf("GitHub update request failed (HTTP %d)", res.StatusCode)
	}
	return res.Body, nil
}
func (u updater) metadata(ctx context.Context, path string, target any) error {
	r, err := u.get(ctx, path, false)
	if err != nil {
		return err
	}
	defer r.Close()
	if err = json.NewDecoder(io.LimitReader(r, 4<<20)).Decode(target); err != nil {
		return fmt.Errorf("invalid release information")
	}
	return nil
}
func (p publication) selectAsset() (asset, error) {
	if !stable.MatchString(p.Tag) || p.Draft || p.Prerelease || !p.Immutable {
		return asset{}, fmt.Errorf("only stable, immutable GitHub releases are eligible")
	}
	var found asset
	for _, a := range p.Assets {
		if a.Name != assetName {
			continue
		}
		if found.ID != 0 || a.ID <= 0 || a.Size <= 0 || a.Size > maxSize || a.State != "uploaded" {
			return asset{}, fmt.Errorf("invalid or duplicate Windows release asset")
		}
		hash, prefix := strings.CutPrefix(a.Digest, "sha256:")
		bytes, err := hex.DecodeString(hash)
		if !prefix || err != nil || len(bytes) != sha256.Size {
			return asset{}, fmt.Errorf("missing valid SHA-256 digest")
		}
		found = a
	}
	if found.ID == 0 {
		return asset{}, fmt.Errorf("no Windows x64 executable on this release")
	}
	return found, nil
}

func (u updater) run(ctx context.Context, exe string) (string, bool, error) {
	current, err := u.inspect(exe)
	if err != nil {
		return "", false, err
	}
	var pub publication
	if err = u.metadata(ctx, "/releases/latest", &pub); errors.Is(err, missing) {
		return "No stable release has been published yet.", false, nil
	} else if err != nil {
		return "", false, err
	}
	a, err := pub.selectAsset()
	if err != nil {
		return "", false, err
	}
	var tag revision
	if err = u.metadata(ctx, "/commits/"+pub.Tag, &tag); err != nil {
		return "", false, err
	}
	if b, e := hex.DecodeString(tag.SHA); e != nil || len(b) != 20 || tag.Commit.Committer.Date.IsZero() {
		return "", false, fmt.Errorf("incomplete release commit")
	}
	if current.hash == tag.SHA || !tag.Commit.Committer.Date.After(current.at) {
		return "You already have this release or a newer build.", false, nil
	}
	if err = u.install(ctx, exe, current, a, tag); err != nil {
		return "", false, err
	}
	return "Installed " + pub.Tag + ". Your previous version is saved beside it.", true, nil
}
func (u updater) install(ctx context.Context, exe string, old build, a asset, tag revision) error {
	r, err := u.get(ctx, fmt.Sprintf("/releases/assets/%d", a.ID), true)
	if err != nil {
		return err
	}
	defer r.Close()
	f, err := os.CreateTemp(filepath.Dir(exe), ".pricerth-download-*")
	if err != nil {
		return fmt.Errorf("update needs write access to the application folder: %w", err)
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, a.Size+1))
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if n != a.Size || "sha256:"+hex.EncodeToString(h.Sum(nil)) != a.Digest {
		return fmt.Errorf("download size or SHA-256 verification failed")
	}
	next, err := u.inspect(f.Name())
	if err != nil {
		return err
	}
	if next.hash != tag.SHA || !next.at.Equal(tag.Commit.Committer.Date) {
		return fmt.Errorf("downloaded executable does not match the release commit")
	}
	lock, err := os.OpenFile(exe+".update.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = filelock.Exclusive(lock); err != nil {
		return err
	}
	defer filelock.Unlock(lock)
	if now, e := u.inspect(exe); e != nil || now != old {
		return fmt.Errorf("installed executable changed during download")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	backup := exe + ".before-" + old.hash[:12] + ".exe"
	if _, e := os.Lstat(backup); !os.IsNotExist(e) {
		return fmt.Errorf("keep the existing backup safe by moving %s before updating", backup)
	}
	if err = replace(exe, f.Name(), backup); err != nil {
		return fmt.Errorf("could not replace the executable: %w", err)
	}
	return nil
}
