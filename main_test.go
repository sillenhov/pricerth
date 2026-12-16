package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"pricerth/config"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// The game data main creates sends the configured User-Agent on its
// /api/trade2/data requests (leagues and static).
func TestNewGameDataUserAgent(t *testing.T) {
	var mu sync.Mutex
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got[r.URL.Path] = r.Header.Get("User-Agent")
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/leagues"):
			w.Write([]byte(`{"result":[{"id":"Conquerors of Wraeclast","text":"Conquerors of Wraeclast"}]}`))
		case strings.HasSuffix(r.URL.Path, "/static"):
			w.Write([]byte(`{"result":[{"id":"Currency","label":"Currency","entries":[{"id":"divine","text":"Divine Orb"}]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{Contact: "me@example.com"}
	game := newGameData(t.TempDir(), cfg.UserAgent())
	game.BaseURL = srv.URL + "/api/trade2/data"
	ctx := context.Background()
	if _, err := game.DefaultLeague(ctx); err != nil {
		t.Fatal(err)
	}
	if err := game.LoadStatic(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := cfg.UserAgent()
	for _, path := range []string{"/api/trade2/data/leagues", "/api/trade2/data/static"} {
		if got[path] != want {
			t.Errorf("%s User-Agent = %q, want %q", path, got[path], want)
		}
	}
}

// Config warnings carry their "config: " prefix once.
func TestPrintConfigWarnings(t *testing.T) {
	cfg := &config.Config{Unit: "mirror"}
	cfg.Warnings = cfg.Validate()
	var buf bytes.Buffer
	printConfigWarnings(&buf, cfg.Warnings)
	want := "Warning: config: unknown unit \"mirror\" (use divine, exalted or chaos); using automatic unit\n"
	if got := buf.String(); got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}

func TestParseFlagsLadder(t *testing.T) {
	// --dry-run and --json exclude each other.
	f, err := parseCheckFlags([]string{"--file", "ring.txt", "--exclude-item", "a1,b2", "--exclude-item", "c3", "--dry-run"})
	if err != nil || f.file != "ring.txt" || !f.dryRun || f.json || !reflect.DeepEqual(f.excludeItems, []string{"a1", "b2", "c3"}) {
		t.Errorf("flags = %+v, %v", f, err)
	}
	if f, err := parseCheckFlags([]string{"--debug"}); err != nil || f.dryRun || f.json || f.excludeItems != nil {
		t.Errorf("flags = %+v, %v", f, err)
	}
}

// keysOf is the sorted keys of a JSON object.
func keysOf(t *testing.T, v any) []string {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%v is not an object", v)
	}
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func sorted(ks ...string) []string { sort.Strings(ks); return ks }

// --json prints the result in a fixed shape: every field present, empty
// lists as [].
func TestJSONResult(t *testing.T) {
	div := func(v float64) price.Amount { return price.Amount{Value: v, Unit: price.UnitDivine} }
	res := &price.Result{
		Item:     &parser.Item{Class: "Rings", Rarity: parser.RarityRare, Name: "Doom Loop", BaseType: "Topaz Ring"},
		Headline: price.Amount{Value: 60, Unit: price.UnitExalted}, Low: price.Amount{Value: 50, Unit: price.UnitExalted},
		Confidence: price.ConfidenceMedium, Listings: 4, HeadlineSource: price.SourceTrade,
		Rates: price.Rates{ExaltedPerDivine: 120, ChaosPerDivine: 40},
		Basis: price.BasisSimilar, ConfidenceReason: "4 listings like yours", Like: 4, League: "Standard",
		Cautions: []string{"A caution."}, Diagnostics: []string{"a diagnostic"}, Warnings: []string{"A caution.", "a diagnostic"},
		Drivers: []price.Driver{{Label: "Total Elemental Resistance", Amount: "83%", Units: 1.7, Role: "normal"}},
		Compared: []price.Listing{{ID: "abc", Divine: 0.5, Status: price.ListingUsed, Standing: price.StandingSame,
			Gap: "same stats", Sets: true, Cmp: &price.Comparison{Match: 1, Deficit: 0.1, Surplus: 0.2, ListingOnly: 0.15, Units: 2.5},
			Indexed: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)}},
		Sources: []price.SourceResult{
			{Source: price.SourceTrade, Estimate: div(0.5), Listings: 4, Total: 9, Confidence: price.ConfidenceMedium,
				URL: "https://www.pathofexile.com/trade2/search/poe2/X/S4", Note: "closest listings lack x",
				Tried:   []string{"exact: 0 listings", "without x: 9 listings, ~0.500 divine (used)"},
				Entries: []price.Listing{{ID: "abc", Divine: 0.5, Status: price.ListingUsed}}},
			{Source: price.SourceNinja, Err: errors.New("poe.ninja: down")},
		},
	}
	b, err := json.Marshal(jsonResult(res))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	amount := sorted("amount", "unit")
	source := sorted("source", "estimate", "low", "high", "listings", "total", "confidence", "url", "note", "error", "tried", "entries")
	checks := []struct {
		name string
		v    any
		want []string
	}{
		{"result", got, sorted("item", "headline", "low", "high", "divine", "confidence", "listings", "headlineSource", "rates", "warnings", "sources",
			"basis", "confidenceReason", "like", "league", "cautions", "betterBound", "diagnostics", "drivers", "compared", "slope", "params")},
		{"driver", got["drivers"].([]any)[0], sorted("label", "amount", "units", "role")},
		{"compared", got["compared"].([]any)[0], sorted("id", "divine", "status", "standing", "gap", "match", "deficit", "surplus", "extra", "units",
			"sets", "stuck", "indexed")},
		{"params", got["params"], sorted("maxCorrection", "slopeFloor", "surplusWeight", "freshAge", "freshFactor",
			"slopeThin", "slopePriorWeight", "hypSlopeSpread", "hypSlopeMin", "hypSlopeMax")},
		{"item", got["item"], sorted("name", "base", "class", "rarity")},
		{"headline", got["headline"], amount},
		{"high", got["high"], amount},
		{"rates", got["rates"], sorted("exaltedPerDivine", "chaosPerDivine")},
		{"source 0", got["sources"].([]any)[0], source},
		{"source 1", got["sources"].([]any)[1], source},
		{"source 0 estimate", got["sources"].([]any)[0].(map[string]any)["estimate"], amount},
		{"entry", got["sources"].([]any)[0].(map[string]any)["entries"].([]any)[0], sorted("id", "divine", "status")},
	}
	for _, c := range checks {
		if k := keysOf(t, c.v); !slices.Equal(k, c.want) {
			t.Errorf("%s keys = %q, want %q", c.name, k, c.want)
		}
	}
	want := `{"item":{"name":"Doom Loop","base":"Topaz Ring","class":"Rings","rarity":"Rare"},` +
		`"headline":{"amount":60,"unit":"exalted"},"low":{"amount":50,"unit":"exalted"},"high":{"amount":0,"unit":""},` +
		`"divine":0.5,"confidence":"medium","listings":4,"headlineSource":"trade",` +
		`"rates":{"exaltedPerDivine":120,"chaosPerDivine":40},"warnings":["A caution.","a diagnostic"],"sources":[` +
		`{"source":"trade","estimate":{"amount":0.5,"unit":"divine"},"low":{"amount":0,"unit":""},"high":{"amount":0,"unit":""},` +
		`"listings":4,"total":9,"confidence":"medium","url":"https://www.pathofexile.com/trade2/search/poe2/X/S4",` +
		`"note":"closest listings lack x","error":"","tried":["exact: 0 listings","without x: 9 listings, ~0.500 divine (used)"],` +
		`"entries":[{"id":"abc","divine":0.5,"status":"used"}]},` +
		`{"source":"poe.ninja","estimate":{"amount":0,"unit":""},"low":{"amount":0,"unit":""},"high":{"amount":0,"unit":""},` +
		`"listings":0,"total":0,"confidence":"","url":"","note":"","error":"poe.ninja: down","tried":[],"entries":[]}],` +
		`"basis":"similar","confidenceReason":"4 listings like yours","like":4,"league":"Standard",` +
		`"cautions":["A caution."],"betterBound":false,"diagnostics":["a diagnostic"],` +
		`"drivers":[{"label":"Total Elemental Resistance","amount":"83%","units":1.7,"role":"normal"}],` +
		`"compared":[{"id":"abc","divine":0.5,"status":"used","standing":"same","gap":"same stats","match":1,` +
		`"deficit":0.1,"surplus":0.2,"extra":0.15,"units":2.5,"sets":true,"stuck":false,"indexed":"2026-12-16T10:00:00Z"}],` +
		// One compared listing is too thin a pool to fit a slope: the estimator uses SlopeThin (0.25).
		`"slope":0.25,"params":{"maxCorrection":0.3,"slopeFloor":0,"surplusWeight":1,"freshAge":3600,"freshFactor":0.5,` +
		`"slopeThin":0.25,"slopePriorWeight":8,"hypSlopeSpread":2,"hypSlopeMin":0.15,"hypSlopeMax":0.75}}`
	if string(b) != want {
		t.Errorf("json =\n%s\nwant\n%s", b, want)
	}

	// No rate for the headline's unit: divine is 0.
	res.Rates = price.Rates{}
	if out := jsonResult(res); out.Divine != 0 {
		t.Errorf("divine = %v without rates", out.Divine)
	}
	// Empty lists are [], an unknown age "".
	b, _ = json.Marshal(jsonResult(&price.Result{Compared: []price.Listing{{ID: "x"}}}))
	for _, part := range []string{`"cautions":[]`, `"diagnostics":[]`, `"drivers":[]`, `"indexed":""`, `"match":0`} {
		if !strings.Contains(string(b), part) {
			t.Errorf("json lacks %s: %s", part, b)
		}
	}
}

// --debug prints, after the sources, what the price rests on: the basis
// with the pool's numbers, the cautions, the compared listings and the
// drivers.
func TestPrintOutcome(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	cmp := func(match float64) *price.Comparison { return &price.Comparison{Match: match} }
	res := &price.Result{
		Basis: price.BasisSimilar, Like: 3, Cautions: []string{"A similar item has sat unsold for 26 h at 0.5 divine."},
		Compared: []price.Listing{
			{Amount: 30, Currency: "exalted", Divine: 0.5, Status: price.ListingUsed, Standing: price.StandingClose, Gap: "no life",
				Cmp: cmp(0.81), Stuck: true, Indexed: now.Add(-26 * time.Hour)},
			{Amount: 2, Currency: "divine", Divine: 2, Status: price.ListingUsed, Standing: price.StandingSame, Gap: "same stats",
				Cmp: cmp(1), Sets: true, Indexed: now.Add(-40 * time.Minute)},
			{Amount: 9, Currency: "divine", Divine: 9, Status: price.ListingIncomparable, Standing: price.StandingWorse, Gap: "other base",
				Cmp: cmp(0.2), Indexed: now.Add(-72 * time.Hour)},
			{Amount: 3, Currency: "divine", Divine: 3, Status: price.ListingUsed, Standing: price.StandingBetter, Gap: "+20 life",
				Cmp: cmp(1)},
		},
		Drivers: []price.Driver{
			{Label: "Total Elemental Resistance", Amount: "83%", Units: 1.7, Role: "normal"},
			{Label: "Open slots", Amount: "1 prefix, 1 suffix", Units: 0.6},
		},
	}
	var buf bytes.Buffer
	printOutcome(&buf, res, 2.4, 0.69, now)
	want := `
basis: similar (3 like yours, support 2.4, slope 0.69)
caution: A similar item has sat unsold for 26 h at 0.5 divine.

=== compared (4) ===
  30 exalted  close  81%  26 h  no life  [stuck]
  2 divine  same  100%  40 min  same stats  [sets the price]
  9 divine  worse  20%  3 d  other base  [incomparable]
  3 divine  better  100%  ?  +20 life

what buyers pay for:
  1.70  Total Elemental Resistance  83%  normal
  0.60  Open slots  1 prefix, 1 suffix
`
	if got := buf.String(); got != want {
		t.Errorf("printOutcome =\n%s\nwant\n%s", got, want)
	}

	// The asking-price estimator: the basis alone.
	buf.Reset()
	printOutcome(&buf, &price.Result{Basis: price.BasisAsks}, 0, 0, now)
	if got := buf.String(); got != "\nbasis: asks\n" {
		t.Errorf("asks: %q", got)
	}
	buf.Reset()
	printOutcome(&buf, &price.Result{Basis: price.BasisAbove, Like: 1}, 0.3, 1, now)
	if got := buf.String(); got != "\nbasis: above (1 like yours, support 0.3, slope 1)\n" {
		t.Errorf("above: %q", got)
	}
}

// main's own messages: the config's warnings are cautions; a failed stat
// data load and the auto-detected league are diagnostics. Warnings stays
// cautions followed by diagnostics.
func TestOwnNotes(t *testing.T) {
	// Config and mod-list messages are diagnostics, with one caution for
	// all of them (estimator spec 8.6, caution 5); the stat data error is a
	// diagnostic (price.Run gives its caution).
	n := ownNotes([]string{"config: unit \"x\" is not a unit"}, []string{"mods.key: bad pattern"}, errors.New("offline"), "Fate of the Vaal")
	if want := []string{"config.json has a mistake; see Details."}; !slices.Equal(n.cautions, want) {
		t.Errorf("cautions = %q, want %q", n.cautions, want)
	}
	diags := []string{"mods.key: bad pattern", "config: unit \"x\" is not a unit", "stat data unavailable: mods were not matched (offline)", "league auto-detected: Fate of the Vaal"}
	if !slices.Equal(n.diagnostics, diags) {
		t.Errorf("diagnostics = %q, want %q", n.diagnostics, diags)
	}
	if n := ownNotes(nil, nil, nil, ""); n.cautions != nil || n.diagnostics != nil {
		t.Errorf("no notes: %+v", n)
	}
	if n := ownNotes(nil, []string{"mods.minor: bad pattern"}, nil, ""); len(n.cautions) != 1 || len(n.diagnostics) != 1 {
		t.Errorf("one mod-list mistake: %+v", n)
	}

	res := &price.Result{Cautions: []string{"C1."}, Diagnostics: []string{"d1"}, Warnings: []string{"C1.", "d1"}}
	n.addTo(res)
	if !slices.Equal(res.Cautions, []string{"C1.", "config.json has a mistake; see Details."}) ||
		!slices.Equal(res.Diagnostics, append([]string{"d1"}, diags...)) ||
		!slices.Equal(res.Warnings, append(slices.Clone(res.Cautions), res.Diagnostics...)) {
		t.Errorf("result: cautions %q, diagnostics %q, warnings %q", res.Cautions, res.Diagnostics, res.Warnings)
	}
}

type planMatcher map[string]stats.Match

func (m planMatcher) Match(mod parser.Mod) (stats.Match, bool) { r, ok := m[mod.Text]; return r, ok }

type planGame struct{}

func (planGame) Category(class string) string {
	if class == "Helmets" {
		return "armour.helmet"
	}
	return ""
}
func (planGame) ExchangeID(string) (string, bool) { return "", false }

// --dry-run prints the exact search, the ladder stats and the ladder
// searches, one line each.
func TestPrintPlan(t *testing.T) {
	item := &parser.Item{Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, Name: "Doom Visor", BaseType: "Archon Crown", ItemLevel: 82}
	m := planMatcher{}
	for i, mod := range []struct {
		text, id string
		v        float64
	}{
		{"+100 to Accuracy Rating", "explicit.stat_803737631", 100},
		{"30% increased Spell Damage", "explicit.stat_2974417149", 30},
		{"+30% to Fire Resistance", "explicit.stat_3372524247", 30},
	} {
		item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: i + 1, Text: mod.text})
		m[mod.text] = stats.Match{ID: mod.id, Category: "explicit", Value: mod.v}
	}
	var buf bytes.Buffer
	printPlan(&buf, trade.BuildQueryWith(item, m, planGame{}, nil))
	got := buf.String()
	// The exact search's other filters, kept by every search; the item level
	// only by the exact search (spec 7.5). Accuracy is minor: last (spec
	// 7.3). Each ladder stat with its value units (spec 8.2).
	rest := ", corrupted=false, mirrored=false, sanctified=false, ilvl ≥ 82, rarity=nonunique\n"
	anyLevel := ", corrupted=false, mirrored=false, sanctified=false, rarity=nonunique\n"
	// The ladder searches in the order a check may send them (price.PlannedLadder), each with
	// its tried label and its filters as sent; this helmet has no search one stat short
	// (dropping the minor accuracy leaves the core's two stats).
	for _, want := range []string{
		"exact: type \"Archon Crown\", category armour.helmet, explicit.stat_2974417149 ≥ 27, explicit.stat_3372524247 ≥ 27, explicit.stat_803737631 ≥ 90" + rest,
		"ladder stats (priority order):\n  1. 30% increased Spell Damage (tier 2, 0.85 units)\n  2. +30% total Elemental Resistance (tier 3, 0.70 units)\n  3. +100 to Accuracy Rating (tier 1, minor, 0.50 units)\n",
		"near (near; tried as \"near\"): category armour.helmet, explicit.stat_2974417149 ≥ 24, pseudo.pseudo_total_elemental_resistance ≥ 24, explicit.stat_803737631 ≥ 80" + anyLevel,
		"near at 90 % (base; tried as \"any base\"): category armour.helmet, explicit.stat_2974417149 ≥ 27, pseudo.pseudo_total_elemental_resistance ≥ 27, explicit.stat_803737631 ≥ 90" + anyLevel,
		"core (drop; tried as \"without +100 to Accuracy Rating\"): category armour.helmet, explicit.stat_2974417149 ≥ 27, pseudo.pseudo_total_elemental_resistance ≥ 27" + anyLevel,
		"loose (loose; tried as \"weaker rolls\"): category armour.helmet, explicit.stat_2974417149 ≥ 24" + anyLevel,
		"tighten 1 (base; tried as \"any base\"; same search as near at 90 %): category armour.helmet, explicit.stat_2974417149 ≥ 27, pseudo.pseudo_total_elemental_resistance ≥ 27, explicit.stat_803737631 ≥ 90" + anyLevel,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("plan output lacks %q:\n%s", want, got)
		}
	}
	for _, c := range []struct {
		s    trade.LadderStat
		want string
	}{
		{trade.LadderStat{Label: "27% increased Rarity of Items found", Valuable: true, Tier: 1, Units: 1.5}, "  2. 27% increased Rarity of Items found (tier 1, valuable, 1.50 units)"},
		{trade.LadderStat{Label: "Upgrades Radius to Medium"}, "  2. Upgrades Radius to Medium (tier ?, 0.00 units)"},
		{trade.LadderStat{Label: "+128 to Evasion Rating", Minor: true, Tier: 4, Units: 0.275}, "  2. +128 to Evasion Rating (tier 4, minor, 0.28 units)"},
	} {
		if got := ladderStatLine(2, c.s); got != c.want {
			t.Errorf("ladderStatLine = %q, want %q", got, c.want)
		}
	}

	// No ladder (no category): said so.
	item.Class = "Unknown"
	buf.Reset()
	printPlan(&buf, trade.BuildQueryWith(item, m, planGame{}, nil))
	if !strings.Contains(buf.String(), "ladder: none\n") {
		t.Errorf("plan output:\n%s", buf.String())
	}
}

// The debug listing lines name a listing by its short item id, never by the
// seller.
func TestShortItemID(t *testing.T) {
	for id, want := range map[string]string{"": "", "abc": "abc", "0123456789abcdef": "01234567"} {
		if got := shortItemID(id); got != want {
			t.Errorf("shortItemID(%q) = %q, want %q", id, got, want)
		}
	}
}

// The plan line prints the attacks per second after the DPS bounds (spec
// 7.2b).
func TestDescribeQueryAttackSpeed(t *testing.T) {
	var q trade.Query
	q.SetFilter(trade.GroupEquipment, "dps", trade.RangeFilter(trade.F(546.8), nil))
	q.SetFilter(trade.GroupEquipment, "pdps", trade.RangeFilter(trade.F(485.8), nil))
	q.SetFilter(trade.GroupEquipment, "aps", trade.RangeFilter(trade.F(1.65), nil))
	q.SetFilter(trade.GroupEquipment, "ar", trade.RangeFilter(trade.F(100), nil))
	if got, want := describeQuery(q), "ar ≥ 100, dps ≥ 546.8, pdps ≥ 485.8, aps ≥ 1.65"; got != want {
		t.Errorf("describeQuery = %q, want %q", got, want)
	}
}

// The --json fields for the estimator's calibration: per compared listing the listing-only part
// of its surplus and its units, at the top the pool's slope and the estimator's constants. A
// real comparison: surplus ≥ extra ≥ 0.
func TestJSONEstimatorFields(t *testing.T) {
	fire := price.ItemMod{Text: "+40% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 40, Tier: "S1", Role: modvalue.Normal}
	fire44, life := fire, price.ItemMod{Text: "+80 to maximum Life", Domain: "explicit", StatID: "explicit.stat_3299347043", Value: 80, Tier: "P2", Role: modvalue.Normal}
	fire44.Text, fire44.Value = "+44% to Fire Resistance", 44
	mine := &price.ItemSummary{Rarity: "Rare", Mods: []price.ItemMod{fire}}
	theirs := &price.ItemSummary{Rarity: "Rare", Mods: []price.ItemMod{fire44, life}} // life only on the listing
	c := price.Compare(mine, theirs)
	res := &price.Result{Item: &parser.Item{Class: "Rings"}, Compared: []price.Listing{
		{ID: "a", Divine: 1, Status: price.ListingUsed, Cmp: &c, Indexed: time.Now().Add(-time.Hour)}}}
	out := jsonResult(res)
	x := out.Compared[0]
	if !(x.Surplus >= x.Extra && x.Extra > 0) || x.Units < x.Extra {
		t.Errorf("compared: surplus %v, extra %v, units %v", x.Surplus, x.Extra, x.Units)
	}
	if x.Extra != c.ListingOnly || x.Units != c.Units {
		t.Errorf("compared: extra %v units %v, comparison %+v", x.Extra, x.Units, c)
	}
	_, slope := price.PoolFit(res)
	if out.Slope != slope || slope == 0 {
		t.Errorf("slope %v, want %v", out.Slope, slope)
	}
	e := price.Estimator()
	want := jsonParams{MaxCorrection: e.MaxCorrection, SlopeFloor: e.SlopeFloor, SurplusWeight: e.SurplusWeight,
		FreshAge: e.FreshAge.Seconds(), FreshFactor: e.FreshFactor,
		SlopeThin: e.SlopeThin, SlopePriorWeight: e.SlopePriorWeight, HypSlopeSpread: e.HypSlopeSpread,
		HypSlopeMin: e.HypSlopeMin, HypSlopeMax: e.HypSlopeMax}
	if out.Params != want || want.MaxCorrection != price.MaxCorrection || want.FreshAge != 3600 || want.SurplusWeight != price.SurplusWeight {
		t.Errorf("params %+v, want %+v", out.Params, want)
	}
	// The craft advisor's constants are the price package's, not copies.
	if want.SlopePriorWeight != price.SlopePriorWeight || want.HypSlopeSpread != price.HypSlopeSpread ||
		want.HypSlopeMin != price.HypSlopeMin || want.HypSlopeMax != price.HypSlopeMax || want.SlopeThin <= 0 {
		t.Errorf("craft params %+v", want)
	}
}

// A quest item is not searched. --json says "untradeable": true (left out when false), --dry-run
// prints "not searched: quest item" without loading any data.
func TestQuestItemOutput(t *testing.T) {
	res := &price.Result{Item: &parser.Item{Class: "Quest Items", Rarity: parser.Rarity("Quest"), BaseType: "Origin Spark"},
		Untradeable: true, Diagnostics: []string{"Quest items cannot be traded."}, Warnings: []string{"Quest items cannot be traded."}}
	b, err := json.Marshal(jsonResult(res))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"untradeable":true`) {
		t.Errorf("json %s", b)
	}
	res.Untradeable = false
	if b, _ := json.Marshal(jsonResult(res)); strings.Contains(string(b), "untradeable") {
		t.Errorf("json without the flag: %s", b)
	}
	var w bytes.Buffer
	printDryRunPlan(&w, res.Item, func() *trade.Plan { t.Fatal("a plan was built for a quest item"); return nil })
	if got := w.String(); got != "\n=== plan ===\nnot searched: quest item\n" {
		t.Errorf("dry run %q", got)
	}
}

// For a quest item nothing is loaded (no stat data, no session): the check sends nothing.
func TestQuestItemLoadsNothing(t *testing.T) {
	quest := &parser.Item{Class: "Quest Items", Rarity: parser.Rarity("Quest"), BaseType: "Origin Spark"}
	called := false
	prepare := func() (price.Deps, notes) { called = true; return price.Deps{}, notes{} }
	deps, _ := prepareFor(quest, []string{"a config warning"}, prepare)()
	if called || deps.Stats != nil || deps.POESESSID != "" {
		t.Errorf("prepare called %v, deps %+v", called, deps)
	}
	res := price.Run(context.Background(), quest, price.Options{}, deps, nil)
	if !res.Untradeable {
		t.Errorf("result %+v", res)
	}
	if prepareFor(&parser.Item{Class: "Rings", Rarity: parser.RarityRare}, nil, prepare)(); !called {
		t.Error("a ring's prepare not called")
	}
}

func TestNoHistoryFlag(t *testing.T) {
	f, err := parseCheckFlags([]string{"--no-history", "--json", "--file", "item.txt"})
	if err != nil || !f.noHistory || !f.json || f.file != "item.txt" {
		t.Fatalf("flags %+v err %v", f, err)
	}
}

func TestPriceGuideAndHistoryOutput(t *testing.T) {
	r := &price.Result{Item: &parser.Item{}, Suggestions: &price.ListingPrices{Quick: .2, Fair: .25, Patient: .3, Sellers: 4}, History: &price.PriceHistory{Previous: .35, At: time.Unix(1800000000, 0), Count: 1, Min: .35, Max: .35}}
	data, err := json.Marshal(jsonResult(r))
	if err != nil || !strings.Contains(string(data), `"quickDivine":0.2`) || !strings.Contains(string(data), `"previousDivine":0.35`) {
		t.Fatal("missing machine-readable prices")
	}
	var b strings.Builder
	printOutcome(&b, r, 0, 0, time.Now())
	if !strings.Contains(b.String(), "quick 0.2, fair 0.25, patient 0.3") || !strings.Contains(b.String(), "previous 0.35") {
		t.Fatal("missing debug prices")
	}
}
