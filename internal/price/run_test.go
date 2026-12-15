package price

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/sources"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

const testLeague = "Conquerors of Wraeclast"

// ---- fakes -----------------------------------------------------------------------

type fakeLookup struct{}

func (fakeLookup) ExchangeID(name string) (string, bool) {
	// "Ancient Trinket" is an exchange item whose name and class give the
	// poe.ninja probe no hint; only its static category finds it.
	id, ok := map[string]string{"Divine Orb": "divine", "Exalted Orb": "exalted", "Chaos Orb": "chaos", "Orb of Augmentation": "aug", "Ancient Trinket": "omen-of-the-ancients"}[name]
	return id, ok
}

func (fakeLookup) ExchangeCategory(id string) string {
	return map[string]string{"divine": "Currency", "exalted": "Currency", "chaos": "Currency", "aug": "Currency", "omen-of-the-ancients": "Ritual"}[id]
}

func (fakeLookup) CurrencyName(id string) string {
	return map[string]string{"alch": "Orb of Alchemy", "chaos": "Chaos Orb", "exalted": "Exalted Orb", "divine": "Divine Orb"}[id]
}

func (fakeLookup) Category(class string) string {
	return map[string]string{"Helmets": "armour.helmet"}[class]
}

type fakeMatcher map[string]stats.Match

func (f fakeMatcher) Match(m parser.Mod) (stats.Match, bool) {
	r, ok := f[m.Text]
	return r, ok
}

var helmetMatcher = fakeMatcher{
	"19% increased Rarity of Items found": {ID: "explicit.stat_3917489142", Category: "explicit", Value: 19},
	"+82 to Armour":                       {ID: "explicit.stat_809229260", Category: "explicit", Value: 82},
	"+35% to Fire Resistance":             {ID: "explicit.stat_3372524247", Category: "explicit", Value: 35},
}

func rareHelmet() *parser.Item {
	return &parser.Item{
		Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, Name: "Gale Halo", BaseType: "Archon Crown", ItemLevel: 74,
		Mods: []parser.Mod{
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: "19% increased Rarity of Items found"},
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 2, Text: "+82 to Armour"},
			{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 3, Text: "+35% to Fire Resistance"},
		},
	}
}

func currency(name string) *parser.Item {
	return &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: name, StackSize: 1}
}

// fakeAPI stands in for www.pathofexile.com, poe.ninja and api.poe2scout.com.
type fakeAPI struct {
	t   *testing.T
	srv *httptest.Server

	mu         sync.Mutex
	calls      map[string]int // "search", "fetch", "exchange", "ninja", "scout"
	searchBody []byte
	cookies    map[string]string // host → POESESSID seen
	prices     []trade.Price     // trade listings, cheapest first
	stacks     []int             // stack size per listing (0 = not stackable)
	sellers    []string          // seller account per listing ("" = none)
	indexed    []string          // RFC 3339 indexed time per listing ("" = none)
	items      []map[string]any  // extra item fields per listing (name, explicitMods, ...)
	// Item searches are "strict" or "relaxed" (no name and no type).
	searches      []string             // "<kind>/<status>" of each search, in order
	relaxedBody   []byte               // body of the last relaxed search
	relaxedPrices []trade.Price        // listings of relaxed searches
	relaxedErr    int                  // HTTP status to fail relaxed searches with
	empty         map[string]bool      // "<kind>/<status>" searches that find nothing
	ninjaTypes    []string             // overview type of each poe.ninja request
	offers        map[string][]float64 // exchange: exalted paid per unit, by wanted id
	searchErr     int                  // HTTP status to fail search with (0 = ok)
	exchangeErr   int
	ninjaDown     bool
	scoutDown     bool
}

func testdataFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{t: t, calls: map[string]int{}, cookies: map[string]string{}}
	ninjaCur := testdataFile(t, "../sources/testdata/ninja_currency.json")
	ninjaWeapons := testdataFile(t, "../sources/testdata/ninja_uniqueweapons.json")
	scoutLeagues := testdataFile(t, "../sources/testdata/scout_leagues.json")
	scoutDivine := testdataFile(t, "../sources/testdata/scout_currency_divine.json")
	exDivine := testdataFile(t, "../trade/testdata/exchange_exalted_divine.json")
	const ritual = `{"core":{"items":[],"rates":{"exalted":68.14,"chaos":16.55},"primary":"divine"},
		"lines":[{"id":"omen-of-the-ancients","primaryValue":2.5,"volumePrimaryValue":40}],
		"items":[{"id":"omen-of-the-ancients","name":"Omen of the Ancients","category":"Omen","detailsId":"omen-of-the-ancients"}]}`

	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Header.Get("X-Test-Host")
		f.mu.Lock()
		if c, err := r.Cookie("POESESSID"); err == nil {
			f.cookies[host] = c.Value
		}
		f.mu.Unlock()
		p := r.URL.Path
		switch {
		case host == "www.pathofexile.com" && strings.HasPrefix(p, "/api/trade2/search/poe2/"):
			body, _ := io.ReadAll(r.Body)
			var req trade.SearchRequest
			json.Unmarshal(body, &req)
			st := ""
			if req.Query.Status != nil {
				st = req.Query.Status.Option
			}
			kind := "strict"
			if req.Query.Type == "" && req.Query.Name == "" {
				kind = "relaxed"
			}
			key := kind + "/" + st
			f.mu.Lock()
			f.calls["search"]++
			if len(f.searches) == 0 {
				f.searchBody = body
			}
			f.searches = append(f.searches, key)
			status, n, prefix := f.searchErr, len(f.prices), "id"
			if kind == "relaxed" {
				f.relaxedBody = body
				n, prefix = len(f.relaxedPrices), "rx"
				if f.relaxedErr != 0 {
					status = f.relaxedErr
				}
			}
			empty := f.empty[key]
			f.mu.Unlock()
			if status != 0 {
				w.WriteHeader(status)
				io.WriteString(w, `{"error":{"code":2,"message":"Invalid query"}}`)
				return
			}
			id := map[string]string{"strict/securable": "Q1", "strict/available": "Q2", "relaxed/securable": "R1", "relaxed/available": "R2"}[key]
			if empty || n == 0 {
				json.NewEncoder(w).Encode(map[string]any{"id": id, "result": []string{}, "total": 0})
				return
			}
			ids := make([]string, n)
			for i := range ids {
				ids[i] = fmt.Sprintf("%s%02d", prefix, i)
			}
			json.NewEncoder(w).Encode(map[string]any{"id": id, "result": ids, "total": n + 100})
		case host == "www.pathofexile.com" && strings.HasPrefix(p, "/api/trade2/fetch/"):
			f.mu.Lock()
			f.calls["fetch"]++
			prices, stacks, relaxedPrices := f.prices, f.stacks, f.relaxedPrices
			sellers, indexed, items := f.sellers, f.indexed, f.items
			f.mu.Unlock()
			var out []map[string]any
			for _, id := range strings.Split(strings.TrimPrefix(p, "/api/trade2/fetch/"), ",") {
				var i int
				prices := prices
				if strings.HasPrefix(id, "rx") {
					prices, stacks = relaxedPrices, nil
				}
				fmt.Sscanf(id[2:], "%d", &i)
				item := map[string]any{}
				if i < len(stacks) && stacks[i] > 0 {
					item["stackSize"] = stacks[i]
				}
				if !strings.HasPrefix(id, "rx") && i < len(items) {
					for k, v := range items[i] {
						item[k] = v
					}
				}
				lst := map[string]any{"price": prices[i]}
				if !strings.HasPrefix(id, "rx") {
					if i < len(sellers) && sellers[i] != "" {
						lst["account"] = map[string]any{"name": sellers[i]}
					}
					if i < len(indexed) && indexed[i] != "" {
						lst["indexed"] = indexed[i]
					}
				}
				out = append(out, map[string]any{"id": id, "listing": lst, "item": item})
			}
			json.NewEncoder(w).Encode(map[string]any{"result": out})
		case host == "www.pathofexile.com" && strings.HasPrefix(p, "/api/trade2/exchange/poe2/"):
			var req trade.ExchangeRequest
			json.NewDecoder(r.Body).Decode(&req)
			f.mu.Lock()
			f.calls["exchange"]++
			status := f.exchangeErr
			f.mu.Unlock()
			if status != 0 {
				w.WriteHeader(status)
				return
			}
			if req.Query.Have[0] == "exalted" && req.Query.Want[0] == "divine" {
				w.Write(exDivine)
				return
			}
			f.mu.Lock()
			prices := f.offers[req.Query.Want[0]]
			f.mu.Unlock()
			if len(prices) > 0 {
				res := map[string]any{}
				for i, p := range prices {
					id := fmt.Sprintf("x%02d", i)
					res[id] = map[string]any{"id": id, "listing": map[string]any{"indexed": "2026-12-13T00:00:00Z", "account": map[string]any{"name": fmt.Sprintf("seller%02d", i)},
						"offers": []any{map[string]any{"exchange": map[string]any{"currency": "exalted", "amount": p},
							"item": map[string]any{"currency": req.Query.Want[0], "amount": 1, "stock": 10}}}}}
				}
				json.NewEncoder(w).Encode(map[string]any{"id": "E1", "total": len(prices), "result": res})
				return
			}
			io.WriteString(w, `{"id":"E0","total":0,"result":[]}`)
		case host == "poe.ninja":
			typ := r.URL.Query().Get("type")
			f.mu.Lock()
			f.calls["ninja"]++
			f.ninjaTypes = append(f.ninjaTypes, typ)
			down := f.ninjaDown
			f.mu.Unlock()
			switch {
			case down:
				w.WriteHeader(http.StatusServiceUnavailable)
			case typ == "Currency":
				w.Write(ninjaCur)
			case typ == "Ritual":
				io.WriteString(w, ritual)
			case typ == "UniqueWeapons":
				w.Write(ninjaWeapons)
			default:
				io.WriteString(w, `{"core":{"items":[],"rates":{"exalted":68.14,"chaos":16.55},"primary":"divine"},"lines":[],"items":[]}`)
			}
		case host == "api.poe2scout.com":
			f.mu.Lock()
			f.calls["scout"]++
			down := f.scoutDown
			f.mu.Unlock()
			switch {
			case down:
				w.WriteHeader(http.StatusServiceUnavailable)
			case p == "/poe2/Leagues":
				w.Write(scoutLeagues)
			case p == "/poe2/Leagues/"+testLeague+"/Currencies/divine":
				w.Write(scoutDivine)
			case p == "/poe2/Leagues/"+testLeague+"/Currencies/ByCategory":
				io.WriteString(w, `{"Items":[]}`)
			default:
				http.NotFound(w, r)
			}
		default:
			t.Errorf("unexpected request %s %s%s", r.Method, host, p)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) count(k string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[k]
}

