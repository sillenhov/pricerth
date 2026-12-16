package gamedata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"pricerth/config"
)

// DefaultUserAgent is sent on /api/trade2/data requests unless Data.UserAgent is set.
var DefaultUserAgent = config.Default().UserAgent()

var defaultClient = &http.Client{Timeout: 20 * time.Second}

// CachedGet returns the body of a GET request to url, reusing the file at cachePath
// while it is younger than maxAge (by modification time). Only bodies shaped like a
// trade2 data response ({"result":[...]} with at least one element) are accepted
// and cached. If the request fails and an older cache file exists, the stale copy
// is returned without error: game data changes rarely, and a stale list beats none.
// An empty cachePath disables the disk cache. A nil client uses a 20 s timeout.
func CachedGet(ctx context.Context, client *http.Client, userAgent, url, cachePath string, maxAge time.Duration) ([]byte, error) {
	var stale []byte
	if cachePath != "" {
		if b, fi, err := readCache(cachePath); err == nil {
			if time.Since(fi.ModTime()) < maxAge {
				return b, nil
			}
			stale = b
		}
	}
	body, err := get(ctx, client, userAgent, url)
	if err != nil {
		if stale != nil {
			return stale, nil
		}
		return nil, err
	}
	if cachePath != "" {
		// A cache write failure only costs a refetch next time.
		_ = writeFileAtomic(cachePath, body)
	}
	return body, nil
}

func readCache(path string) ([]byte, os.FileInfo, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	if err := validate(b); err != nil {
		return nil, nil, err
	}
	return b, fi, nil
}

func get(ctx context.Context, client *http.Client, userAgent, url string) ([]byte, error) {
	if client == nil {
		client = defaultClient
	}
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d: %s", url, resp.StatusCode, bytes.TrimSpace(firstBytes(body, 200)))
	}
	if err := validate(body); err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	return body, nil
}

// validate checks that b looks like a trade2 data response with a non-empty result.
func validate(b []byte) error {
	var probe struct {
		Result []json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return fmt.Errorf("invalid trade data response: %w", err)
	}
	if len(probe.Result) == 0 {
		return errors.New("invalid trade data response: empty result")
	}
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func firstBytes(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}
