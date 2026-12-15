package sources

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const league = "Conquerors of Wraeclast"

func testdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// omenOverview is a minimal Ritual exchange overview.
const omenOverview = `{"core":{"items":[],"rates":{"exalted":70,"chaos":17},"primary":"divine","secondary":"chaos"},
"lines":[{"id":"omen-of-the-ancients","primaryValue":2.5,"volumePrimaryValue":40}],
"items":[{"id":"omen-of-the-ancients","name":"Omen of the Ancients","category":"Omen","detailsId":"omen-of-the-ancients"}]}`

// uncutGemOverview has an item whose page slug (detailsId) is not its name's slug.
const uncutGemOverview = `{"core":{"items":[],"rates":{"exalted":70,"chaos":17},"primary":"divine","secondary":"chaos"},
"lines":[{"id":"uncut-skill-gem-12","primaryValue":0.02,"volumePrimaryValue":3}],
"items":[{"id":"uncut-skill-gem-12","name":"Uncut Skill Gem","category":"UncutGems","detailsId":"uncut-skill-gem-level-12"}]}`

// apiServer serves recorded poe.ninja / poe2scout responses and counts requests.
type apiServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []string
}

func newAPIServer(t *testing.T) *apiServer {
	s := &apiServer{}
	files := map[string][]byte{
		"exchange:Currency":     testdata(t, "ninja_currency.json"),
		"exchange:Ritual":       []byte(omenOverview),
		"exchange:UncutGems":    []byte(uncutGemOverview),
		"item:UniqueWeapons":    testdata(t, "ninja_uniqueweapons.json"),
		"scout:leagues":         testdata(t, "scout_leagues.json"),
		"scout:currency:divine": testdata(t, "scout_currency_divine.json"),
		"scout:currency-page":   testdata(t, "scout_currency_page.json"),
		"scout:uniques:weapon":  testdata(t, "scout_uniques_weapon.json"),
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.URL.String())
		s.mu.Unlock()
		q := r.URL.Query()
		var key string
		switch p := r.URL.Path; {
		case p == "/poe2/api/economy/exchange/current/overview":
			if q.Get("league") != league {
				http.Error(w, "bad league", 400)
				return
			}
			key = "exchange:" + q.Get("type")
		case p == "/poe2/api/economy/stash/current/item/overview":
			key = "item:" + q.Get("type")
		case p == "/poe2/Leagues":
			key = "scout:leagues"
		case p == "/poe2/Leagues/"+league+"/Currencies/ByCategory":
			key = "scout:currency-page"
		case strings.HasPrefix(p, "/poe2/Leagues/"+league+"/Currencies/"):
			key = "scout:currency:" + strings.TrimPrefix(p, "/poe2/Leagues/"+league+"/Currencies/")
		case p == "/poe2/Leagues/"+league+"/Uniques/ByCategory":
			key = "scout:uniques:" + q.Get("category")
		}
		b, ok := files[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}))
	return s
}

func (s *apiServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.reqs)
}

func (s *apiServer) last() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reqs[len(s.reqs)-1]
}

func newClients(t *testing.T, s *apiServer) (*Ninja, *Scout) {
	f := NewFetcher(s.Client(), "pricerth-test", t.TempDir())
	f.Now = newTestClock().Now
	return &Ninja{Fetcher: f, BaseURL: s.URL}, &Scout{Fetcher: f, BaseURL: s.URL}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6*math.Max(1, math.Abs(b)) }

func TestNinjaRates(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	n, _ := newClients(t, s)
	r, err := n.Rates(context.Background(), league)
	if err != nil {
		t.Fatal(err)
	}
	if r.Source != NameNinja || r.ExaltedPerDivine != 68.14 || r.ChaosPerDivine != 16.55 {
		t.Fatalf("rates = %+v", r)
	}
	if r.Values["alch"] != 0.009375 || r.Values["divine"] != 1 || r.Values["exalted"] != 0.01467 {
		t.Errorf("values: alch=%v divine=%v exalted=%v", r.Values["alch"], r.Values["divine"], r.Values["exalted"])
	}
}

