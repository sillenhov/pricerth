package release

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestUpdateVerification(t *testing.T) {
	for _, test := range []string{"success", "unpublished", "older", "wrong target", "bad checksum", "truncated", "oversize", "mutable", "pre-release", "invalid tag", "missing digest", "changed exe", "cancel", "no backup overwrite", "wrong build"} {
		t.Run(test, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "pricerth.exe")
			if err := os.WriteFile(exe, []byte("old"), 0700); err != nil {
				t.Fatal(err)
			}
			old := build{strings.Repeat("a", 40), time.Unix(100, 0).UTC()}
			next := build{strings.Repeat("b", 40), time.Unix(200, 0).UTC()}
			if test == "older" {
				next.at = time.Unix(70, 0).UTC()
			}
			backup := exe + ".before-" + old.hash[:12] + ".exe"
			if test == "no backup overwrite" {
				if err := os.WriteFile(backup, []byte("saved"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			data := "new"
			digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data)))
			tag := "v1.2.3"
			switch test {
			case "bad checksum":
				data = "bad"
			case "truncated":
				data = "ne"
			case "oversize":
				data = "newother"
			case "invalid tag":
				tag = "../other"
			case "missing digest":
				digest = ""
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			downloaded := false
			client := &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
				var raw string
				status := 200
				if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
					t.Fatal("secret in request")
				}
				switch req.URL.String() {
				case api + "/releases/latest":
					if test == "unpublished" {
						status = 404
					}
					raw = fmt.Sprintf(`{"tag_name":%q,"immutable":%t,"prerelease":%t,"assets":[{"name":%q,"size":3,"id":2,"state":"uploaded","digest":%q,"browser_download_url":"https://example.invalid/ignore-me"}]}`, tag, test != "mutable", test == "pre-release", assetName, digest)
				case api + "/commits/v1.2.3":
					raw = fmt.Sprintf(`{"sha":%q,"commit":{"committer":{"date":%q}}}`, next.hash, next.at.Format(time.RFC3339))
				case api + "/releases/assets/2":
					if req.Header.Get("Accept") != "application/octet-stream" {
						t.Fatal("wrong request")
					}
					downloaded = true
					raw = data
					if test == "cancel" {
						cancel()
					}
				default:
					t.Fatal("unexpected request", req.URL)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})}
			u := updater{client: client, inspect: func(path string) (build, error) {
				if path == exe {
					if downloaded && test == "changed exe" {
						return next, nil
					}
					return old, nil
				}
				if test == "wrong target" {
					return old, nil
				}
				if test == "wrong build" {
					return build{}, fmt.Errorf("wrong architecture")
				}
				return next, nil
			}}
			message, installed, err := u.run(ctx, exe)
			success := test == "success"
			skip := test == "unpublished" || test == "older"
			if installed != success || (err == nil) != (success || skip) || skip && downloaded {
				t.Fatal(installed, err, message)
			}
			current, _ := os.ReadFile(exe)
			saved, _ := os.ReadFile(backup)
			if success {
				if string(current) != "new" || string(saved) != "old" {
					t.Fatal("wrong backup", string(current), string(saved))
				}
			} else if string(current) != "old" || test == "no backup overwrite" && string(saved) != "saved" {
				t.Fatal("damaged existing executable or backup")
			}
			matches, _ := filepath.Glob(filepath.Join(dir, ".pricerth-download-*"))
			if len(matches) > 0 {
				t.Fatal(matches)
			}
		})
	}
}
func TestRedirectAndBuild(t *testing.T) {
	for _, url := range []string{"https://release-assets.githubusercontent.com/file", "https://evil.example/x", "http://github.com/x", "https://github.com@example.org/file", "https://github.com:8080/file"} {
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if (redirect(req, nil) == nil) != strings.HasPrefix(url, "https://release-assets.") {
			t.Fatal(url)
		}
	}
	if _, err := inspect("update_test.go"); err == nil {
		t.Fatal("accepted a non-binary")
	}
	if binary := os.Getenv("PRICERTH_WINDOWS_UPDATER_FIXTURE"); binary != "" {
		if b, err := inspect(binary); err != nil || len(b.hash) != 40 {
			t.Fatal(err, b)
		}
	}
}
