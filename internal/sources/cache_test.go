package sources

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newTestClock() *testClock { return &testClock{t: time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)} }

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestFetcher(t *testing.T, srv *httptest.Server, dir string, clk *testClock) *Fetcher {
	f := NewFetcher(srv.Client(), "pricerth-test/1.0", dir)
	f.Now = clk.Now
	return f
}

func TestFetcherCachesAndRevalidates(t *testing.T) {
	var calls, conditional int32
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		gotUA = r.Header.Get("User-Agent")
		if r.Header.Get("If-None-Match") == `W/"v1"` {
			atomic.AddInt32(&conditional, 1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		// poe.ninja style: max-age 1800 but already 1060 s old → 740 s left,
		// clamped up to the 15 min minimum.
		w.Header().Set("Cache-Control", "public, max-age=1800, stale-while-revalidate=300")
		w.Header().Set("Age", "1060")
		w.Header().Set("ETag", `W/"v1"`)
		io.WriteString(w, `{"v":1}`)
	}))
	defer srv.Close()
	clk := newTestClock()
	dir := t.TempDir()
	f := newTestFetcher(t, srv, dir, clk)
	ctx := context.Background()

	r, err := f.Get(ctx, srv.URL+"/x")
	if err != nil || string(r.Body) != `{"v":1}` || r.FromCache {
		t.Fatalf("first get: %+v %v", r, err)
	}
	if gotUA != "pricerth-test/1.0" {
		t.Errorf("UA = %q", gotUA)
	}
	clk.Advance(14 * time.Minute)
	// A second process (new Fetcher, same dir) is served from disk.
	f2 := newTestFetcher(t, srv, dir, clk)
	r, err = f2.Get(ctx, srv.URL+"/x")
	if err != nil || !r.FromCache || calls != 1 {
		t.Fatalf("within TTL: %+v %v calls=%d", r, err, calls)
	}
	clk.Advance(2 * time.Minute)
	r, err = f.Get(ctx, srv.URL+"/x")
	if err != nil || string(r.Body) != `{"v":1}` || conditional != 1 || calls != 2 {
		t.Fatalf("revalidation: %+v %v calls=%d conditional=%d", r, err, calls, conditional)
	}
	// 304 refreshed the entry: served from cache again.
	if r, _ = f.Get(ctx, srv.URL+"/x"); !r.FromCache || calls != 2 {
		t.Fatalf("after 304: fromCache=%v calls=%d", r.FromCache, calls)
	}
}

func TestFetcherTTLBounds(t *testing.T) {
	f := &Fetcher{}
	cases := []struct {
		cc, age string
		want    time.Duration
	}{
		{"no-cache", "", 15 * time.Minute},
		{"", "", 15 * time.Minute},
		{"public, max-age=1800", "", 30 * time.Minute},
		{"max-age=86400", "", 60 * time.Minute},
		{"max-age=1800", "1060", 15 * time.Minute},
		{"max-age=3000", "600", 40 * time.Minute},
	}
	for _, c := range cases {
		h := http.Header{}
		if c.cc != "" {
			h.Set("Cache-Control", c.cc)
		}
		if c.age != "" {
			h.Set("Age", c.age)
		}
		if got := f.ttl(h); got != c.want {
			t.Errorf("ttl(%q, age %q) = %v, want %v", c.cc, c.age, got, c.want)
		}
	}
}

func TestFetcherStaleIfError(t *testing.T) {
	fail := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()
	clk := newTestClock()
	f := newTestFetcher(t, srv, t.TempDir(), clk)
	ctx := context.Background()
	if _, err := f.Get(ctx, srv.URL+"/s"); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	clk.Advance(2 * time.Hour)
	r, err := f.Get(ctx, srv.URL+"/s")
	if err != nil || !r.Stale || string(r.Body) != `{"ok":true}` {
		t.Fatalf("stale: %+v %v", r, err)
	}
	if r.Age != 2*time.Hour { // the copy's age
		t.Errorf("stale copy age %v, want 2h", r.Age)
	}
	clk.Advance(25 * time.Hour)
	_, err = f.Get(ctx, srv.URL+"/s")
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusBadGateway {
		t.Fatalf("too old for stale-if-error: want HTTPError 502, got %v", err)
	}
}

func TestFetcherErrorWithoutCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	f := newTestFetcher(t, srv, "", newTestClock())
	_, err := f.Get(context.Background(), srv.URL+"/missing")
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 404 {
		t.Fatalf("err = %v", err)
	}
}

func TestFetcherDedupesConcurrentRequests(t *testing.T) {
	var calls int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		<-release
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	f := newTestFetcher(t, srv, t.TempDir(), newTestClock())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.Get(context.Background(), srv.URL+"/same"); err != nil {
				t.Error(err)
			}
		}()
	}
	// Give the goroutines time to pile up on the in-flight request.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls != 1 {
		t.Fatalf("server calls = %d, want 1", calls)
	}
}

func TestFetcherMemoryOnly(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	f := newTestFetcher(t, srv, "", newTestClock())
	for i := 0; i < 3; i++ {
		if _, err := f.Get(context.Background(), srv.URL+"/m"); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestProfitCacheOnly(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Cache-Control", "max-age=300")
		_, _ = w.Write([]byte("quotes"))
	}))
	defer server.Close()
	f := NewFetcher(server.Client(), "test", t.TempDir())
	clock := newTestClock()
	f.Now = clock.Now
	if _, e := f.Get(t.Context(), server.URL); e != nil {
		t.Fatal(e)
	}
	f.CacheOnly = true
	if q, e := f.Get(t.Context(), server.URL); e != nil || !q.FromCache {
		t.Fatal(e)
	}
	clock.Advance(48 * time.Hour)
	for _, url := range []string{server.URL, server.URL + "/missing"} {
		if _, e := f.Get(t.Context(), url); e == nil {
			t.Fatal("stale or missing request")
		}
	}
	if requests.Load() != 1 {
		t.Fatal("touched network during local check")
	}
}
