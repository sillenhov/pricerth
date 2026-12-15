package gamedata

// CONTRACT FILE — shared by the datamining and backend workers.
// Owner: datamining. Functions and fields may be ADDED. Do not rename or remove
// anything here without telling the controller.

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
	staticMaxAge  = 24 * time.Hour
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
	static         *staticTable // nil until loaded
	staticFailedAt time.Time    // last failed static load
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

// Leagues returns the current trade leagues (cached; refreshed every 6h).
func (d *Data) Leagues(ctx context.Context) ([]League, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.leagues != nil {
		return d.leagues, nil
	}
	body, err := d.fetch(ctx, "leagues", leaguesMaxAge)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result []League `json:"result"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	d.leagues = resp.Result
	return d.leagues, nil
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
	cachePath := ""
	if d.CacheDir != "" {
		cachePath = filepath.Join(d.CacheDir, "data", endpoint+".json")
	}
	return CachedGet(ctx, d.HTTPClient, d.UserAgent, strings.TrimRight(base, "/")+"/"+endpoint, cachePath, maxAge)
}