// rewrite sends every request to the fake server, remembering the real host.
type rewrite struct {
	target *url.URL
	rt     http.RoundTripper
}

func (rw rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("X-Test-Host", req.URL.Host)
	r.URL.Scheme, r.URL.Host, r.Host = rw.target.Scheme, rw.target.Host, rw.target.Host
	return rw.rt.RoundTrip(r)
}

func (f *fakeAPI) deps(t *testing.T, cacheDir string) Deps {
	u, _ := url.Parse(f.srv.URL)
	return Deps{
		Stats:      helmetMatcher,
		GameLookup: fakeLookup{},
		HTTP:       &http.Client{Transport: rewrite{target: u, rt: f.srv.Client().Transport}, Timeout: 5 * time.Second},
		CacheDir:   cacheDir,
		UserAgent:  "pricerth-test",
		POESESSID:  "secret-session",
	}
}

func opts() Options { return Options{League: testLeague, Timeout: 5 * time.Second} }

func collect(t *testing.T, fn func(chan<- Update) *Result) (*Result, []Update) {
	t.Helper()
	ch := make(chan Update, 16)
	res := fn(ch)
	close(ch)
	var ups []Update
	for u := range ch {
		ups = append(ups, u)
	}
	return res, ups
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

func ex(v float64) trade.Price  { return trade.Price{Type: "~b/o", Amount: v, Currency: "exalted"} }
func div(v float64) trade.Price { return trade.Price{Type: "~b/o", Amount: v, Currency: "divine"} }

// ---- tests -----------------------------------------------------------------------

func TestRunRareFromTrade(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{ex(1), ex(60), ex(65), div(1), ex(70), div(1.1), ex(72), ex(75), ex(80), div(1.2), div(2), div(3)}
	deps := api.deps(t, t.TempDir())
	item := rareHelmet()

	res, ups := collect(t, func(ch chan<- Update) *Result { return Run(context.Background(), item, opts(), deps, ch) })

	// Listings in divines (68.14 exalted per divine): the 1-exalted bait is
	// dropped; the estimate is the median of the cheapest 10 remaining.
	const e = 68.14
	window := []float64{60 / e, 65 / e, 1, 70 / e, 72 / e, 1.1, 75 / e, 80 / e, 1.2, 2}
	want := (window[4] + window[5]) / 2
	if res.Headline.Unit != UnitDivine || !near(res.Headline.Value, want) || res.HeadlineSource != SourceTrade {
		t.Fatalf("headline = %+v from %q, want %.4f divine from trade", res.Headline, res.HeadlineSource, want)
	}
	if !near(res.Low.Value, 60/e) || res.High.Value != 2 || res.Confidence != ConfidenceHigh || res.Listings != 10 {
		t.Errorf("low/high/conf = %v %v %v", res.Low, res.High, res.Confidence)
	}
	if len(res.Sources) != 1 || len(ups) != 1 || ups[0].Source.Source != SourceTrade {
		t.Fatalf("sources = %+v, updates = %+v", res.Sources, ups)
	}
	s := res.Sources[0]
	// 6 of the 10 listings in the window are in exalted; the headline is in divine.
	if s.Listings != 10 || s.Total != 112 || s.Note != "1 bait listing ignored; mostly listed at 60–80 Exalted Orb" || s.Elapsed <= 0 {
		t.Errorf("trade source = %+v", s)
	}
	if res.TradeURL != trade.SearchURL(testLeague, "Q1") || s.URL != res.TradeURL {
		t.Errorf("trade url = %q", res.TradeURL)
	}
	if res.Rates != (Rates{ExaltedPerDivine: 68.14, ChaosPerDivine: 16.55, Source: SourceNinja}) {
		t.Errorf("rates = %+v", res.Rates)
	}
	if api.count("search") != 1 || api.count("fetch") != 2 || api.count("ninja") != 1 || api.count("exchange") != 0 {
		t.Errorf("calls = %v", api.calls)
	}
	// The search body is exactly BuildQuery's query.
	plan := trade.BuildQuery(item, helmetMatcher, fakeLookup{})
	wantBody, _ := json.Marshal(plan.Search)
	if strings.TrimSpace(string(api.searchBody)) != string(wantBody) {
		t.Errorf("search body\n got %s\nwant %s", api.searchBody, wantBody)
	}
	// POESESSID goes to the trade API only.
	if api.cookies["www.pathofexile.com"] != "secret-session" || api.cookies["poe.ninja"] != "" {
		t.Errorf("cookies = %v", api.cookies)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func kaomsHeart() *parser.Item {
	return &parser.Item{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kaom's Heart", BaseType: "Conqueror Plate", ItemLevel: 80}
}

// Item searches are instant-buyout only: nothing falls back to "available".
func TestRunNoAvailableFallback(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(1), div(1)}
	if res := Run(context.Background(), kaomsHeart(), opts(), api.deps(t, t.TempDir()), nil); res.Sources[0].Note != "" {
		t.Errorf("note with securable listings = %q", res.Sources[0].Note)
	}
	if got := strings.Join(api.searches, ","); got != "strict/securable" {
		t.Fatalf("searches = %s, want one securable search", got)
	}

	api = newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(1), div(1)}
	api.empty = map[string]bool{"strict/securable": true}
	res := Run(context.Background(), kaomsHeart(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	if !s.Estimate.IsZero() || s.Note != "no instant-buyout listings" || len(s.Entries) != 0 {
		t.Errorf("source = %+v", s)
	}
	for _, key := range api.searches {
		if strings.HasSuffix(key, "/available") {
			t.Errorf("searches = %v, want no available search", api.searches)
		}
	}
}

func TestRunRelaxedSecurableOnly(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(5)}
	api.empty = map[string]bool{"strict/securable": true, "relaxed/securable": true}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	if got := strings.Join(api.searches, ","); got != "strict/securable,relaxed/securable" {
		t.Errorf("searches = %s, want securable only", got)
	}
	if s := res.Sources[0]; s.Note != "no instant-buyout listings" || !s.Estimate.IsZero() || res.TradeURL != trade.SearchURL(testLeague, "Q1") {
		t.Errorf("source %+v, url %q", s, res.TradeURL)
	}
}

// A result cached by the previous version after the "available" fallback is not used.
func TestRunIgnoresCachedAvailable(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(2), div(2), div(2)}
	dir := t.TempDir()
	plan := trade.BuildQuery(kaomsHeart(), nil, fakeLookup{})
	rc := newResultCache(dir, nil)
	rc.put(cacheKey("search", testLeague, plan.Search), &queryResult{
		Saved: time.Now(), QueryID: "OLD", Status: "available", Total: 3,
		Listings: []listing{{Amount: 1, Currency: "divine"}, {Amount: 1, Currency: "divine"}, {Amount: 1, Currency: "divine"}},
	})
	res := Run(context.Background(), kaomsHeart(), opts(), api.deps(t, dir), nil)
	if got := strings.Join(api.searches, ","); got != "strict/securable" {
		t.Errorf("searches = %s, want a fresh securable search", got)
	}
	if res.Headline != (Amount{Value: 2, Unit: UnitDivine}) {
		t.Errorf("headline = %v, want 2 divine from the fresh search", res.Headline)
	}
}

func repeat(n int, p trade.Price) []trade.Price {
	out := make([]trade.Price, n)
	for i := range out {
		out[i] = p
	}
	return out
}

// hasWarning reports whether res carries warning w exactly once.
func hasWarning(res *Result, w string) bool {
	n := 0
	for _, x := range res.Warnings {
		if x == w {
			n++
		}
	}
	return n == 1
}

// A rare whose strict search finds too few listings gets one relaxed search.
// Its price comes from similar items: always low confidence, a warning, the
// exact matches in the note, and the trade link opens the exact matches.
func TestRunRelaxedSearch(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(5)}
	api.relaxedPrices = repeat(9, div(2))
	dir := t.TempDir()
	for i := 0; i < 2; i++ { // the second run comes from the result cache
		res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
		s := res.Sources[0]
		if res.Headline != (Amount{Value: 2, Unit: UnitDivine}) || res.HeadlineSource != SourceTrade || s.Listings != 9 {
			t.Fatalf("run %d: headline %v from %q, source %+v", i, res.Headline, res.HeadlineSource, s)
		}
		// 9 listings would be high; similar items are always low.
		if res.Confidence != ConfidenceLow || s.Confidence != ConfidenceLow {
			t.Errorf("run %d: confidence %s / %s, want low", i, res.Confidence, s.Confidence)
		}
		if want := relaxedNote + "; exact match: 1 at ~5.00 divine"; s.Note != want {
			t.Errorf("run %d: note = %q, want %q", i, s.Note, want)
		}
		if res.TradeURL != trade.SearchURL(testLeague, "Q1") || s.URL != res.TradeURL {
			t.Errorf("run %d: trade url = %q, source url %q, want the strict search", i, res.TradeURL, s.URL)
		}
		if !hasWarning(res, relaxedWarning) {
			t.Errorf("run %d: warnings = %q, want %q once", i, res.Warnings, relaxedWarning)
		}
	}
	if got := strings.Join(api.searches, ","); got != "strict/securable,relaxed/securable" {
		t.Errorf("searches = %s", got)
	}
	// The relaxed query is the plan's: no base type, category kept.
	plan := trade.BuildQuery(rareHelmet(), helmetMatcher, fakeLookup{})
	want, _ := json.Marshal(plan.Relaxed)
	if strings.TrimSpace(string(api.relaxedBody)) != string(want) || strings.Contains(string(want), `"type":"Archon Crown"`) ||
		!strings.Contains(string(want), `"category":{"option":"armour.helmet"}`) {
		t.Errorf("relaxed body\n got %s\nwant %s", api.relaxedBody, want)
	}
	// Strict and relaxed results are cached separately.
	if files, _ := filepath.Glob(filepath.Join(dir, "results", "*.json")); len(files) != 2 {
		t.Errorf("result files = %v", files)
	}
}

// Several exact matches are summarised in the display unit (here exalted:
// 60 exalted ≈ 0.88 divine is shown in exalted).
func TestRunRelaxedSearchExactMatchesNote(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{ex(50), ex(70)}
	api.relaxedPrices = repeat(9, ex(20))
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	if want := relaxedNote + "; exact matches: 2 at ~60.0 exalted"; s.Note != want {
		t.Errorf("note = %q, want %q", s.Note, want)
	}
	if res.Headline.Unit != UnitExalted || !near(res.Headline.Value, 20) || res.Confidence != ConfidenceLow ||
		res.TradeURL != trade.SearchURL(testLeague, "Q1") || !hasWarning(res, relaxedWarning) {
		t.Errorf("headline %v (%s), url %q, warnings %q", res.Headline, res.Confidence, res.TradeURL, res.Warnings)
	}
}

func TestRunRelaxedSearchNotBetter(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(5), div(6)}
	api.relaxedPrices = []trade.Price{div(2), div(2)}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	if s.Listings != 2 || s.Note != "" || res.TradeURL != trade.SearchURL(testLeague, "Q1") || res.Headline != (Amount{Value: 5.5, Unit: UnitDivine}) {
		t.Errorf("headline %v, source %+v, url %q; want the strict result", res.Headline, s, res.TradeURL)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q, want none for the strict result", res.Warnings)
	}
	if got := strings.Join(api.searches, ","); got != "strict/securable,relaxed/securable" {
		t.Errorf("searches = %s", got)
	}
}

