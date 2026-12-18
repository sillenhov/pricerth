// Package sources reads third-party price data (poe.ninja, poe2scout) through
// a polite HTTP disk cache.
package sources

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cache TTL bounds: responses are reused for max-age (minus Age), but never
// less than MinTTL (poe.ninja's PoE2 data refreshes about hourly) nor more
// than MaxTTL.
const (
	DefaultMinTTL = 15 * time.Minute
	DefaultMaxTTL = 60 * time.Minute
	// StaleIfError: an expired copy this young is served when the source fails.
	StaleIfError = 24 * time.Hour
	maxBody      = 16 << 20
)

// HTTPError is a non-2xx answer of a third-party API.
type HTTPError struct {
	URL    string
	Status int
}

func (e *HTTPError) Error() string { return fmt.Sprintf("GET %s: HTTP %d", e.URL, e.Status) }

// Fetcher GETs URLs through a disk cache under Dir (one file per URL) that
// honours ETag / Last-Modified revalidation and max-age clamped to
// [MinTTL, MaxTTL]. Concurrent requests for one URL share a single fetch.
type Fetcher struct {
	CacheOnly bool // Never revalidate or fetch missing entries.
	HTTP      *http.Client
	UserAgent string
	Dir       string // e.g. ~/.cache/pricerth/http; "" = memory only
	Now       func() time.Time
	MinTTL    time.Duration
	MaxTTL    time.Duration

	mu       sync.Mutex
	inflight map[string]*call
	mem      map[string]*entry // used when Dir is "" or unwritable
}

type call struct {
	done chan struct{}
	resp *Response
	err  error
}

// Response is a fetched (or cached) body.
type Response struct {
	Body      []byte
	FromCache bool      // served from the cache without a network round-trip
	Stale     bool      // the source failed and an expired copy was served
	Fetched   time.Time // when the server last confirmed this body
	// Age is a stale copy's age (now − Fetched on the fetcher's clock); 0 when it is not stale.
	Age time.Duration
}

// NewFetcher returns a Fetcher caching under cacheDir/http ("" = no disk cache).
func NewFetcher(httpClient *http.Client, userAgent, cacheDir string) *Fetcher {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	dir := ""
	if cacheDir != "" {
		dir = filepath.Join(cacheDir, "http")
	}
	return &Fetcher{HTTP: httpClient, UserAgent: userAgent, Dir: dir}
}

