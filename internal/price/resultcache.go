package price

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"pricerth/internal/parser"
	"strings"
	"sync"
	"time"
)

// ResultTTL is how long the listings of an identical trade query are reused.
const ResultTTL = 5 * time.Minute

// resultCacheVersion is in every result file's name; files of other versions are removed when a
// cache on their directory is made. Version 2: sellers are trade.SellerKey keys, not account
// names. Version 3: summaries carry Sockets and Uses, and a corrupted item's quality properties
// are as they are.
const resultCacheVersion = 5

// listing is one asking price as listed on the trade site.
type listing struct {
	Build    *parser.Item `json:"build,omitempty"`
	Checked  bool         `json:"checked,omitempty"`
	ID       string       `json:"id,omitempty"` // trade item id; "" for exchange offers and old cache entries
	Amount   float64      `json:"a"`
	Currency string       `json:"c"`
	// Metadata for the listings view; zero when unknown (old cache entries).
	Seller  string    `json:"s,omitempty"` // the seller's trade.SellerKey, never the account name
	Indexed time.Time `json:"i,omitzero"`
	Stack   int       `json:"k,omitempty"` // trade: stack size of the item
	Stock   int       `json:"n,omitempty"` // exchange: units the seller has
	// Item is the listed item (trade only); absent in older cache files.
	MagicName string       `json:"magic_name,omitempty"` // full type line, including affixes
	Item      *ItemSummary `json:"it,omitempty"`
}

// queryResult is what a trade search/fetch or exchange query returned.
type queryResult struct {
	League   string    `json:"league,omitempty"`
	Saved    time.Time `json:"saved"`
	QueryID  string    `json:"query_id"`
	Total    int       `json:"total"`
	Fetched  int       `json:"fetched,omitempty"` // ids fetched: min(ids the search returned, maxFetch)
	Listings []listing `json:"listings"`
	// Status is "available" in results cached by versions that fell back to
	// old-style listings; those are never used.
	Status string `json:"status,omitempty"`

	FetchNote string `json:"fetch_note,omitempty"` // incomplete or unreadable results
}

// resultCache keeps queryResults for ResultTTL under <CacheDir>/results/,
// keyed by the query JSON, and shares in-flight queries within the process.
type resultCache struct {
	after time.Time
	dir   string // "" = memory only
	now   func() time.Time

	mu       sync.Mutex
	mem      map[string]*queryResult
	inflight map[string]*rcCall
}

type rcCall struct {
	done chan struct{}
	res  *queryResult
	err  error
}

func newResultCache(cacheDir string, now func() time.Time) *resultCache {
	dir := ""
	if cacheDir != "" {
		dir = filepath.Join(cacheDir, "results")
		if _, done := cleanedDirs.LoadOrStore(dir, true); !done {
			dropOtherVersions(dir)
		}
	}
	if now == nil {
		now = time.Now
	}
	return &resultCache{dir: dir, now: now}
}

// cleanedDirs are the result directories dropOtherVersions has cleaned in
// this process.
var cleanedDirs sync.Map

// dropOtherVersions removes the result files in dir that another version
// wrote (older ones hold account names).
func dropOtherVersions(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := resultFilePrefix()
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") && !strings.HasPrefix(e.Name(), prefix) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// resultFilePrefix starts the name of every result file of this version.
func resultFilePrefix() string { return fmt.Sprintf("v%d-", resultCacheVersion) }

// file is the path of key's result file.
func (c *resultCache) file(key string) string {
	return filepath.Join(c.dir, resultFilePrefix()+key+".json")
}

// cacheKey hashes kind, league and the query JSON.
func cacheKey(kind, league string, query any) string {
	b, _ := json.Marshal(query)
	h := sha256.New()
	h.Write([]byte(kind + "\n" + league + "\n"))
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// do returns the cached result for key or runs fetch (once per key at a
// time). Results are cached only when fetch reports them complete.
func (c *resultCache) do(ctx context.Context, key string, fetch func(context.Context) (*queryResult, bool, error)) (*queryResult, bool, error) {
	if r := c.get(key); r != nil {
		return r, true, nil
	}
	c.mu.Lock()
	if c.inflight == nil {
		c.inflight = map[string]*rcCall{}
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.res, false, call.err
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	}
	call := &rcCall{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	res, complete, err := fetch(ctx)
	if err == nil && res != nil && complete {
		res.Saved = c.now()
		c.put(key, res)
	}
	call.res, call.err = res, err
	close(call.done)
	c.mu.Lock()
	delete(c.inflight, key)
	c.mu.Unlock()
	return res, false, err
}

func (c *resultCache) fresh(r *queryResult) bool {
	age := c.now().Sub(r.Saved)
	return !r.Saved.Before(c.after) && age >= 0 && age < ResultTTL
}

func (c *resultCache) get(key string) *queryResult {
	c.mu.Lock()
	if r := c.mem[key]; r != nil && c.fresh(r) && r.Status != "available" {
		c.mu.Unlock()
		return r
	}
	c.mu.Unlock()
	if c.dir == "" {
		return nil
	}
	b, err := os.ReadFile(c.file(key))
	if err != nil {
		return nil
	}
	var r queryResult
	if json.Unmarshal(b, &r) != nil || !c.fresh(&r) || r.Status == "available" {
		return nil
	}
	for _, l := range r.Listings {
		if l.Item != nil && l.Build != nil && l.Build.Class == l.Item.Class && l.Build.Raw == "" && l.Build.Note == nil {
			l.Item.craftCopy = l.Build
		}
	}
	return &r
}

func (c *resultCache) put(key string, r *queryResult) {
	c.mu.Lock()
	if c.mem == nil {
		c.mem = map[string]*queryResult{}
	}
	c.mem[key] = r
	c.mu.Unlock()
	if c.dir == "" {
		return
	}
	b, err := json.Marshal(r)
	if err != nil || os.MkdirAll(c.dir, 0o755) != nil {
		return
	}
	_ = writeFileAtomic(c.file(key), b)
	c.prune()
}

// prune removes result files older than an hour.
func (c *resultCache) prune() {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	cut := c.now().Add(-time.Hour)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cut) {
			os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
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