func TestRunRelaxedSearchFails(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(5)}
	api.relaxedErr = http.StatusBadRequest
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	if s.Err != nil || s.Listings != 1 || s.Note != "relaxed search: query rejected: Invalid query" || res.TradeURL != trade.SearchURL(testLeague, "Q1") {
		t.Errorf("source %+v, url %q", s, res.TradeURL)
	}
}

// The relaxed retry only runs if the search limiter can grant it right away:
// waiting for it would eat the budget the next price check needs.
func TestRunRelaxedSearchSkippedWhenRateLimited(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(5)}
	api.relaxedPrices = repeat(9, div(2))
	dir := t.TempDir()
	// Another pricerth process used 3 of the 4 searches allowed per 10 s; the
	// strict search takes the last one.
	other := trade.NewLimiter(dir, nil)
	for i := 0; i < 3; i++ {
		if err := other.Acquire(context.Background(), trade.PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
	s := res.Sources[0]
	if got := strings.Join(api.searches, ","); got != "strict/securable" {
		t.Errorf("searches = %s", got)
	}
	if s.Err != nil || s.Listings != 1 || s.Note != relaxedSkippedNote || res.Headline != (Amount{Value: 5, Unit: UnitDivine}) ||
		res.TradeURL != trade.SearchURL(testLeague, "Q1") {
		t.Errorf("source %+v, headline %v, url %q", s, res.Headline, res.TradeURL)
	}
}

// A cached relaxed result needs no search, so it is used even when the
// limiter has no budget left.
func TestRunRelaxedSearchCachedWhenRateLimited(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(5)}
	api.relaxedPrices = repeat(9, div(2))
	dir := t.TempDir()
	Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
	trade.NewLimiter(dir, nil).Observe(trade.PolicySearch, http.Header{"Retry-After": {"120"}}, http.StatusTooManyRequests)
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
	if s := res.Sources[0]; s.Listings != 9 || s.Note != relaxedNote+"; exact match: 1 at ~5.00 divine" || s.Confidence != ConfidenceLow {
		t.Errorf("source %+v", s)
	}
	if got := strings.Join(api.searches, ","); got != "strict/securable,relaxed/securable" {
		t.Errorf("searches = %s", got)
	}
}

