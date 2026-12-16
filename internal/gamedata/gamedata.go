package gamedata

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is the trade2 data API root.
const DefaultBaseURL = "https://www.pathofexile.com/api/trade2/data"

const (
	leaguesMaxAge = 6 * time.Hour
	// leaguesRefreshTimeout bounds the background refresh of an old league
	// list (Leagues).
	leaguesRefreshTimeout = 20 * time.Second
	staticMaxAge          = 24 * time.Hour
	// lazyLoadTimeout bounds the implicit static-data load done by ExchangeID and
	// CurrencyName, which take no context; after a failure they use the built-in
	// fallback for lazyRetryAfter instead of blocking every lookup on the network.
	lazyLoadTimeout = 15 * time.Second
	lazyRetryAfter  = time.Minute
)

// League is one trade league from /api/trade2/data/leagues.
type League struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Data gives access to cached game data (leagues, static exchange ids, item categories).
// It is safe for concurrent use. Responses are cached on disk under CacheDir/data/.
type Data struct {
	CacheDir string // e.g. ~/.cache/pricerth

	BaseURL    string       // trade2 data API root; "" means DefaultBaseURL (tests point it at httptest)
	UserAgent  string       // "" means DefaultUserAgent
	HTTPClient *http.Client // nil means a client with a 20 s timeout

	mu             sync.Mutex
	leagues        []League
	static         *staticTable   // nil until loaded
	staticFailedAt time.Time      // last failed static load
	refresh        sync.WaitGroup // background refreshes of an old league list (tests wait on it)
}

// staticTable is the name<->id index built from /api/trade2/data/static.
type staticTable struct {
	byName      map[string]string // exact text -> id
	byLowerName map[string]string // lower-cased text -> id
	byID        map[string]string // id -> text
	categoryOf  map[string]string // id -> static category id, e.g. "Currency"
}

// New returns a Data using cacheDir for its disk cache.
func New(cacheDir string) *Data { return &Data{CacheDir: cacheDir} }

// Leagues returns the current trade leagues. A cached list is used at once, whatever its age, so
// the league never delays the overlay; one older than leaguesMaxAge is refreshed in the
// background (written atomically) and serves the next check. Only without a cached list is it
// fetched first.
func (d *Data) Leagues(ctx context.Context) ([]League, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.leagues != nil {
		return d.leagues, nil
	}
	if path := d.cachePath("leagues"); path != "" {
		if b, fi, err := readCache(path); err == nil {
			if leagues, err := parseLeagues(b); err == nil {
				d.leagues = leagues
				if time.Since(fi.ModTime()) >= leaguesMaxAge {
					d.refresh.Add(1)
					go d.refreshLeagues()
				}
				return d.leagues, nil
			}
		}
	}
	body, err := d.fetch(ctx, "leagues", leaguesMaxAge)
	if err != nil {
		return nil, err
	}
	leagues, err := parseLeagues(body)
	if err != nil {
		return nil, err
	}
	d.leagues = leagues
	return d.leagues, nil
}

// refreshLeagues fetches the league list into the disk cache (CachedGet
// writes it atomically; on failure the old file stays).
func (d *Data) refreshLeagues() {
	defer d.refresh.Done()
	ctx, cancel := context.WithTimeout(context.Background(), leaguesRefreshTimeout)
	defer cancel()
	_, _ = d.fetch(ctx, "leagues", 0)
}

func parseLeagues(body []byte) ([]League, error) {
	var resp struct {
		Result []League `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	return resp.Result, nil
}

// DefaultLeague returns the current softcore challenge league: the first league
// that is not Standard, Hardcore, HC* or SSF. It returns "Standard" if no league
// qualifies.
func (d *Data) DefaultLeague(ctx context.Context) (string, error) {
	leagues, err := d.Leagues(ctx)
	if err != nil {
		return "", err
	}
	return pickDefaultLeague(leagues), nil
}

func pickDefaultLeague(leagues []League) string {
	for _, l := range leagues {
		id := l.ID
		switch {
		case id == "Standard", id == "Hardcore":
		case strings.HasPrefix(id, "HC "):
		case strings.Contains(id, "SSF"):
		default:
			return id
		}
	}
	return "Standard"
}

// LoadStatic loads the static exchange ids (cached; refreshed every 24h). ExchangeID
// and CurrencyName call it implicitly; call it first to control the context.
func (d *Data) LoadStatic(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.loadStaticLocked(ctx)
}

func (d *Data) loadStaticLocked(ctx context.Context) error {
	if d.static != nil {
		return nil
	}
	body, err := d.fetch(ctx, "static", staticMaxAge)
	if err != nil {
		d.staticFailedAt = time.Now()
		return err
	}
	var resp struct {
		Result []struct {
			ID      string `json:"id"`
			Entries []struct {
				ID   string `json:"id"`
				Text string `json:"text"`
			} `json:"entries"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		d.staticFailedAt = time.Now()
		return err
	}
	t := newStaticTable()
	for _, cat := range resp.Result {
		for _, e := range cat.Entries {
			if e.ID == "sep" || e.ID == "" || e.Text == "" {
				continue
			}
			t.add(cat.ID, e.ID, e.Text)
		}
	}
	d.static = t
	return nil
}

