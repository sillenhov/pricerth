package stats

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// statsServer serves the recorded stats snapshot (or fails) and counts requests.
func statsServer(t *testing.T, fail bool) (*atomic.Int32, func()) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		http.ServeFile(w, r, snapshotPath)
	}))
	old := statsURL
	statsURL = srv.URL + "/api/trade2/data/stats"
	return &hits, func() {
		statsURL = old
		srv.Close()
	}
}

func copySnapshotTo(t *testing.T, cacheDir string, age time.Duration) string {
	t.Helper()
	b, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cacheDir, "data", "stats.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	mtime := time.Now().Add(-age)
	os.Chtimes(path, mtime, mtime)
	return path
}

func TestLoadUsesFreshDiskCache(t *testing.T) {
	hits, done := statsServer(t, true)
	defer done()
	dir := t.TempDir()
	copySnapshotTo(t, dir, 23*time.Hour)

	ix, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if ix.Len() != 9117 {
		t.Errorf("Len = %d, want 9117", ix.Len())
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("fetched %d times with a fresh cache, want 0", n)
	}
}

func TestLoadRefetchesStaleCache(t *testing.T) {
	hits, done := statsServer(t, false)
	defer done()
	dir := t.TempDir()
	path := copySnapshotTo(t, dir, 25*time.Hour)

	if _, err := Load(dir); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("fetched %d times with a 25h old cache, want 1", n)
	}
	fi, err := os.Stat(path)
	if err != nil || time.Since(fi.ModTime()) > time.Minute {
		t.Errorf("cache file not refreshed: %v", err)
	}
}

func TestLoadFetchesIntoEmptyCache(t *testing.T) {
	hits, done := statsServer(t, false)
	defer done()
	dir := t.TempDir()
	ix, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if ix.Len() != 9117 || hits.Load() != 1 {
		t.Errorf("Len = %d after %d fetches, want 9117 after 1", ix.Len(), hits.Load())
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "stats.json")); err != nil {
		t.Errorf("cache not written: %v", err)
	}
}

func TestLoadFailsWithoutCacheOrNetwork(t *testing.T) {
	_, done := statsServer(t, true)
	defer done()
	ix, err := Load(t.TempDir())
	if err == nil {
		t.Fatal("Load: expected an error")
	}
	if ix == nil {
		t.Fatal("Load must return a usable (empty) index even on error")
	}
	if ix.Len() != 0 {
		t.Errorf("Len = %d, want 0", ix.Len())
	}
}

// LoadContext gives up when its context ends instead of waiting for its own
// timeout, and still returns a usable empty index.
func TestLoadContextHonoursContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	old := statsURL
	statsURL = srv.URL + "/api/trade2/data/stats"
	defer func() { statsURL = old }()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	ix, err := LoadContext(ctx, t.TempDir())
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context's deadline", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("LoadContext took %v after its context ended", took)
	}
	if ix == nil || ix.Len() != 0 {
		t.Errorf("index = %v, want an empty usable index", ix)
	}
}