// Uniques, gems, waystones, bases without stats and exchange items are never relaxed.
func TestRunNoRelaxedSearch(t *testing.T) {
	E := parser.ModExplicit
	for name, item := range map[string]*parser.Item{
		"unique":   kaomsHeart(),
		"gem":      {Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Herald of Ice", GemLevel: 18},
		"waystone": {Class: "Waystones", Rarity: parser.RarityNormal, BaseType: "Waystone (Tier 15)", WaystoneTier: 15},
		"base":     {Class: "Helmets", Rarity: parser.RarityNormal, BaseType: "Archon Crown", ItemLevel: 82},
		"no category": {Class: "Mystery", Rarity: parser.RarityRare, BaseType: "Odd Thing", ItemLevel: 82,
			Mods: []parser.Mod{{Type: E, Tier: 1, Text: "+82 to Armour"}}},
	} {
		api := newFakeAPI(t)
		api.prices = []trade.Price{div(5)}
		api.relaxedPrices = repeat(9, div(2))
		Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
		if got := strings.Join(api.searches, ","); got != "strict/securable" {
			t.Errorf("%s: searches = %s", name, got)
		}
	}
}

func TestRunStacksPricedPerUnit(t *testing.T) {
	api := newFakeAPI(t)
	// A stackable without an exchange id is priced by trade search.
	api.prices = []trade.Price{ex(100), ex(30), ex(10), ex(55)}
	api.stacks = []int{10, 3, 0, 5}
	item := currency("Unlisted Shard")
	item.StackSize = 7
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if s := res.Sources[0]; s.Source != SourceTrade || s.Listings != 4 {
		t.Fatalf("trade source = %+v", s)
	}
	// Per unit: 10, 10, 10, 11 exalted.
	if res.Headline.Unit != UnitExalted || !near(res.Headline.Value, 10) || !near(res.High.Value, 11) {
		t.Errorf("headline = %v, high = %v; want 10 exalted per unit, high 11", res.Headline, res.High)
	}
}

func TestRunNinjaTypeFromStaticCategory(t *testing.T) {
	api := newFakeAPI(t)
	res := Run(context.Background(), currency("Ancient Trinket"), opts(), api.deps(t, t.TempDir()), nil)
	if len(res.Sources) != 2 || res.Sources[1].Source != SourceNinja || res.Headline != (Amount{Value: 2.5, Unit: UnitDivine}) {
		t.Fatalf("sources = %+v, headline %v", res.Sources, res.Headline)
	}
	// One Ritual request for the item, one Currency request for the rates.
	got := strings.Join(api.ninjaTypes, ",")
	if got != "Currency,Ritual" && got != "Ritual,Currency" {
		t.Errorf("poe.ninja types requested = %s", got)
	}
}

func TestRunReusesResultsForFiveMinutes(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(1), div(1)}
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
		if res.Headline != (Amount{Value: 1, Unit: UnitDivine}) {
			t.Fatalf("run %d headline = %v", i, res.Headline)
		}
	}
	if api.count("search") != 1 || api.count("fetch") != 1 {
		t.Errorf("calls = %v, want one search and one fetch", api.calls)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "results", "*.json")); len(files) != 1 {
		t.Errorf("result files = %v", files)
	}
}

func TestRunUnmatchedModsWarn(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1)}
	item := rareHelmet()
	item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Text: "Something new in 1.0"})
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], `1 mod not matched`) || !strings.Contains(res.Warnings[0], "Something new") {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestRunDivineOrb(t *testing.T) {
	api := newFakeAPI(t)
	res, ups := collect(t, func(ch chan<- Update) *Result {
		return Run(context.Background(), currency("Divine Orb"), opts(), api.deps(t, t.TempDir()), ch)
	})
	// The headline comes from poe.ninja (actual Currency Exchange trades,
	// 6550 divines of volume → high confidence).
	if res.Headline != (Amount{Value: 68.14, Unit: UnitExalted}) || res.Confidence != ConfidenceHigh || res.HeadlineSource != SourceNinja {
		t.Fatalf("headline = %v (%s) from %q, want poe.ninja's 68.14 exalted", res.Headline, res.Confidence, res.HeadlineSource)
	}
	if len(res.Sources) != 2 || res.Sources[0].Source != SourceExchange || res.Sources[1].Source != SourceNinja || len(ups) != 2 {
		t.Fatalf("sources = %+v", res.Sources)
	}
	// The trade-site exchange stays as its own row. Recorded exalted→divine
	// offers: 1,1 (bait),70,78,79,80,80,140,140,200,5555.
	if ex := res.Sources[0]; ex.Estimate != (Amount{Value: 80, Unit: UnitExalted}) || !near(ex.Low.Value, 70) || !near(ex.High.Value, 5555) ||
		ex.Listings != 9 || ex.Total != 11 || ex.Note != "2 bait listings ignored" {
		t.Errorf("exchange = %+v", ex)
	}
	if n := res.Sources[1]; n.Estimate != (Amount{Value: 68.14, Unit: UnitExalted}) || n.Confidence != ConfidenceHigh ||
		n.URL != "https://poe.ninja/poe2/economy/conquerorsofwraeclast/currency/divine-orb" {
		t.Errorf("ninja = %+v", n)
	}
	if !strings.HasPrefix(res.TradeURL, "https://www.pathofexile.com/trade2/exchange/poe2/Conquerors%20of%20Wraeclast/") {
		t.Errorf("trade url = %q", res.TradeURL)
	}
	if api.count("scout") != 0 || api.count("search") != 0 || api.count("exchange") != 1 {
		t.Errorf("calls = %v", api.calls)
	}
}

func TestRunExaltedOrbInverted(t *testing.T) {
	api := newFakeAPI(t)
	res := Run(context.Background(), currency("Exalted Orb"), opts(), api.deps(t, t.TempDir()), nil)
	if res.Headline != (Amount{Value: 0.01467, Unit: UnitDivine}) || res.HeadlineSource != SourceNinja {
		t.Fatalf("headline = %v from %q, want poe.ninja's", res.Headline, res.HeadlineSource)
	}
	if got := res.Headline.String(); got != "0.0147 divine" {
		t.Errorf("String() = %q", got)
	}
	ex := res.Sources[0]
	if ex.Source != SourceExchange || ex.Estimate.Unit != UnitDivine || !near(ex.Estimate.Value, 1.0/80) ||
		!near(ex.Low.Value, 1.0/5555) || !near(ex.High.Value, 1.0/70) {
		t.Errorf("exchange = %+v", ex)
	}
	if ex.Note != "2 bait listings ignored" {
		t.Errorf("inverted exchange note = %q", ex.Note)
	}
}

func TestRunUniqueFallsBackToNinja(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(45), div(60)} // too few for the trade estimate to lead
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Tidebreaker", BaseType: "Runeforged Pointed Maul", ItemLevel: 80}
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if res.Headline != (Amount{Value: 50, Unit: UnitDivine}) || res.Confidence != ConfidenceLow || res.Listings != 1 || res.HeadlineSource != SourceNinja {
		t.Fatalf("headline = %v (%s), want poe.ninja's 50 divine", res.Headline, res.Confidence)
	}
	if len(res.Sources) != 2 || res.Sources[0].Listings != 2 || res.Sources[1].Note != "Tidebreaker, Runeforged Pointed Maul" {
		t.Errorf("sources = %+v", res.Sources)
	}
	if res.TradeURL != trade.SearchURL(testLeague, "Q1") {
		t.Errorf("trade url = %q", res.TradeURL)
	}
	// With enough listings the trade estimate leads.
	api.prices = []trade.Price{div(45), div(46), div(47), div(48)}
	res = Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if res.Headline != (Amount{Value: 46.5, Unit: UnitDivine}) || res.Confidence != ConfidenceMedium || res.Listings != 4 || res.HeadlineSource != SourceTrade {
		t.Errorf("headline = %v (%s), want trade 46.5 divine", res.Headline, res.Confidence)
	}
}

func TestRunScoutWhenNinjaDisabled(t *testing.T) {
	api := newFakeAPI(t)
	o := opts()
	o.DisableNinja = true
	res := Run(context.Background(), currency("Divine Orb"), o, api.deps(t, t.TempDir()), nil)
	if api.count("ninja") != 0 {
		t.Errorf("poe.ninja called %d times", api.count("ninja"))
	}
	if len(res.Sources) != 2 || res.Sources[1].Source != SourceScout {
		t.Fatalf("sources = %+v", res.Sources)
	}
	s := res.Sources[1]
	if s.Estimate.Unit != UnitExalted || !near(s.Estimate.Value, 74.95738214652468) {
		t.Errorf("scout = %+v", s)
	}
	if res.Rates.Source != SourceScout || res.Headline != s.Estimate || res.Confidence != ConfidenceMedium || res.HeadlineSource != SourceScout {
		t.Errorf("rates = %+v headline = %v (%s), want scout's", res.Rates, res.Headline, res.Confidence)
	}
}

func TestRunExchangeHeadlineWithoutThirdParty(t *testing.T) {
	api := newFakeAPI(t)
	o := opts()
	o.DisableNinja, o.DisableScout = true, true
	res := Run(context.Background(), currency("Divine Orb"), o, api.deps(t, t.TempDir()), nil)
	if res.Headline != (Amount{Value: 80, Unit: UnitExalted}) || res.Confidence != ConfidenceHigh || res.Listings != 9 || res.HeadlineSource != SourceExchange {
		t.Errorf("headline = %v (%s, %d listings), want the exchange's 80 exalted", res.Headline, res.Confidence, res.Listings)
	}
}

