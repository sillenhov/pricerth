package price

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	total      int               // matches the item searches report; 0 = listings + 100
	indexed    []string          // RFC 3339 indexed time per listing ("" = none)
	items      []map[string]any  // extra item fields per listing (name, explicitMods, ...)
	// Item searches are "strict" or "anybase" (no name and no base type:
	// the ladder's searches but the totals one).
	searches      []string             // "<kind>/<status>" of each search, in order
	anyBasePrices []trade.Price        // listings of anybase searches
	empty         map[string]bool      // "<kind>/<status>" searches that find nothing
	ninjaTypes    []string             // overview type of each poe.ninja request
	offers        map[string][]float64 // exchange: exalted paid per unit, by wanted id
	searchErr     int                  // HTTP status to fail search with (0 = ok)
	exchangeErr   int
	errHTML       bool   // searchErr and exchangeErr answer with an HTML page (maintenance), not JSON
	errMessage    string // the JSON error's message ("" = "Invalid query")
	ninjaDown     bool
	scoutDown     bool

	// answer, when set, answers every item search by its query (see
	// ladderKey) instead of prices / anyBasePrices; queries records the key
	// of each search in order, answered the listings of each (by search
	// number, from 1).
	answer   func(key string) searchAnswer
	queries  []string
	answered map[int]searchAnswer
	listed   map[string][2]int // listing id → search number and index, for searchAnswer.ids
}

// searchAnswer is how the fake trade API answers one item search.
type searchAnswer struct {
	prices   []trade.Price    // listings, cheapest first; each from its own seller
	total    int              // matches reported; 0 = len(prices)
	status   int              // HTTP status to fail the search with (0 = ok)
	restrict int              // seconds the search limiter is restricted after this search
	items    []map[string]any // item details per listing (nil = none)
	ids      []string         // listing ids ("" or missing = a new id per search)
	indexed  []time.Time      // when each listing was indexed (zero or missing = unknown)
	gone     int              // the last gone listings come back sold ("gone": true)
	html     bool             // status answers with an HTML page (maintenance)
}

// maintenancePage is how the trade site answers during maintenance.
const maintenancePage = "<html>\r\n<head><title>405 Not Allowed</title></head>\r\n<body>\r\n<center><h1>405 Not Allowed</h1></center>\r\n<hr><center>openresty</center>\r\n</body>\r\n</html>\r\n"