func (f *Fetcher) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// Get returns the body of url, from the cache when fresh.
func (f *Fetcher) Get(ctx context.Context, url string) (*Response, error) {
	f.mu.Lock()
	if f.inflight == nil {
		f.inflight = map[string]*call{}
	}
	if c, ok := f.inflight[url]; ok {
		f.mu.Unlock()
		select {
		case <-c.done:
			return c.resp, c.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	f.inflight[url] = c
	f.mu.Unlock()

	c.resp, c.err = f.get(ctx, url)
	close(c.done)
	f.mu.Lock()
	delete(f.inflight, url)
	f.mu.Unlock()
	return c.resp, c.err
}

// GetJSON fetches url and decodes it into out.
func (f *Fetcher) GetJSON(ctx context.Context, url string, out any) (*Response, error) {
	r, err := f.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(r.Body, out); err != nil {
		return r, fmt.Errorf("decode %s: %w", url, err)
	}
	return r, nil
}

func (f *Fetcher) get(ctx context.Context, url string) (*Response, error) {
	now := f.now()
	cached := f.load(url)
	if cached != nil && now.Before(cached.Expires) {
		return &Response{Body: cached.Body, FromCache: true, Fetched: cached.Fetched}, nil
	}

	if f.CacheOnly {
		return nil, errors.New("no fresh cached response")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if f.UserAgent != "" {
		req.Header.Set("User-Agent", f.UserAgent)
	}
	if cached != nil {
		if cached.ETag != "" {
			req.Header.Set("If-None-Match", cached.ETag)
		}
		if cached.LastModified != "" {
			req.Header.Set("If-Modified-Since", cached.LastModified)
		}
	}
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return f.stale(cached, now, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotModified && cached != nil:
		cached.Fetched = now
		cached.Expires = now.Add(f.ttl(resp.Header))
		f.store(url, cached)
		return &Response{Body: cached.Body, Fetched: now}, nil
	case resp.StatusCode == http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		if err != nil {
			return f.stale(cached, now, err)
		}
		e := &entry{
			URL:          url,
			ETag:         resp.Header.Get("ETag"),
			LastModified: resp.Header.Get("Last-Modified"),
			Fetched:      now,
			Expires:      now.Add(f.ttl(resp.Header)),
			Body:         body,
		}
		f.store(url, e)
		return &Response{Body: body, Fetched: now}, nil
	default:
		return f.stale(cached, now, &HTTPError{URL: url, Status: resp.StatusCode})
	}
}

// stale serves an expired copy (StaleIfError) or returns err.
func (f *Fetcher) stale(cached *entry, now time.Time, err error) (*Response, error) {
	if cached != nil && now.Sub(cached.Fetched) < StaleIfError {
		return &Response{Body: cached.Body, FromCache: true, Stale: true, Fetched: cached.Fetched, Age: now.Sub(cached.Fetched)}, nil
	}
	return nil, err
}

// ttl derives the cache lifetime from Cache-Control max-age and Age.
func (f *Fetcher) ttl(h http.Header) time.Duration {
	minTTL, maxTTL := f.MinTTL, f.MaxTTL
	if minTTL == 0 {
		minTTL = DefaultMinTTL
	}
	if maxTTL == 0 {
		maxTTL = DefaultMaxTTL
	}
	var d time.Duration
	for _, part := range strings.Split(h.Get("Cache-Control"), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(strings.ToLower(part)), "=")
		if k == "max-age" {
			if n, err := strconv.Atoi(v); err == nil {
				d = time.Duration(n) * time.Second
			}
		}
	}
	if age, err := strconv.Atoi(strings.TrimSpace(h.Get("Age"))); err == nil {
		d -= time.Duration(age) * time.Second
	}
	return min(max(d, minTTL), maxTTL)
}

// ---- disk entries --------------------------------------------------------------

// entry is one cached response. On disk: a JSON header line, then the raw body.
type entry struct {
	URL          string    `json:"url"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
	Fetched      time.Time `json:"fetched"`
	Expires      time.Time `json:"expires"`
	Body         []byte    `json:"-"`
}

func (f *Fetcher) path(url string) string {
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(f.Dir, hex.EncodeToString(sum[:16])+".cache")
}

func (f *Fetcher) load(url string) *entry {
	if f.Dir != "" {
		if e := f.loadFile(url); e != nil {
			return e
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if e := f.mem[url]; e != nil {
		cp := *e
		return &cp
	}
	return nil
}

func (f *Fetcher) loadFile(url string) *entry {
	b, err := os.ReadFile(f.path(url))
	if err != nil {
		return nil
	}
	head, body, ok := bytes.Cut(b, []byte("\n"))
	if !ok {
		return nil
	}
	var e entry
	if json.Unmarshal(head, &e) != nil || e.URL != url {
		return nil
	}
	e.Body = body
	return &e
}

func (f *Fetcher) store(url string, e *entry) {
	if f.Dir != "" {
		head, err := json.Marshal(e)
		if err == nil && os.MkdirAll(f.Dir, 0o755) == nil {
			data := append(append(head, '\n'), e.Body...)
			if writeFileAtomic(f.path(url), data) == nil {
				return
			}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mem == nil {
		f.mem = map[string]*entry{}
	}
	cp := *e
	f.mem[url] = &cp
}

// writeFileAtomic writes data next to path and renames it into place.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