func TestRunScoutWhenNinjaDown(t *testing.T) {
	api := newFakeAPI(t)
	api.ninjaDown = true
	res := Run(context.Background(), currency("Divine Orb"), opts(), api.deps(t, t.TempDir()), nil)
	if len(res.Sources) != 3 || res.Sources[1].Err == nil || res.Sources[1].Note != "HTTP 503" || res.Sources[2].Source != SourceScout {
		t.Fatalf("sources = %+v", res.Sources)
	}
}

func TestRunRateLimitedFailsFast(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1)}
	dir := t.TempDir()
	// Another pricerth process got a 429 a moment ago.
	trade.NewLimiter(dir, nil).Observe(trade.PolicySearch, http.Header{"Retry-After": {"120"}}, http.StatusTooManyRequests)

	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
	if api.count("search") != 0 {
		t.Fatalf("search was sent despite the restriction")
	}
	s := res.Sources[0]
	var rl *trade.RateLimitError
	if !errors.As(s.Err, &rl) || !strings.HasPrefix(s.Note, "rate limited, retry in 1m59s") && !strings.HasPrefix(s.Note, "rate limited, retry in 2m0s") {
		t.Errorf("trade source = %+v", s)
	}
	if !res.Headline.IsZero() || res.HeadlineSource != "" || len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "no source could price") {
		t.Errorf("result = %+v", res)
	}
	if !strings.Contains(res.TradeURL, "?q=") {
		t.Errorf("trade url should open the query: %q", res.TradeURL)
	}
}

func TestRunBadQueryNote(t *testing.T) {
	api := newFakeAPI(t)
	api.searchErr = http.StatusBadRequest
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	if s := res.Sources[0]; !errors.Is(s.Err, trade.ErrBadQuery) || s.Note != "query rejected: Invalid query" {
		t.Errorf("trade source = %+v", s)
	}
}

func TestRunRatesFromExchange(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{ex(40), ex(40), ex(40)}
	o := opts()
	o.DisableNinja, o.DisableScout = true, true
	res := Run(context.Background(), rareHelmet(), o, api.deps(t, t.TempDir()), nil)
	if res.Rates.Source != SourceExchange || res.Rates.ExaltedPerDivine != 80 {
		t.Fatalf("rates = %+v", res.Rates)
	}
	// 40 exalted = 0.5 divine → shown in exalted.
	if res.Headline != (Amount{Value: 40, Unit: UnitExalted}) {
		t.Errorf("headline = %v", res.Headline)
	}
	if api.count("ninja")+api.count("scout") != 0 || api.count("exchange") != 1 {
		t.Errorf("calls = %v", api.calls)
	}
}

func TestRunWithoutAnyRates(t *testing.T) {
	api := newFakeAPI(t)
	api.ninjaDown, api.scoutDown = true, true
	api.exchangeErr = http.StatusServiceUnavailable
	api.prices = []trade.Price{ex(30), ex(31), ex(32), div(2)}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	if res.Headline != (Amount{Value: 31, Unit: UnitExalted}) {
		t.Fatalf("headline = %v, want the exalted listings' median", res.Headline)
	}
	if !strings.Contains(res.Sources[0].Note, "no currency rates: only 3 exalted listings used") {
		t.Errorf("note = %q", res.Sources[0].Note)
	}
	found := false
	for _, w := range res.Warnings {
		found = found || strings.Contains(w, "no currency rates")
	}
	if !found {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestRunPreferUnit(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(2), div(2), div(2)}
	o := opts()
	o.PreferUnit = UnitChaos
	res := Run(context.Background(), rareHelmet(), o, api.deps(t, t.TempDir()), nil)
	if res.Headline.Unit != UnitChaos || !near(res.Headline.Value, 2*16.55) {
		t.Errorf("headline = %v", res.Headline)
	}
	o.PreferUnit = "mirror"
	res = Run(context.Background(), rareHelmet(), o, api.deps(t, t.TempDir()), nil)
	if res.Headline != (Amount{Value: 2, Unit: UnitDivine}) || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], `unknown unit "mirror"`) {
		t.Errorf("headline = %v warnings = %v", res.Headline, res.Warnings)
	}
}