// writeError answers with status: the trade API's JSON error, or the HTML
// page of the maintenance when html.
func writeError(w http.ResponseWriter, status int, html bool, msg ...string) {
	if html {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(status)
		io.WriteString(w, maintenancePage)
		return
	}
	m := "Invalid query"
	if len(msg) > 0 && msg[0] != "" {
		m = msg[0]
	}
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": 2, "message": m}})
	w.Write(b)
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
				kind = "anybase"
			}
			key := kind + "/" + st
			f.mu.Lock()
			f.calls["search"]++
			if len(f.searches) == 0 {
				f.searchBody = body
			}
			f.searches = append(f.searches, key)
			// Generous limits, so only a restriction makes the ladder wait
			// (the default rules allow four searches per 10 s).
			h := w.Header()
			h.Set("X-Rate-Limit-Policy", trade.PolicySearch)
			h.Set("X-Rate-Limit-Rules", "Ip")
			h.Set("X-Rate-Limit-Ip", "100:10:60")
			h.Set("X-Rate-Limit-Ip-State", "1:10:0")
			if f.answer != nil {
				lk := ladderKey(req.Query)
				f.queries = append(f.queries, lk)
				no := len(f.queries)
				a := f.answer(lk)
				if f.answered == nil {
					f.answered, f.listed = map[int]searchAnswer{}, map[string][2]int{}
				}
				f.answered[no] = a
				ids := make([]string, len(a.prices))
				for i := range ids {
					ids[i] = fmt.Sprintf("L%03d%02d", no, i)
					if i < len(a.ids) && a.ids[i] != "" {
						ids[i] = a.ids[i]
					}
					f.listed[ids[i]] = [2]int{no, i}
				}
				f.mu.Unlock()
				h.Set("X-Rate-Limit-Ip-State", fmt.Sprintf("1:10:%d", a.restrict))
				if a.status != 0 {
					writeError(w, a.status, a.html)
					return
				}
				total := a.total
				if total == 0 {
					total = len(a.prices)
				}
				json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("S%d", no), "result": ids, "total": total})
				return
			}
			status, n, prefix := f.searchErr, len(f.prices), "id"
			if kind == "anybase" {
				n, prefix = len(f.anyBasePrices), "rx"
			}
			empty, html, total, msg := f.empty[key], f.errHTML, f.total, f.errMessage
			f.mu.Unlock()
			if total == 0 {
				total = n + 100
			}
			if status != 0 {
				writeError(w, status, html, msg)
				return
			}
			id := map[string]string{"strict/securable": "Q1", "strict/available": "Q2", "anybase/securable": "R1", "anybase/available": "R2"}[key]
			if empty || n == 0 {
				json.NewEncoder(w).Encode(map[string]any{"id": id, "result": []string{}, "total": 0})
				return
			}
			ids := make([]string, n)
			for i := range ids {
				ids[i] = fmt.Sprintf("%s%02d", prefix, i)
			}
			json.NewEncoder(w).Encode(map[string]any{"id": id, "result": ids, "total": total})
		case host == "www.pathofexile.com" && strings.HasPrefix(p, "/api/trade2/fetch/"):
			f.mu.Lock()
			f.calls["fetch"]++
			prices, stacks, anyBasePrices := f.prices, f.stacks, f.anyBasePrices
			sellers, indexed, items := f.sellers, f.indexed, f.items
			// A near search can add new IDs during the exact listing fetch.
			answered, listed := maps.Clone(f.answered), maps.Clone(f.listed)
			f.mu.Unlock()
			h := w.Header()
			h.Set("X-Rate-Limit-Policy", trade.PolicyFetch)
			h.Set("X-Rate-Limit-Rules", "Ip")
			h.Set("X-Rate-Limit-Ip", "100:4:10")
			h.Set("X-Rate-Limit-Ip-State", "1:4:0")
			var out []map[string]any
			for _, id := range strings.Split(strings.TrimPrefix(p, "/api/trade2/fetch/"), ",") {
				var i int
				if at, ok := listed[id]; ok {
					a, i := answered[at[0]], at[1]
					if i >= len(a.prices)-a.gone {
						out = append(out, map[string]any{"id": id, "gone": true})
						continue
					}
					item := map[string]any{}
					if i < len(a.items) && a.items[i] != nil {
						item = a.items[i]
					}
					l := map[string]any{"price": a.prices[i], "account": map[string]any{"name": fmt.Sprintf("seller-%d-%d", at[0], i)}}
					if i < len(a.indexed) && !a.indexed[i].IsZero() {
						l["indexed"] = a.indexed[i].UTC().Format(time.RFC3339)
					}
					out = append(out, map[string]any{"id": id, "item": item, "listing": l})
					continue
				}
				prices := prices
				if strings.HasPrefix(id, "rx") {
					prices, stacks = anyBasePrices, nil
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
			status, html := f.exchangeErr, f.errHTML
			f.mu.Unlock()
			if status != 0 {
				if html {
					writeError(w, status, true)
					return
				}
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
	// dropped; the estimate is the median of the cheaper half (6) of the 11
	// remaining.
	const e = 68.14
	window := []float64{60 / e, 65 / e, 1, 70 / e, 72 / e, 1.1}
	want := (window[2] + window[3]) / 2
	if res.Headline.Unit != UnitDivine || !near(res.Headline.Value, want) || res.HeadlineSource != SourceTrade {
		t.Fatalf("headline = %+v from %q, want %.4f divine from trade", res.Headline, res.HeadlineSource, want)
	}
	if !near(res.Low.Value, 60/e) || res.High.Value != 1.1 || res.Confidence != ConfidenceMedium || res.Listings != 6 {
		t.Errorf("low/high/conf = %v %v %v", res.Low, res.High, res.Confidence)
	}
	// After the priced exact search the all-stats search on any base runs
	// (an interim update first); it finds nothing.
	if len(res.Sources) != 1 || len(ups) != 2 || !ups[0].Source.Pending || ups[1].Source.Source != SourceTrade || ups[1].Source.Pending {
		t.Fatalf("sources = %+v, updates = %+v", res.Sources, ups)
	}
	// (e) The listings carry no item details: nothing is compared, the
	// asking-price estimator's numbers stand (estimator spec 8.5).
	if res.Basis != BasisAsks || len(res.Compared) != 0 || len(res.Drivers) != 0 || res.ConfidenceReason != "" {
		t.Errorf("basis %q, compared %d, drivers %d, reason %q", res.Basis, len(res.Compared), len(res.Drivers), res.ConfidenceReason)
	}
	s := res.Sources[0]
	// 4 of the 6 listings in the window are in exalted; the headline is in divine.
	if s.Listings != 6 || s.Total != 112 || s.Note != "1 bait listing ignored; mostly listed at 60–72 Exalted Orb" || s.Elapsed <= 0 {
		t.Errorf("trade source = %+v", s)
	}
	if res.TradeURL != trade.SearchURL(testLeague, "Q1") || s.URL != res.TradeURL {
		t.Errorf("trade url = %q", res.TradeURL)
	}
	if res.Rates != (Rates{ExaltedPerDivine: 68.14, ChaosPerDivine: 16.55, Source: SourceNinja}) {
		t.Errorf("rates = %+v", res.Rates)
	}
	if api.count("search") != 2 || api.count("fetch") != 2 || api.count("ninja") != 1 || api.count("exchange") != 0 {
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

// Uniques, gems, waystones, bases without stats and items without a category
// have no ladder: exactly one search, even when searches on any base would
// find listings.
func TestRunOneSearchOnly(t *testing.T) {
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
		api.anyBasePrices = repeat(9, div(2))
		Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
		if got := strings.Join(api.searches, ","); got != "strict/securable" {
			t.Errorf("%s: searches = %s", name, got)
		}
	}
}

func TestRunStacksPricedPerUnit(t *testing.T) {
	api := newFakeAPI(t)
	// A stackable without an exchange id is priced by trade search.
	api.prices = []trade.Price{ex(100), ex(30), ex(10), ex(45)}
	api.stacks = []int{10, 3, 0, 5}
	item := currency("Unlisted Shard")
	item.StackSize = 7
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if s := res.Sources[0]; s.Source != SourceTrade || s.Listings != 3 {
		t.Fatalf("trade source = %+v", s)
	}
	// Per unit: 9, 10, 10, 10 exalted; the cheaper 3 are used.
	if res.Headline.Unit != UnitExalted || !near(res.Headline.Value, 10) || !near(res.Low.Value, 9) {
		t.Errorf("headline = %v, low = %v; want 10 exalted per unit, low 9", res.Headline, res.Low)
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
	// Two searches (exact, any base) and one fetch, the first run only.
	if api.count("search") != 2 || api.count("fetch") != 1 {
		t.Errorf("calls = %v, want two searches and one fetch", api.calls)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "results", "*.json")); len(files) != 2 {
		t.Errorf("result files = %v", files)
	}
}

func TestRunUnmatchedModsWarn(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = repeat(3, div(1)) // the exact search prices: no thin-result warning
	item := rareHelmet()
	item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Text: "Something new in 1.0"})
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	want := []string{`1 mod is not in the price: "Something new in 1.0".`}
	if !slices.Equal(res.Warnings, want) || !slices.Equal(res.Cautions, want) || len(res.Diagnostics) != 0 {
		t.Errorf("warnings = %q, cautions %q", res.Warnings, res.Cautions)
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
	// offers: 1,1 (bait),70,78,79,80,80,140,140,200,5555; the cheaper 5 of 9 used.
	if ex := res.Sources[0]; ex.Estimate != (Amount{Value: 79, Unit: UnitExalted}) || !near(ex.Low.Value, 70) || !near(ex.High.Value, 80) ||
		ex.Listings != 5 || ex.Total != 11 || ex.Note != "2 bait listings ignored" {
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
	if ex.Source != SourceExchange || ex.Estimate.Unit != UnitDivine || !near(ex.Estimate.Value, 1.0/79) ||
		!near(ex.Low.Value, 1.0/80) || !near(ex.High.Value, 1.0/70) {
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
	if res.Headline != (Amount{Value: 46, Unit: UnitDivine}) || res.Confidence != ConfidenceMedium || res.Listings != 3 || res.HeadlineSource != SourceTrade {
		t.Errorf("headline = %v (%s), want trade 46 divine", res.Headline, res.Confidence)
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
	if res.Headline != (Amount{Value: 79, Unit: UnitExalted}) || res.Confidence != ConfidenceMedium || res.Listings != 5 || res.HeadlineSource != SourceExchange {
		t.Errorf("headline = %v (%s, %d listings), want the exchange's 79 exalted", res.Headline, res.Confidence, res.Listings)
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
	trade.NewLimiter(dir, nil).Observe(trade.Ticket{Policy: trade.PolicySearch}, http.Header{"Retry-After": {"120"}}, http.StatusTooManyRequests)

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
	if res.Rates.Source != SourceExchange || res.Rates.ExaltedPerDivine != 79 {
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
	// 4 kept (the exalted ones are bait): the cheaper 3 are the window.
	if s := res.Sources[0]; s.Source != SourceTrade || !strings.HasSuffix(s.Note, "mostly listed at 8–9 Chaos Orb") || res.Headline.Unit != UnitExalted {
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
	if ex.Source != SourceExchange || ex.Estimate.Unit != UnitDivine || ex.Note != "mostly listed at 150–160 Exalted Orb" {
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
	trade.NewLimiter(dir, nil).Observe(trade.Ticket{Policy: trade.PolicyExchange}, http.Header{"Retry-After": {"120"}}, http.StatusTooManyRequests)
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
	if ex := res.Sources[0]; ex.Source != SourceExchange || ex.Estimate != (Amount{Value: 79, Unit: UnitExalted}) || ex.Note == exchangeSkippedNote {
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
	if res.HeadlineSource != SourceExchange || res.Headline != (Amount{Value: 79, Unit: UnitExalted}) {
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
// the stat data again, and does not list every mod as unmatched: one
// caution says that no mod is in the price (the caller adds the error as a
// diagnostic).
func TestRunEmptyStatsIndexIsNotReloaded(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = repeat(3, div(1)) // the exact search prices: no thin-result warning
	dir := t.TempDir()
	statsCache(t, dir) // a reload would find this and match the rarity mod
	deps := api.deps(t, dir)
	deps.Stats = &stats.Index{}
	res := Run(context.Background(), rareHelmet(), opts(), deps, nil)
	if strings.Contains(string(api.searchBody), "stat_3917489142") {
		t.Errorf("stat data was loaded again: %s", api.searchBody)
	}
	if want := []string{noModDataCaution}; !slices.Equal(res.Warnings, want) {
		t.Errorf("warnings = %q, want %q", res.Warnings, want)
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
	// Sellers are keys, not names; "bob" and "BOB" are one seller.
	if last := es[13]; last.Status != ListingUnpriced || last.Divine != 0 || last.Currency != "mystery" || last.Seller != trade.SellerKey("n") {
		t.Errorf("last = %+v", last)
	}
	want := map[string]ListingStatus{"id02": ListingBait, "id03": ListingDuplicate, "id01": ListingUsed} // c, BOB, bob
	for _, e := range es {
		if w, ok := want[e.ID]; ok && (e.Status != w || e.Seller != trade.SellerKey("bob") && e.ID != "id02") {
			t.Errorf("%s status = %s, want %s (seller %s)", e.ID, e.Status, w, e.Seller)
		}
	}
	// 14 listings: bait, duplicate and unpriced dropped; of the 11 kept the
	// cheaper 6 are used, 5 above.
	count := map[ListingStatus]int{}
	for _, e := range es {
		count[e.Status]++
	}
	if count[ListingUsed] != 6 || count[ListingAbove] != 5 || count[ListingBait] != 1 || count[ListingDuplicate] != 1 || count[ListingUnpriced] != 1 {
		t.Errorf("status counts = %v", count)
	}
	first := es[0]
	if first.Seller != trade.SellerKey("c") || first.Amount != 0.5 || first.Currency != "divine" || first.CurrencyName != "Divine Orb" || first.Divine != 0.5 {
		t.Errorf("first = %+v", first)
	}
	// "a" (5 divine) is the listing with the index time and the stack of 2: per unit.
	for _, e := range es {
		if e.Seller == trade.SellerKey("a") {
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
	// 4 kept in exalted: the cheaper 3 are used.
	for i, wantAmount := range []float64{10, 20, 30, 40} {
		wantStatus := ListingUsed
		if i == 3 {
			wantStatus = ListingAbove
		}
		if es[i].Amount != wantAmount || es[i].Currency != "exalted" || es[i].Divine != 0 || es[i].Status != wantStatus {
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
	// 4 offers: the cheaper 3 are used.
	for i, e := range es {
		wantStatus := ListingUsed
		if i == 3 {
			wantStatus = ListingAbove
		}
		if e.Amount != []float64{150, 155, 160, 170}[i] || e.Currency != "exalted" || e.CurrencyName != "Exalted Orb" ||
			e.Stock != 10 || e.Seller == "" || e.Status != wantStatus || !near(e.Divine, e.Amount/68.14) {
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
	if len(first) == 0 || len(second) == 0 || first[0].Observed.IsZero() || !first[0].Observed.Equal(second[0].Observed) {
		t.Fatal("cached listing must retain its original observation time")
	}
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
	// 16 listings: the cheaper 8 (2.1 … 6) are the window, Q3 / Q1 ≈ 2.5.
	api.prices = []trade.Price{div(2.1), div(2.2), div(2.3), div(4), div(5), div(5.5), div(6), div(6),
		div(6), div(6), div(6), div(6), div(6), div(6), div(6), div(6)}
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
	api.prices = []trade.Price{div(4), div(4.1), div(4.2), div(4.3), div(4.4), div(4.5), div(4.6), div(4.7),
		div(4.8), div(4.9), div(5), div(5.1), div(5.2), div(5.3), div(5.4), div(5.5)}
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
	if got[ListingIncomparable] != 2 || got[ListingUsed] != 3 || s.Listings != 1 {
		t.Errorf("statuses = %v, listings %d", got, s.Listings)
	}
	// Priced from the comparable listings only: each lacks the user's
	// rarity and resistance (D 2.2, P 0.8), so the cheapest of them (3
	// divine) is moved up by its 1.4 net units at the default slope of 1,
	// bounded by MaxCorrection: 3 × 10^0.3 (estimator spec 8.5).
	if want := 3 * math.Pow(10, MaxCorrection); res.Basis != BasisAbove || res.Headline.Unit != UnitDivine || math.Abs(res.Headline.Value-want) > 1e-9 ||
		res.Listings != 1 || len(res.Compared) != 5 {
		t.Errorf("headline = %v (want %.4f), basis %q, listings %d, compared %d", res.Headline, want, res.Basis, res.Listings, len(res.Compared))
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

// Spec 7.5: one 5–10 s rate-limit wait plus a few searches fit in the
// default budget.
func TestDefaultTimeout(t *testing.T) {
	if defaultTimeout != 25*time.Second {
		t.Errorf("default timeout = %v, want 25s", defaultTimeout)
	}
}

// The trade site down for maintenance (an HTML page with 405 for a search,
// 503 for the exchange): the trade source fails with the maintenance note
// and an errors.As-able *trade.MaintenanceError, the ladder sends nothing
// more, and the other sources still price what they can.
func TestRunMaintenance(t *testing.T) {
	api := newFakeAPI(t)
	api.searchErr, api.exchangeErr, api.errHTML = http.StatusMethodNotAllowed, http.StatusServiceUnavailable, true
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Tidebreaker", BaseType: "Runeforged Pointed Maul", ItemLevel: 80}
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	var me *trade.MaintenanceError
	if s := res.Sources[0]; s.Source != SourceTrade || !errors.As(s.Err, &me) || s.Note != maintenanceNote ||
		maintenanceNote != "the trade site is down for maintenance" || strings.Contains(s.Err.Error(), "<html") {
		t.Errorf("trade source %+v", s)
	}
	if res.Headline != (Amount{Value: 50, Unit: UnitDivine}) || res.HeadlineSource != SourceNinja {
		t.Errorf("headline %v from %q, want poe.ninja's 50 divine", res.Headline, res.HeadlineSource)
	}

	// A rare: no other source; the exact search is the only one sent.
	res = Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	if s := res.Sources[0]; !errors.As(s.Err, &me) || s.Note != maintenanceNote || api.count("search") != 2 {
		t.Errorf("rare: source %+v, %d searches", s, api.count("search"))
	}
}

// Maintenance in the middle of the ladder ends it: no search after the one
// that met it.
func TestRunMaintenanceEndsLadder(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	ls := newLadderSetup(t, map[string]searchAnswer{
		ring4Exact: n(1, div(5)),
		ring4Near:  {status: http.StatusServiceUnavailable, html: true},
	})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near}) {
		t.Errorf("searches = %q", q)
	}
	if !strings.Contains(s.Note, "closer search: "+maintenanceNote) || s.Err != nil || s.Estimate != (Amount{Value: 5, Unit: UnitDivine}) {
		t.Errorf("source %+v", s)
	}
	if len(s.Tried) != 2 || s.Tried[1] != "near: failed: "+maintenanceNote {
		t.Errorf("tried = %q", s.Tried)
	}
}

// No account name is kept: the result cache holds the sellers' keys, and
// the one-listing-per-seller rule still holds when the listings come from
// the cache. Result files of older versions (with names) are dropped.
func TestRunSellerKeyCached(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3), div(4)}
	api.sellers = []string{"Seller_One#1234", "seller_one#1234", "Seller_Two#99", "Seller_Three#7"}
	dir := t.TempDir()
	old := filepath.Join(dir, "results", "0123456789abcdef0123456789abcdef.json")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte(`{"listings":[{"a":1,"c":"divine","s":"Seller_Old#1"}]}`), 0o644)
	for run := range 2 {
		res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, dir), nil)
		s := res.Sources[0]
		if s.Listings != 3 || s.Entries[1].Status != ListingDuplicate || s.Entries[0].Seller != trade.SellerKey("Seller_One#1234") {
			t.Errorf("run %d: %d used, entries %+v", run+1, s.Listings, s.Entries)
		}
	}
	if api.count("fetch") != 1 {
		t.Fatalf("%d fetches, want the second run from the cache", api.count("fetch"))
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old result file kept: %v", err)
	}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(path); bytes.Contains(bytes.ToLower(b), []byte("seller_")) {
				t.Errorf("%s holds an account name: %s", path, b)
			}
		}
		return nil
	})
}
