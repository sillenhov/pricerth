package stats

// CONTRACT FILE — shared by the datamining and backend workers.
// Owner: datamining. Fields and methods may be ADDED. Do not rename or remove
// anything here without telling the controller.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
)

// UserAgent is sent on stat data requests. The backend may overwrite it at startup
// with the configured User-Agent.
var UserAgent = "pricerth/2.0 (PoE2 price checker for Linux)"

// statsURL is a variable so tests can point it at httptest.
var statsURL = gamedata.DefaultBaseURL + "/stats"

const (
	statsMaxAge = 24 * time.Hour
	loadTimeout = 30 * time.Second
)

// Match is the result of matching one parser.Mod to a trade stat.
type Match struct {
	ID       string    // trade stat id exactly as listed, e.g. "explicit.stat_3299347043" or, for an option stat, "enchant.stat_2954116742|57190"
	Category string    // id prefix actually used, e.g. "explicit" (may differ from Mod.Type after fallback)
	Text     string    // the stat's template text from the API, e.g. "# to maximum Life"
	Value    float64   // the value to filter on (average of a "# to #" pair; negated for reduced<->increased)
	Values   []float64 // all extracted values, in order
	Option   int       // option of an option stat (the N of an "id|N" ID, or an old-style option block's option, whose ID has no suffix); 0 if not an option stat
	Negated  bool      // value was negated because the item said "reduced" where the stat says "increased" (or similar)
}

// Matcher maps item mods to trade stats. *Index implements it; the backend depends
// only on this interface so it can be tested with a fake.
type Matcher interface {
	Match(m parser.Mod) (Match, bool)
}

// Index is the loaded stat index. Build it with Load or LoadFile; a nil or empty
// Index matches nothing.
type Index struct {
	n    int
	cats map[string]*categoryIndex // by stat category, e.g. "explicit", "rune"
	ids  map[string]bool           // every listed stat id
}

// ExplicitMapper maps the id of a stat of another category (fractured,
// desecrated, crafted, ...) to the explicit stat with the same number, which
// finds the same mod whatever its source. *Index implements it.
type ExplicitMapper interface {
	ExplicitID(id string) (string, bool)
}

// ExplicitID returns the explicit-category stat id for id ("desecrated.stat_1"
// → "explicit.stat_1", option suffix kept) when the stat list has it.
func (ix *Index) ExplicitID(id string) (string, bool) {
	if ix == nil {
		return "", false
	}
	_, rest, ok := strings.Cut(id, ".")
	if !ok {
		return "", false
	}
	e := "explicit." + rest
	return e, ix.ids[e]
}

// Load is LoadContext with a 30 s timeout.
func Load(cacheDir string) (*Index, error) {
	ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
	defer cancel()
	return LoadContext(ctx, cacheDir)
}

// LoadContext loads the stat index from the disk cache (cacheDir/data/stats.json,
// max age 24h) or from https://www.pathofexile.com/api/trade2/data/stats; the
// download is bounded by ctx. A stale cache is used when the download fails. An
// empty cacheDir disables the disk cache. On error the returned Index is empty
// (it matches nothing) but usable, never nil.
func LoadContext(ctx context.Context, cacheDir string) (*Index, error) {
	cachePath := ""
	if cacheDir != "" {
		cachePath = filepath.Join(cacheDir, "data", "stats.json")
	}
	body, err := gamedata.CachedGet(ctx, nil, UserAgent, statsURL, cachePath, statsMaxAge)
	if err != nil {
		return &Index{}, fmt.Errorf("load trade stats: %w", err)
	}
	ix, err := parseIndex(body)
	if err != nil {
		return &Index{}, fmt.Errorf("load trade stats: %w", err)
	}
	return ix, nil
}

// LoadFile builds the index from a saved /api/trade2/data/stats response
// (e.g. internal/gamedata/testdata/stats.json).
func LoadFile(path string) (*Index, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseIndex(b)
}

// Len returns the number of loaded stats (an option stat counts once per option).
func (ix *Index) Len() int {
	if ix == nil {
		return 0
	}
	return ix.n
}

// Match implements Matcher. It looks the mod up in its own category first
// (Mod.Type: implicit, fractured, desecrated, crafted, rune, enchant, skill) and
// falls back to explicit; relic mods try the sanctum category first. Within a
// category it tries the exact text, then singular/plural variants, then the text
// with increased<->reduced and more<->less swapped (negating the values);
// "an additional" reads as the value 1. Among identical templates it prefers
// the variant for the kind of item named by Mod.ItemClass: "(Local)" for the
// item's own defences (armour) or attack properties (weapons), "(Charm)",
// "(Flask)" and "(Jewel)" on those items; otherwise the first generic one.
func (ix *Index) Match(m parser.Mod) (Match, bool) {
	if ix == nil || len(ix.cats) == 0 {
		return Match{}, false
	}
	return ix.match(m)
}