func TestRunCancelled(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan *Result, 1)
	go func() { done <- Run(ctx, rareHelmet(), opts(), api.deps(t, t.TempDir()), make(chan Update)) }()
	select {
	case res := <-done:
		if len(res.Sources) != 1 || res.Sources[0].Err == nil {
			t.Errorf("sources = %+v", res.Sources)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
}

func TestRunNilItem(t *testing.T) {
	res := Run(context.Background(), nil, opts(), Deps{}, nil)
	if res == nil || len(res.Warnings) != 1 {
		t.Fatalf("res = %+v", res)
	}
}

func TestAmountString(t *testing.T) {
	for _, c := range []struct {
		a    Amount
		want string
	}{
		{Amount{}, "—"},
		{Amount{Value: 150, Unit: UnitExalted}, "150 exalted"},
		{Amount{Value: 12.34, Unit: UnitDivine}, "12.3 divine"},
		{Amount{Value: 1.5, Unit: UnitDivine}, "1.50 divine"},
		{Amount{Value: 0.25, Unit: UnitDivine}, "0.25 divine"},
		{Amount{Value: 0.01467, Unit: UnitDivine}, "0.0147 divine"},
		{Amount{Value: 0.0125, Unit: UnitDivine}, "0.0125 divine"},
		{Amount{Value: 0.05, Unit: UnitDivine}, "0.05 divine"},
		{Amount{Value: 0.0999, Unit: UnitDivine}, "0.0999 divine"},
		{Amount{Value: 0.09996, Unit: UnitDivine}, "0.1 divine"},
		{Amount{Value: 0.001234, Unit: UnitExalted}, "0.00123 exalted"},
		{Amount{Value: 0.00005, Unit: UnitDivine}, "0.00005 divine"},
		{Amount{Value: 0.000012345, Unit: UnitDivine}, "0.0000123 divine"},
		{Amount{Value: 0.000001, Unit: UnitDivine}, "0.000001 divine"},
		{Amount{Value: 3e-9, Unit: UnitDivine}, "< 0.000001 divine"},
	} {
		got := c.a.String()
		if got != c.want {
			t.Errorf("%+v.String() = %q, want %q", c.a, got, c.want)
		}
		if num := strings.TrimSuffix(got, " "+string(c.a.Unit)); strings.ContainsAny(num, "eE") {
			t.Errorf("%+v.String() = %q uses scientific notation", c.a, got)
		}
	}
}

func TestCurrencyConfidence(t *testing.T) {
	for _, c := range []struct {
		q    sources.Quote
		want Confidence
	}{
		// By volume in divines (expensive items, few units).
		{sources.Quote{Source: sources.NameNinja, Divine: 100, Volume: 250}, ConfidenceHigh},
		{sources.Quote{Source: sources.NameNinja, Divine: 100, Volume: 10}, ConfidenceHigh},
		{sources.Quote{Source: sources.NameNinja, Divine: 100, Volume: 9.99}, ConfidenceMedium},
		{sources.Quote{Source: sources.NameNinja, Divine: 1, Volume: 1}, ConfidenceMedium},
		{sources.Quote{Source: sources.NameNinja, Divine: 1, Volume: 0.99}, ConfidenceLow},
		// By units traded (cheap items): Omen of Refreshment, 19 units / 0.26 divine.
		{sources.Quote{Source: sources.NameNinja, Divine: 0.26 / 19, Volume: 0.26}, ConfidenceMedium},
		{sources.Quote{Source: sources.NameNinja, Divine: 0.01, Volume: 0.5}, ConfidenceHigh},    // 50 units
		{sources.Quote{Source: sources.NameNinja, Divine: 0.01, Volume: 0.49}, ConfidenceMedium}, // 49 units
		{sources.Quote{Source: sources.NameNinja, Divine: 0.01, Volume: 0.05}, ConfidenceMedium}, // 5 units
		{sources.Quote{Source: sources.NameNinja, Divine: 0.01, Volume: 0.04}, ConfidenceLow},    // 4 units
		// Missing volume or price.
		{sources.Quote{Source: sources.NameNinja, Divine: 0.01}, ConfidenceLow},
		{sources.Quote{Source: sources.NameNinja, Volume: 0.5}, ConfidenceLow},
		{sources.Quote{Source: sources.NameScout}, ConfidenceMedium},
	} {
		if got := currencyConfidence(&c.q); got != c.want {
			t.Errorf("%s price %v volume %v: %s, want %s", c.q.Source, c.q.Divine, c.q.Volume, got, c.want)
		}
	}
}

// Every listing at the floor price "1 alch" must not hide behind "0.64 exalted".
func TestRunMostlyListedAtFloor(t *testing.T) {
	api := newFakeAPI(t)
	alch := trade.Price{Type: "~b/o", Amount: 1, Currency: "alch"}
	api.prices = []trade.Price{alch, alch, alch, alch, alch, alch, alch, alch, alch, alch, alch, alch}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	// alch = 0.009375 divine (poe.ninja) = 0.639 exalted.
	if res.Headline.Unit != UnitExalted || !near(res.Headline.Value, 0.009375*68.14) {
		t.Fatalf("headline = %v", res.Headline)
	}
	if s.Note != "mostly listed at 1 Orb of Alchemy" {
		t.Errorf("note = %q", s.Note)
	}
}

func TestRunMostlyListedInChaos(t *testing.T) {
	api := newFakeAPI(t)
	c := func(v float64) trade.Price { return trade.Price{Type: "~b/o", Amount: v, Currency: "chaos"} }
	api.prices = []trade.Price{c(8), c(8), c(9), c(10), ex(8), ex(9)}
	item := &parser.Item{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kaom's Heart", BaseType: "Conqueror Plate", ItemLevel: 80}
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if s := res.Sources[0]; s.Source != SourceTrade || !strings.HasSuffix(s.Note, "mostly listed at 8–10 Chaos Orb") || res.Headline.Unit != UnitExalted {
		t.Errorf("headline %v, trade source = %+v", res.Headline, s)
	}
}

func TestRunExchangeMostlyListedNote(t *testing.T) {
	api := newFakeAPI(t)
	// 150–170 exalted each ≈ 2.3 divine: shown in divine, listed in exalted.
	api.offers = map[string][]float64{"omen-of-the-ancients": {150, 155, 160, 170}}
	o := opts()
	o.DisableNinja, o.DisableScout = true, true
	res := Run(context.Background(), currency("Ancient Trinket"), o, api.deps(t, t.TempDir()), nil)
	ex := res.Sources[0]
	if ex.Source != SourceExchange || ex.Estimate.Unit != UnitDivine || ex.Note != "mostly listed at 150–170 Exalted Orb" {
		t.Fatalf("exchange = %+v", ex)
	}
	if res.Headline != ex.Estimate || res.Confidence != ConfidenceMedium {
		t.Errorf("headline = %v (%s)", res.Headline, res.Confidence)
	}

	// The inverted Exalted Orb market gets no such note.
	res = Run(context.Background(), currency("Exalted Orb"), o, api.deps(t, t.TempDir()), nil)
	if n := res.Sources[0].Note; strings.Contains(n, "mostly listed") {
		t.Errorf("inverted note = %q", n)
	}
}

// ---- exchange row under the rate limit (currency) ------------------------------

func limitExchange(t *testing.T, dir string) {
	t.Helper()
	// Another pricerth process got a 429 from the exchange a moment ago.
	trade.NewLimiter(dir, nil).Observe(trade.PolicyExchange, http.Header{"Retry-After": {"120"}}, http.StatusTooManyRequests)
}

// poe.ninja leads the headline for currency, so the bulk-exchange row is
// skipped rather than waited for when the exchange limiter has no budget.
func TestRunExchangeSkippedWhenRateLimited(t *testing.T) {
	api := newFakeAPI(t)
	dir := t.TempDir()
	limitExchange(t, dir)
	start := time.Now()
	res := Run(context.Background(), currency("Divine Orb"), opts(), api.deps(t, dir), nil)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("Run took %v", took)
	}
	if api.count("exchange") != 0 {
		t.Errorf("exchange requests = %d, want 0", api.count("exchange"))
	}
	if len(res.Sources) != 2 {
		t.Fatalf("sources = %+v", res.Sources)
	}
	if ex := res.Sources[0]; ex.Source != SourceExchange || ex.Note != exchangeSkippedNote || ex.Err != nil || !ex.Estimate.IsZero() {
		t.Errorf("exchange row = %+v", ex)
	}
	if res.Headline != (Amount{Value: 68.14, Unit: UnitExalted}) || res.HeadlineSource != SourceNinja {
		t.Errorf("headline = %v from %q, want poe.ninja's", res.Headline, res.HeadlineSource)
	}
}

// A cached exchange result needs no request, so the row is still shown.
func TestRunExchangeCachedWhenRateLimited(t *testing.T) {
	api := newFakeAPI(t)
	dir := t.TempDir()
	Run(context.Background(), currency("Divine Orb"), opts(), api.deps(t, dir), nil)
	limitExchange(t, dir)
	res := Run(context.Background(), currency("Divine Orb"), opts(), api.deps(t, dir), nil)
	if ex := res.Sources[0]; ex.Source != SourceExchange || ex.Estimate != (Amount{Value: 80, Unit: UnitExalted}) || ex.Note == exchangeSkippedNote {
		t.Errorf("exchange row = %+v", ex)
	}
	if api.count("exchange") != 1 {
		t.Errorf("exchange requests = %d, want 1", api.count("exchange"))
	}
}

// With poe.ninja and poe2scout disabled the exchange is the only source: it
// is never skipped (here it reports the rate limit instead).
func TestRunExchangeKeptWithoutThirdParty(t *testing.T) {
	api := newFakeAPI(t)
	dir := t.TempDir()
	limitExchange(t, dir)
	o := opts()
	o.DisableNinja, o.DisableScout = true, true
	res := Run(context.Background(), currency("Divine Orb"), o, api.deps(t, dir), nil)
	ex := res.Sources[0]
	var rl *trade.RateLimitError
	if ex.Source != SourceExchange || ex.Note == exchangeSkippedNote || !errors.As(ex.Err, &rl) {
		t.Errorf("exchange row = %+v, want an attempted request that hit the limit", ex)
	}
	// Not rate limited: it prices the item.
	res = Run(context.Background(), currency("Divine Orb"), o, api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceExchange || res.Headline != (Amount{Value: 80, Unit: UnitExalted}) {
		t.Errorf("headline = %v from %q, want the exchange's", res.Headline, res.HeadlineSource)
	}
}

// ---- stat data ------------------------------------------------------------------

// statsCache puts the 1.0 stats snapshot in dir's fresh disk cache, so a
// stats load reads it and never goes to the network.
func statsCache(t *testing.T, dir string) {
	t.Helper()
	b := testdataFile(t, "../gamedata/testdata/stats.json")
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "stats.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A caller whose stat load failed passes the empty index: Run does not load
// the stat data again, and does not list every mod as unmatched (the caller
// warns once that stat data is missing).
func TestRunEmptyStatsIndexIsNotReloaded(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1)}
	dir := t.TempDir()
	statsCache(t, dir) // a reload would find this and match the rarity mod
	deps := api.deps(t, dir)
	deps.Stats = &stats.Index{}
	res := Run(context.Background(), rareHelmet(), opts(), deps, nil)
	if strings.Contains(string(api.searchBody), "stat_3917489142") {
		t.Errorf("stat data was loaded again: %s", api.searchBody)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q, want none from Run", res.Warnings)
	}
	if res.Headline != (Amount{Value: 1, Unit: UnitDivine}) {
		t.Errorf("headline = %v", res.Headline)
	}

	// Without a matcher Run loads the stat data itself (here from the cache).
	api = newFakeAPI(t)
	api.prices = []trade.Price{div(1)}
	deps = api.deps(t, dir)
	deps.Stats = nil
	Run(context.Background(), rareHelmet(), opts(), deps, nil)
	if !strings.Contains(string(api.searchBody), `"explicit.stat_3917489142"`) {
		t.Errorf("stat data not loaded: %s", api.searchBody)
	}
}

// The game data Run creates itself sends the configured User-Agent.
func TestDefaultGameDataUserAgent(t *testing.T) {
	var got string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.Header.Get("User-Agent")
		mu.Unlock()
		io.WriteString(w, `{"result":[{"id":"Conquerors of Wraeclast","text":"Conquerors of Wraeclast"}]}`)
	}))
	defer srv.Close()
	const ua = "pricerth/2.0 (PoE2 price checker for Linux; contact: me@example.com)"
	deps := withDefaults(Deps{CacheDir: t.TempDir(), UserAgent: ua})
	deps.Game.BaseURL = srv.URL
	if l, err := deps.Game.DefaultLeague(context.Background()); err != nil || l != testLeague {
		t.Fatalf("league %q, %v", l, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got != ua {
		t.Errorf("User-Agent = %q, want %q", got, ua)
	}
}

func TestRunExchangeAsksFarAboveTrades(t *testing.T) {
	api := newFakeAPI(t)
	// Trade-site sellers ask 1 exalted per Orb of Augmentation; poe.ninja's
	// realized Currency Exchange price is 0.0003951 divine ≈ 0.0269 exalted,
	// so the asks are ~37× what it actually trades for.
	api.offers = map[string][]float64{"aug": {1, 1, 1, 1, 1, 1}}
	res := Run(context.Background(), currency("Orb of Augmentation"), opts(), api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceNinja {
		t.Fatalf("headline from %q, want poe.ninja", res.HeadlineSource)
	}
	ex := res.Sources[0]
	if ex.Source != SourceExchange || ex.Estimate != (Amount{Value: 1, Unit: UnitExalted}) {
		t.Fatalf("exchange = %+v", ex)
	}
	if ex.Note != "asks are ~37× what it trades for" {
		t.Errorf("exchange note = %q", ex.Note)
	}
}

func TestRoundSig(t *testing.T) {
	for _, c := range []struct {
		v    float64
		want string
	}{{194.2, "190"}, {37.1, "37"}, {5.34, "5.3"}, {5, "5"}, {1250, "1300"}, {0, "0"}} {
		if got := roundSig(c.v, 2); got != c.want {
			t.Errorf("roundSig(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

// ---- listing entries, one per seller, spread ---------------------------------------

func tradeEntries(t *testing.T, api *fakeAPI, item *parser.Item, cacheDir string) []Listing {
	t.Helper()
	res := Run(context.Background(), item, opts(), api.deps(t, cacheDir), nil)
	for _, s := range res.Sources {
		if s.Source == SourceTrade || s.Source == SourceExchange {
			return s.Entries
		}
	}
	t.Fatalf("no trade or exchange source in %+v", res.Sources)
	return nil
}

func TestRunTradeEntries(t *testing.T) {
	api := newFakeAPI(t)
	// 0.5 divine bait; bob's second (dearer) listing; one in an unknown currency.
	api.prices = []trade.Price{div(5), div(4), div(0.5), div(4.5), div(6), div(7), div(3), div(3.5),
		div(8), div(9), div(10), div(11), div(12), {Type: "~b/o", Amount: 2, Currency: "mystery"}}
	api.sellers = []string{"a", "bob", "c", "BOB", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n"}
	api.indexed = []string{"2026-12-13T10:30:00Z"}
	api.stacks = []int{2}
	es := tradeEntries(t, api, rareHelmet(), t.TempDir())
	if len(es) != 14 {
		t.Fatalf("%d entries", len(es))
	}
	// Cheapest first by Divine, the unpriced one last.
	var prev float64
	for _, e := range es[:13] {
		if e.Divine < prev || e.Divine == 0 {
			t.Fatalf("entries not ascending: %+v", es)
		}
		prev = e.Divine
	}
	if last := es[13]; last.Status != ListingUnpriced || last.Divine != 0 || last.Currency != "mystery" || last.Seller != "n" {
		t.Errorf("last = %+v", last)
	}
	want := map[string]ListingStatus{"c": ListingBait, "BOB": ListingDuplicate, "bob": ListingUsed}
	for _, e := range es {
		if w, ok := want[e.Seller]; ok && e.Status != w {
			t.Errorf("%s status = %s, want %s", e.Seller, e.Status, w)
		}
	}
	// 14 listings: bait, duplicate and unpriced dropped, 10 used, 1 above.
	count := map[ListingStatus]int{}
	for _, e := range es {
		count[e.Status]++
	}
	if count[ListingUsed] != 10 || count[ListingAbove] != 1 || count[ListingBait] != 1 || count[ListingDuplicate] != 1 || count[ListingUnpriced] != 1 {
		t.Errorf("status counts = %v", count)
	}
	first := es[0]
	if first.Seller != "c" || first.Amount != 0.5 || first.Currency != "divine" || first.CurrencyName != "Divine Orb" || first.Divine != 0.5 {
		t.Errorf("first = %+v", first)
	}
	// "a" (5 divine) is the listing with the index time and the stack of 2: per unit.
	for _, e := range es {
		if e.Seller == "a" {
			if e.Stack != 2 || !e.Indexed.Equal(time.Date(2026, 12, 13, 10, 30, 0, 0, time.UTC)) || !near(e.Amount, 2.5) || !near(e.Divine, 2.5) {
				t.Errorf("a = %+v", e)
			}
		}
	}
}

func TestRunEntriesWithoutRates(t *testing.T) {
	api := newFakeAPI(t)
	o := opts()
	o.DisableNinja, o.DisableScout = true, true
	api.exchangeErr = 500
	api.prices = []trade.Price{ex(30), ex(10), ex(20), div(1), ex(40)}
	res := Run(context.Background(), rareHelmet(), o, api.deps(t, t.TempDir()), nil)
	es := res.Sources[0].Entries
	if len(es) != 5 {
		t.Fatalf("entries = %+v", es)
	}
	for i, wantAmount := range []float64{10, 20, 30, 40} {
		if es[i].Amount != wantAmount || es[i].Currency != "exalted" || es[i].Divine != 0 || es[i].Status != ListingUsed {
			t.Errorf("entry %d = %+v", i, es[i])
		}
	}
	if es[4].Currency != "divine" || es[4].Status != ListingUnpriced || es[4].Divine != 0 {
		t.Errorf("last = %+v", es[4])
	}
}

func TestRunExchangeEntries(t *testing.T) {
	api := newFakeAPI(t)
	api.offers = map[string][]float64{"omen-of-the-ancients": {150, 155, 160, 170}}
	es := tradeEntries(t, api, currency("Ancient Trinket"), t.TempDir())
	if len(es) != 4 {
		t.Fatalf("entries = %+v", es)
	}
	for i, e := range es {
		if e.Amount != []float64{150, 155, 160, 170}[i] || e.Currency != "exalted" || e.CurrencyName != "Exalted Orb" ||
			e.Stock != 10 || e.Seller == "" || e.Status != ListingUsed || !near(e.Divine, e.Amount/68.14) {
			t.Errorf("entry %d = %+v", i, e)
		}
		if !e.Indexed.Equal(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("indexed = %v", e.Indexed)
		}
	}
}

func TestRunExaltedOrbEntries(t *testing.T) {
	api := newFakeAPI(t)
	res := Run(context.Background(), currency("Exalted Orb"), opts(), api.deps(t, t.TempDir()), nil)
	es := res.Sources[0].Entries
	if len(es) == 0 {
		t.Fatal("no entries")
	}
	var prev float64
	count := map[ListingStatus]int{}
	for _, e := range es {
		count[e.Status]++
		if e.Currency != "divine" || e.Stock != 0 || e.Divine != e.Amount || e.Amount <= 0 || e.Amount < prev || e.CurrencyName != "Divine Orb" {
			t.Fatalf("entry = %+v", e)
		}
		prev = e.Amount
	}
	// The 1:1 offers (1 exalted per divine) are the bait; they cost a full divine per Orb.
	if count[ListingBait] != 2 || es[len(es)-1].Status != ListingBait || !near(es[len(es)-1].Amount, 1) {
		t.Errorf("counts = %v, last = %+v", count, es[len(es)-1])
	}
	if !near(es[0].Amount, 1.0/5555) {
		t.Errorf("first = %+v", es[0])
	}
}

func TestRunEntriesSurviveCache(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3), div(4)}
	api.sellers = []string{"a", "b", "c", "d"}
	api.indexed = []string{"2026-12-13T10:30:00Z", "2026-12-12T10:30:00Z"}
	api.stacks = []int{0, 2}
	dir := t.TempDir()
	first := tradeEntries(t, api, rareHelmet(), dir)
	second := tradeEntries(t, api, rareHelmet(), dir)
	if api.count("fetch") != 1 {
		t.Fatalf("fetches = %d, want cached second run", api.count("fetch"))
	}
	if len(first) != 4 || !reflect.DeepEqual(first, second) {
		t.Errorf("first = %+v\nsecond = %+v", first, second)
	}
	// A cache file of a previous version has no seller or time: still readable.
	if first[0].Seller == "" || first[0].Indexed.IsZero() {
		t.Errorf("metadata lost: %+v", first[0])
	}
}

func TestRunWideSpreadLowersConfidence(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1.6), div(2), div(3), div(4), div(5), div(6), div(7), div(9)}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	if s.Listings != 8 || s.Confidence != ConfidenceMedium || res.Confidence != ConfidenceMedium {
		t.Errorf("listings %d confidence %s / %s, want 8 medium", s.Listings, s.Confidence, res.Confidence)
	}
	if !strings.Contains(s.Note, "prices vary widely") {
		t.Errorf("note = %q", s.Note)
	}
	// Tight prices keep high confidence.
	api = newFakeAPI(t)
	api.prices = []trade.Price{div(4), div(4.2), div(4.4), div(4.6), div(5), div(5), div(5.2), div(5.4)}
	res = Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	if s := res.Sources[0]; s.Confidence != ConfidenceHigh || strings.Contains(s.Note, "vary") {
		t.Errorf("tight: %s %q", s.Confidence, s.Note)
	}
}

func listedHelmet(name string, life int) map[string]any {
	return map[string]any{
		"name": name, "baseType": "Archon Crown", "rarity": "Rare", "ilvl": 80,
		"properties": []any{map[string]any{"name": "[EnergyShield|Energy Shield]", "values": []any{[]any{"90", 1}}}},
		"explicitMods": []any{
			map[string]any{"description": fmt.Sprintf("+%d to maximum Life", life), "domain": "explicit",
				"hash": "stat.explicit.stat_3299347043", "mods": []any{map[string]any{"tier": "P5"}}},
			map[string]any{"description": "+82 to [Armour|Armour]", "domain": "explicit", "hash": "stat.explicit.stat_809229260"},
		},
	}
}

func TestRunListingsCarryItems(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3), div(4)}
	api.items = []map[string]any{listedHelmet("One", 10), listedHelmet("Two", 20), nil, listedHelmet("Four", 40)}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	if res.Mine == nil || res.Mine.Name != "Gale Halo" || len(res.Mine.Mods) != 3 || res.Mine.Mods[1].StatID != "explicit.stat_809229260" ||
		res.Mine.Mods[1].Value != 82 || res.Mine.Mods[1].Tier != "P2" {
		t.Fatalf("mine = %+v", res.Mine)
	}
	es := res.Sources[0].Entries
	if len(es) != 4 || es[0].Item == nil || es[0].Item.Name != "One" || es[1].Item.Name != "Two" || es[3].Item.Name != "Four" {
		t.Fatalf("entries = %+v", es)
	}
	if m := es[0].Item.Mods; len(m) != 2 || m[0].Value != 10 || m[0].StatID != "explicit.stat_3299347043" || m[0].Tier != "P5" || m[1].Value != 82 {
		t.Errorf("mods = %+v", m)
	}
	// Compared with the user's item: the armour mod is the same.
	c := Compare(res.Mine, es[0].Item)
	if c.Mods[1].Kind != DiffSame {
		t.Errorf("comparison = %+v", c.Mods)
	}
	// A listing without item details has no summary (no empty tooltip).
	if es[2].Item != nil {
		t.Errorf("entry without details: %+v", es[2])
	}
}

func TestRunItemsSurviveCache(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3)}
	api.items = []map[string]any{listedHelmet("One", 10), listedHelmet("Two", 20), listedHelmet("Three", 30)}
	dir := t.TempDir()
	first := tradeEntries(t, api, rareHelmet(), dir)
	second := tradeEntries(t, api, rareHelmet(), dir)
	if api.count("fetch") != 1 {
		t.Fatalf("fetches = %d, want the second run cached", api.count("fetch"))
	}
	if len(first) != 3 || first[0].Item == nil || !reflect.DeepEqual(first, second) {
		t.Errorf("first = %+v\nsecond = %+v", first, second)
	}
}