func TestNinjaCurrency(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	n, _ := newClients(t, s)
	ctx := context.Background()

	q, err := n.Currency(ctx, league, "chaos", "Chaos Orb", "Stackable Currency", "")
	if err != nil {
		t.Fatal(err)
	}
	if q.Divine != 0.06041 || q.ExaltedPerDivine != 68.14 || q.Name != "Chaos Orb" {
		t.Errorf("chaos quote = %+v", q)
	}
	if q.URL != "https://poe.ninja/poe2/economy/conquerorsofwraeclast/currency/chaos-orb" {
		t.Errorf("url = %q", q.URL)
	}
	// By name when the exchange id is unknown.
	q, err = n.Currency(ctx, league, "", "Orb of Alchemy", "Stackable Currency", "")
	if err != nil || q.Divine != 0.009375 {
		t.Fatalf("alch by name = %+v, %v", q, err)
	}
	if s.count() != 1 {
		t.Errorf("requests = %d, want 1 (Currency overview, cached)", s.count())
	}
}

func TestNinjaCurrencyGuessesType(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	n, _ := newClients(t, s)
	q, err := n.Currency(context.Background(), league, "omen-of-the-ancients", "Omen of the Ancients", "Omen", "")
	if err != nil {
		t.Fatal(err)
	}
	if q.Divine != 2.5 || q.Volume != 40 || q.ExaltedPerDivine != 70 {
		t.Errorf("omen quote = %+v", q)
	}
	if s.count() != 1 || !strings.Contains(s.last(), "type=Ritual") {
		t.Errorf("requests = %d, last %q: want only the Ritual overview", s.count(), s.last())
	}
}

func TestNinjaCurrencyNotFoundScansOnce(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	n, _ := newClients(t, s)
	ctx := context.Background()
	_, err := n.Currency(ctx, league, "no-such-thing", "No Such Thing", "Stackable Currency", "")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	// Currency answered; the 14 other types 404 (and are not cached).
	if got := s.count(); got != len(NinjaExchangeTypes) {
		t.Fatalf("requests = %d, want %d", got, len(NinjaExchangeTypes))
	}
}

func TestNinjaNetworkErrorStopsScan(t *testing.T) {
	s := newAPIServer(t)
	n, _ := newClients(t, s)
	s.Close()
	_, err := n.Currency(context.Background(), league, "chaos", "Chaos Orb", "", "")
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("want network error, got %v", err)
	}
}

func TestNinjaUnique(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	n, _ := newClients(t, s)
	ctx := context.Background()
	cases := []struct {
		name, base, class string
		want              float64
		listings          int
	}{
		{"Tidebreaker", "Runeforged Pointed Maul", "Two Hand Maces", 50, 1},
		{"Tidebreaker", "Pointed Maul", "Two Hand Maces", 0.2079, 0},
		{"Greentusk", "Sanctuary Sword", "One Hand Swords", 0.8263, 148},
	}
	for _, c := range cases {
		q, err := n.Unique(ctx, league, c.name, c.base, c.class, false)
		if err != nil {
			t.Fatalf("%s %s: %v", c.name, c.base, err)
		}
		if q.Divine != c.want || (c.listings > 0 && q.Listings != c.listings) || q.ExaltedPerDivine != 56.58 {
			t.Errorf("%s %s = %+v", c.name, c.base, q)
		}
	}
	if s.count() != 1 {
		t.Errorf("requests = %d, want 1 (UniqueWeapons first by class)", s.count())
	}
	// Another Runeforged/Runemastered base must not borrow a price.
	if _, err := n.Unique(ctx, league, "Tidebreaker", "Runemastered Pointed Maul", "Two Hand Maces", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("wrong base: err = %v", err)
	}
	// Unknown base with several lines: refuse to guess.
	if _, err := n.Unique(ctx, league, "Tidebreaker", "", "Two Hand Maces", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("no base: err = %v", err)
	}
	// Corrupted item, only uncorrupted line: used, and labelled.
	q, err := n.Unique(ctx, league, "Greentusk", "Sanctuary Sword", "One Hand Swords", true)
	if err != nil || !strings.Contains(q.Name, "uncorrupted") {
		t.Errorf("corrupted fallback = %+v, %v", q, err)
	}
}

func TestPickUniqueLinePrefersCorruptionState(t *testing.T) {
	lines := []NinjaItemLine{
		{Name: "X", BaseType: "B", PrimaryValue: 1, ListingCount: 50},
		{Name: "X", BaseType: "B", PrimaryValue: 9, ListingCount: 3, Corrupted: true},
	}
	if l := pickUniqueLine(lines, "x", "b", true); l == nil || l.PrimaryValue != 9 {
		t.Errorf("corrupted pick = %+v", l)
	}
	if l := pickUniqueLine(lines, "X", "B", false); l == nil || l.PrimaryValue != 1 {
		t.Errorf("uncorrupted pick = %+v", l)
	}
}