func newStaticTable() *staticTable {
	return &staticTable{byName: map[string]string{}, byLowerName: map[string]string{}, byID: map[string]string{}, categoryOf: map[string]string{}}
}

func (t *staticTable) add(category, id, text string) {
	if _, ok := t.categoryOf[id]; !ok {
		t.categoryOf[id] = category
	}
	if _, ok := t.byName[text]; !ok {
		t.byName[text] = id
	}
	if lower := strings.ToLower(text); t.byLowerName[lower] == "" {
		t.byLowerName[lower] = id
	}
	if _, ok := t.byID[id]; !ok {
		t.byID[id] = text
	}
}

// fallbackStatic covers the currencies pricing needs when /data/static is unreachable.
var fallbackStatic = func() *staticTable {
	t := newStaticTable()
	t.add("Currency", "exalted", "Exalted Orb")
	t.add("Currency", "divine", "Divine Orb")
	t.add("Currency", "chaos", "Chaos Orb")
	return t
}()

// staticTable returns the loaded table, loading it lazily; the built-in fallback
// if loading fails.
func (d *Data) staticTable() *staticTable {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.static == nil && time.Since(d.staticFailedAt) < lazyRetryAfter {
		return fallbackStatic
	}
	ctx, cancel := context.WithTimeout(context.Background(), lazyLoadTimeout)
	defer cancel()
	if err := d.loadStaticLocked(ctx); err != nil {
		return fallbackStatic
	}
	return d.static
}

// ExchangeID maps a currency-like item name (e.g. "Exalted Orb", "Omen of Refreshment")
// to its bulk-exchange id from /api/trade2/data/static (e.g. "exalted").
// Exact names win; otherwise the match is case-insensitive.
func (d *Data) ExchangeID(name string) (string, bool) {
	t := d.staticTable()
	if id, ok := t.byName[name]; ok {
		return id, true
	}
	if id, ok := t.byLowerName[strings.ToLower(name)]; ok {
		return id, true
	}
	return "", false
}

// CurrencyName maps an exchange id back to its display name (e.g. "exalted" -> "Exalted Orb").
// Unknown ids are returned unchanged.
func (d *Data) CurrencyName(id string) string {
	if text, ok := d.staticTable().byID[id]; ok {
		return text
	}
	return id
}

// ExchangeCategory returns the /api/trade2/data/static category an exchange id is
// listed under (e.g. "exalted" -> "Currency", "omen-of-refreshment" -> "Ritual",
// "greater-essence-of-command" -> "Essences"); "" if unknown.
func (d *Data) ExchangeCategory(id string) string {
	return d.staticTable().categoryOf[id]
}

// Category maps an "Item Class:" value (e.g. "Helmets") to a trade category option
// (e.g. "armour.helmet"); "" if unknown.
func (d *Data) Category(itemClass string) string { return ClassCategory(itemClass) }

// fetch returns the body of BaseURL/<endpoint>, cached as CacheDir/data/<endpoint>.json.
func (d *Data) fetch(ctx context.Context, endpoint string, maxAge time.Duration) ([]byte, error) {
	base := d.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return CachedGet(ctx, d.HTTPClient, d.UserAgent, strings.TrimRight(base, "/")+"/"+endpoint, d.cachePath(endpoint), maxAge)
}

// cachePath is endpoint's disk cache file; "" without a cache directory.
func (d *Data) cachePath(endpoint string) string {
	if d.CacheDir == "" {
		return ""
	}
	return filepath.Join(d.CacheDir, "data", endpoint+".json")
}