func TestRunWarnsUnrequirableKeyMod(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3)}
	item := rareHelmet()
	item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 1, Text: "+1 to Level of all Projectile Skills"})
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if !hasWarning(res, `could not require "+1 to Level of all Projectile Skills" in the search`) {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

func keyedItem(withKey bool) map[string]any {
	mods := []any{map[string]any{"description": "+82 to [Armour|Armour]", "domain": "explicit", "hash": "stat.explicit.stat_809229260"}}
	if withKey {
		mods = append(mods, map[string]any{"description": "+1 to Level of all Projectile Skills", "domain": "explicit", "hash": "stat.explicit.stat_1202301673"})
	}
	return map[string]any{"name": "N", "baseType": "Archon Crown", "rarity": "Rare", "ilvl": 80, "explicitMods": mods}
}

func keyedMine() *parser.Item {
	it := rareHelmet()
	it.Mods = append(it.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 1, Text: "+1 to Level of all Projectile Skills", Values: []float64{1}})
	return it
}

func TestTradeSourceIncomparableExcluded(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3), div(4), div(5)}
	api.items = []map[string]any{keyedItem(false), keyedItem(false), keyedItem(true), keyedItem(true), keyedItem(true)}
	res := Run(context.Background(), keyedMine(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	got := map[ListingStatus]int{}
	for i, e := range s.Entries {
		got[e.Status]++
		if (i < 2) != (e.Status == ListingIncomparable) {
			t.Errorf("entry %d status %s", i, e.Status)
		}
	}
	if got[ListingIncomparable] != 2 || got[ListingUsed] != 3 || s.Listings != 3 {
		t.Errorf("statuses = %v, listings %d", got, s.Listings)
	}
	if res.Headline != (Amount{Value: 4, Unit: UnitDivine}) {
		t.Errorf("headline = %v, want the median of the comparable listings (4 divine)", res.Headline)
	}
}

func TestTradeSourceAllIncomparable(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3)}
	api.items = []map[string]any{keyedItem(false), keyedItem(false), keyedItem(false)}
	res := Run(context.Background(), keyedMine(), opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	if !s.Estimate.IsZero() || !strings.Contains(s.Note, "no listings with +1 to Level of all Projectile Skills") {
		t.Errorf("source = %+v", s)
	}
	if len(s.Entries) != 3 || s.Entries[0].Status != ListingIncomparable {
		t.Errorf("entries = %+v", s.Entries)
	}
	if res.HeadlineSource == SourceTrade {
		t.Errorf("headline from the trade source: %+v", res)
	}
}