func TestScoutRates(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	_, sc := newClients(t, s)
	r, err := sc.Rates(context.Background(), league)
	if err != nil {
		t.Fatal(err)
	}
	if !near(r.ExaltedPerDivine, 69.96128923441064) || !near(r.ChaosPerDivine, 16.875729034369215) || r.Source != NameScout {
		t.Fatalf("rates = %+v", r)
	}
	if !near(r.Values["mirror"], 6363.0605/69.96128923441064) || !near(r.Values["exalted"], 1/69.96128923441064) {
		t.Errorf("values = %v", r.Values)
	}
	if _, err := sc.Rates(context.Background(), "No Such League"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown league: %v", err)
	}
}

func TestScoutCurrencyAndUnique(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	_, sc := newClients(t, s)
	ctx := context.Background()
	q, err := sc.Currency(ctx, league, "divine")
	if err != nil {
		t.Fatal(err)
	}
	if !near(q.Divine, 74.95738214652468/69.96128923441064) || q.Name != "Divine Orb" {
		t.Errorf("divine = %+v", q)
	}
	if _, err := sc.Currency(ctx, league, "unknown-orb"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown currency: %v", err)
	}
	q, err = sc.Unique(ctx, league, "Sadist's Mercy", "Flanged Mace", "One Hand Maces")
	if err != nil {
		t.Fatal(err)
	}
	if !near(q.Divine, 315.0030000011909/69.96128923441064) || q.Listings != 4 {
		t.Errorf("unique = %+v", q)
	}
	if !strings.Contains(s.last(), "category=weapon") || !strings.Contains(s.last(), "search=Sadist%27s+Mercy") {
		t.Errorf("request = %q", s.last())
	}
	if _, err := sc.Unique(ctx, league, "Sadist's Mercy", "Runeforged Flanged Mace", "One Hand Maces"); !errors.Is(err, ErrNotFound) {
		t.Errorf("wrong base: %v", err)
	}
	if _, err := sc.Unique(ctx, league, "Kaom's Heart", "Conqueror Plate", "Unknown Class"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown class: %v", err)
	}
}

func TestNinjaLeagueSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Conquerors of Wraeclast":        "conquerorsofwraeclast",
		"HC Conquerors of Wraeclast":     "conquerorsofwraeclasthc",
		"HC SSF Conquerors of Wraeclast": "conquerorsofwraeclasthcssf",
		"Standard":                       "standard",
	} {
		if got := NinjaLeagueSlug(in); got != want {
			t.Errorf("NinjaLeagueSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFlexFloat(t *testing.T) {
	var v struct{ A, B, C, D flexFloat }
	if err := json.Unmarshal([]byte(`{"A":1.5,"B":"2.25","C":null,"D":""}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != 1.5 || v.B != 2.25 || v.C != 0 || v.D != 0 {
		t.Errorf("got %+v", v)
	}
}

func TestTypeOrdering(t *testing.T) {
	if got := ninjaExchangeTypesFor("Greater Essence of Command", "Stackable Currency")[0]; got != "Essences" {
		t.Errorf("essence → %s", got)
	}
	if got := ninjaExchangeTypesFor("Lesser Iron Rune", "Augment")[0]; got != "Runes" {
		t.Errorf("rune → %s", got)
	}
	if got := ninjaExchangeTypesFor("Divine Orb", "Stackable Currency")[0]; got != "Currency" {
		t.Errorf("orb → %s", got)
	}
	all := ninjaExchangeTypesFor("Sacred Bloom", "Map Fragments")
	if all[0] != "Fragments" || len(all) != len(NinjaExchangeTypes) {
		t.Errorf("fragment order = %v", all)
	}
	if got := ninjaUniqueTypesFor("Body Armours")[0]; got != "UniqueArmours" {
		t.Errorf("armour → %s", got)
	}
	if got := ninjaUniqueTypesFor("Tablet")[0]; got != "UniqueTablets" {
		t.Errorf("tablet → %s", got)
	}
}

// poe.ninja may answer with another primary currency (e.g. exalted when a
// league's divine price is very low). Values are then in exalted and
// rates.divine is the number of divines one exalted is worth.
func TestNinjaNonDivinePrimary(t *testing.T) {
	const core = `"core":{"items":[],"rates":{"divine":0.014705882352941176,"chaos":4},"primary":"exalted","secondary":"divine"}`
	files := map[string]string{
		"exchange:Currency": `{` + core + `,
			"lines":[{"id":"divine","primaryValue":68,"volumePrimaryValue":6800},
			         {"id":"chaos","primaryValue":0.25},
			         {"id":"annul","primaryValue":136,"volumePrimaryValue":1360}],
			"items":[{"id":"annul","name":"Orb of Annulment","category":"Currency","detailsId":"orb-of-annulment"}]}`,
		"item:UniqueWeapons": `{` + core + `,
			"lines":[{"id":1,"name":"Tidebreaker","baseType":"Pointed Maul","primaryValue":34,"listingCount":12,"detailsId":"tidebreaker"}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := "item:" + r.URL.Query().Get("type")
		if strings.Contains(r.URL.Path, "/exchange/") {
			key = "exchange:" + r.URL.Query().Get("type")
		}
		b, ok := files[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(b))
	}))
	defer srv.Close()
	f := NewFetcher(srv.Client(), "pricerth-test", t.TempDir())
	f.Now = newTestClock().Now
	n := &Ninja{Fetcher: f, BaseURL: srv.URL}
	ctx := context.Background()

	r, err := n.Rates(ctx, league)
	if err != nil {
		t.Fatal(err)
	}
	if !near(r.ExaltedPerDivine, 68) || !near(r.ChaosPerDivine, 272) {
		t.Errorf("rates = %v ex/div, %v c/div; want 68, 272", r.ExaltedPerDivine, r.ChaosPerDivine)
	}
	for id, want := range map[string]float64{"divine": 1, "chaos": 0.25 / 68, "annul": 2} {
		if !near(r.Values[id], want) {
			t.Errorf("Values[%s] = %v, want %v", id, r.Values[id], want)
		}
	}

	q, err := n.Currency(ctx, league, "annul", "Orb of Annulment", "Stackable Currency", "")
	if err != nil {
		t.Fatal(err)
	}
	if !near(q.Divine, 2) || !near(q.Volume, 20) || !near(q.ExaltedPerDivine, 68) {
		t.Errorf("currency quote = %+v; want 2 divine, volume 20", q)
	}

	q, err = n.Unique(ctx, league, "Tidebreaker", "Pointed Maul", "Two Hand Maces", false)
	if err != nil {
		t.Fatal(err)
	}
	if !near(q.Divine, 0.5) || q.Listings != 12 {
		t.Errorf("unique quote = %+v; want 0.5 divine", q)
	}
}

// With the static exchange category the right overview is found in one
// request, even when name and class give no hint.
func TestNinjaCurrencyUsesStaticCategory(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	n, _ := newClients(t, s)
	q, err := n.Currency(context.Background(), league, "omen-of-the-ancients", "", "", "Ritual")
	if err != nil {
		t.Fatal(err)
	}
	if q.Divine != 2.5 || s.count() != 1 || !strings.Contains(s.last(), "type=Ritual") {
		t.Errorf("quote = %+v after %d requests (last %s)", q, s.count(), s.last())
	}

	// Unmapped or unknown categories fall back to the probe (Currency first).
	for _, cat := range []string{"Waystones", "Misc", "SomethingNew"} {
		s := newAPIServer(t)
		n, _ := newClients(t, s)
		if _, err := n.Currency(context.Background(), league, "chaos", "Chaos Orb", "", cat); err != nil {
			t.Errorf("%s: %v", cat, err)
		}
		if s.count() != 1 || !strings.Contains(s.last(), "type=Currency") {
			t.Errorf("%s: %d requests, last %s", cat, s.count(), s.last())
		}
		s.Close()
	}
}

func TestNinjaExchangeType(t *testing.T) {
	for _, c := range []struct{ cat, id, want string }{
		{"Currency", "exalted", "Currency"},
		{"Essences", "greater-essence-of-command", "Essences"},
		{"Ritual", "omen-of-refreshment", "Ritual"},
		{"Runes", "craiceanns-rune-of-warding", "Runes"},
		{"Forgemarks", "crimson-iron", "Forgemarks"},
		{"UncutGems", "uncut-skill-gem-19", "UncutGems"},
		{"Abyss", "gnawed-jawbone", "Abyss"},
		{"Vaal", "architects-orb", "Currency"},
		{"Vaal", "soul-core-of-tacati", "SoulCores"},
		{"Vaal", "atziris-soul-core-of-devotion", "SoulCores"},
		{"Fragments", "idol-of-estazunti", "Idols"},
		{"Fragments", "runic-splinter", "Fragments"},
		{"Waystones", "waystone-1", ""},
		{"Misc", "x", ""},
		{"", "exalted", ""},
	} {
		if got := NinjaExchangeType(c.cat, c.id); got != c.want {
			t.Errorf("NinjaExchangeType(%q, %q) = %q, want %q", c.cat, c.id, got, c.want)
		}
	}
}

// Rows marked "live" were verified on poe.ninja (HTTP 200); the others
// follow the same verified pattern.
func TestNinjaPageURLs(t *testing.T) {
	const base = "https://poe.ninja/poe2/economy/conquerorsofwraeclast/"
	for _, c := range []struct{ typ, details, name, want string }{
		{"Currency", "", "Divine Orb", base + "currency/divine-orb"},                                               // live
		{"Currency", "", "Orb of Alchemy", base + "currency/orb-of-alchemy"},                                       // live
		{"Currency", "", "Artificer's Orb", base + "currency/artificers-orb"},                                      // live
		{"Currency", "", "Greater Exalted Orb", base + "currency/greater-exalted-orb"},                             // live
		{"Ritual", "", "Omen of Refreshment", base + "omens/omen-of-refreshment"},                                  // live
		{"Essences", "", "Greater Essence of Command", base + "essences/greater-essence-of-command"},               // live
		{"Runes", "", "Greater Desert Rune", base + "runes/greater-desert-rune"},                                   // live
		{"UncutGems", "uncut-skill-gem-level-19", "Uncut Skill Gem", base + "uncut-gems/uncut-skill-gem-level-19"}, // live
		{"UncutGems", "", "Uncut Skill Gem (Level 19)", base + "uncut-gems/uncut-skill-gem-level-19"},
		{"Abyss", "", "Gnawed Jawbone", base + "abyssal-bones/gnawed-jawbone"},
		{"Delirium", "", "Diluted Liquid Ire", base + "liquid-emotions/diluted-liquid-ire"},
		{"SoulCores", "", "Soul Core of Tacati", base + "soul-cores/soul-core-of-tacati"},
		{"Fragments", "", "Kulemak's Invitation", base + "fragments/kulemaks-invitation"},
		{"Currency", "divine-orb", "", base + "currency/divine-orb"},
		{"Breach", "breachstone", "Breachstone", ""},
		{"Verisium", "", "Verisium Crest", ""},
		{"Currency", "", "", ""},
	} {
		if got := NinjaExchangePageURL(league, c.typ, c.details, c.name); got != c.want {
			t.Errorf("NinjaExchangePageURL(%s, %q, %q) = %q, want %q", c.typ, c.details, c.name, got, c.want)
		}
	}
	if got := NinjaExchangePageURL("HC "+league, "Currency", "", "Divine Orb"); got != "https://poe.ninja/poe2/economy/conquerorsofwraeclasthc/currency/divine-orb" {
		t.Errorf("hardcore url = %q", got)
	}
	if got := uniquePageURL(league, "UniqueArmours", "kaoms-heart-conqueror-plate"); got != base+"unique-armours/kaoms-heart-conqueror-plate" {
		t.Errorf("unique url = %q", got)
	}
	for in, want := range map[string]string{"Artificer's Orb": "artificers-orb", "  A -- b  ": "a-b", "Maraketh’s Rune": "marakeths-rune"} {
		if got := NinjaItemSlug(in); got != want {
			t.Errorf("NinjaItemSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNinjaCurrencyURLFromDetailsID(t *testing.T) {
	s := newAPIServer(t)
	defer s.Close()
	n, _ := newClients(t, s)
	q, err := n.Currency(context.Background(), league, "uncut-skill-gem-12", "Uncut Skill Gem", "", "UncutGems")
	if err != nil {
		t.Fatal(err)
	}
	if q.URL != "https://poe.ninja/poe2/economy/conquerorsofwraeclast/uncut-gems/uncut-skill-gem-level-12" {
		t.Errorf("url = %q", q.URL)
	}
}