func wanderlust() *parser.Item {
	return &parser.Item{Advanced: true, Class: "Boots", Rarity: parser.RarityUnique, Name: "Wanderlust", BaseType: "Wool Shoes", ItemLevel: 80,
		Mods: []parser.Mod{{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Text: "25% increased Movement Speed", Values: []float64{25}}}}
}

func movementItem(pct int) map[string]any {
	return map[string]any{"name": "Wanderlust", "baseType": "Wool Shoes", "rarity": "Unique", "ilvl": 80,
		"explicitMods": []any{map[string]any{"description": fmt.Sprintf("%d%% increased Movement Speed", pct), "domain": "explicit", "hash": "stat.explicit.stat_2250533757"}}}
}

func TestRunUniqueSearchRequiresKeyMods(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(2), div(2), div(2)}
	api.items = []map[string]any{movementItem(25), movementItem(26), movementItem(25)}
	res := Run(context.Background(), wanderlust(), opts(), api.deps(t, t.TempDir()), nil)
	if !strings.Contains(string(api.searchBody), "pseudo_increased_movement_speed") || !strings.Contains(string(api.searchBody), `"min":23`) {
		t.Errorf("search body = %s", api.searchBody)
	}
	if res.Headline != (Amount{Value: 2, Unit: UnitDivine}) || res.HeadlineSource != SourceTrade {
		t.Errorf("headline %v from %q", res.Headline, res.HeadlineSource)
	}
	for _, e := range res.Sources[0].Entries {
		if e.Status == ListingIncomparable {
			t.Errorf("listing of the key search is incomparable: %+v", e)
		}
	}
}

func TestRunListingRolesFollowCurrentRules(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3)}
	item := map[string]any{"name": "N", "baseType": "Archon Crown", "rarity": "Rare", "ilvl": 80,
		"explicitMods": []any{map[string]any{"description": "20% increased Light Radius", "domain": "explicit", "hash": "stat.explicit.stat_1263695895"}}}
	api.items = []map[string]any{item, item, item}
	dir := t.TempDir()
	first := Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
	if r := first.Sources[0].Entries[0].Item.Mods[0].Role; r != modvalue.Trash {
		t.Fatalf("first role = %v", r)
	}
	deps := api.deps(t, dir)
	deps.Mods, _ = modvalue.New(nil, nil, []string{"#% increased Light Radius"}, 0)
	second := Run(context.Background(), rareHelmet(), opts(), deps, nil)
	if api.count("fetch") != 1 {
		t.Fatalf("fetches = %d, want the second run cached", api.count("fetch"))
	}
	if r := second.Sources[0].Entries[0].Item.Mods[0].Role; r != modvalue.Normal {
		t.Errorf("cached listing role = %v, want normal under the new rules", r)
	}
	// The first result is not changed by the second run.
	if first.Sources[0].Entries[0].Item.Mods[0].Role != modvalue.Trash {
		t.Error("cached summary mutated")
	}
}
