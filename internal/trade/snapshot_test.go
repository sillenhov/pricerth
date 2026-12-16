package trade

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

// These tests build queries with the real stat index and game data from the
// 1.0 API snapshots in internal/gamedata/testdata, so a stat id the trade site
// does not list cannot hide behind a fake matcher.

const gamedataTestdata = "../gamedata/testdata"

// snapshotStatIDs is every stat id listed in stats.json (pseudo ids included).
func snapshotStatIDs(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(gamedataTestdata, "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result []struct {
			Entries []struct {
				ID string `json:"id"`
			} `json:"entries"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, c := range resp.Result {
		for _, e := range c.Entries {
			ids[e.ID] = true
		}
	}
	if len(ids) == 0 {
		t.Fatal("no stat ids in stats.json")
	}
	return ids
}

func snapshotIndex(t *testing.T) *stats.Index {
	t.Helper()
	ix, err := stats.LoadFile(filepath.Join(gamedataTestdata, "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

// snapshotGame is a real *gamedata.Data whose static data is static.json,
// read from a fresh disk cache. Any request to its API fails the test.
func snapshotGame(t *testing.T) *gamedata.Data {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(gamedataTestdata, "static.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "static.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected game data request %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	game := gamedata.New(dir)
	game.BaseURL = srv.URL
	if err := game.LoadStatic(context.Background()); err != nil {
		t.Fatal(err)
	}
	return game
}

func clipboardFixtures(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, dir := range []string{"game", "thirdparty"} {
		m, err := filepath.Glob(filepath.Join("..", "parser", "testdata", "clipboard", dir, "*.txt"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range m {
			if filepath.Base(f) != "THIRD_PARTY_NOTICES.txt" { // licence text, not an item
				files = append(files, f)
			}
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		t.Fatal("no clipboard fixtures")
	}
	return files
}

// TestFixtureQueriesUseListedStats builds the query (every search of its
// ladder included: see ladderSearches) for every clipboard fixture with the real stat index and game data, and
// checks every stat filter id against stats.json and every other filter
// against filters.json. 1.0 lists no option blocks, so no stat filter may
// carry an option value.
func TestFixtureQueriesUseListedStats(t *testing.T) {
	ix := snapshotIndex(t)
	game := snapshotGame(t)
	statIDs := snapshotStatIDs(t)
	valid := validFilters(t)

	fixtures, searches, exchanges, statFilters, optionIDs, invalid := 0, 0, 0, 0, 0, 0
	checkStats := func(name string, req *SearchRequest) {
		searches++
		for _, g := range req.Query.Stats {
			for _, f := range g.Filters {
				statFilters++
				if strings.Contains(f.ID, "|") {
					optionIDs++
				}
				if !statIDs[f.ID] {
					invalid++
					t.Errorf("%s: stat id %q is not listed in stats.json", name, f.ID)
				}
				if f.Value != nil && f.Value.Option != 0 {
					t.Errorf("%s: stat %q sends option %d; 1.0 has no option blocks", name, f.ID, f.Value.Option)
				}
			}
		}
	}
	for _, path := range clipboardFixtures(t) {
		name := filepath.Join(filepath.Base(filepath.Dir(path)), filepath.Base(path))
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		item, err := parser.Parse(string(b))
		if err != nil || item == nil {
			t.Errorf("%s: parse: %v", name, err)
			continue
		}
		fixtures++
		p := BuildQuery(item, ix, game)
		if p.Kind == KindExchange {
			exchanges++
			continue
		}
		checkStats(name, p.Search)
		validateSearch(t, name, p.Search, valid)
		for i, s := range ladderSearches(p.Ladder) {
			at := fmt.Sprintf("%s (ladder %d %s)", name, i, s.Kind)
			checkStats(at, s.Search)
			validateSearch(t, at, s.Search, valid)
		}
	}
	t.Logf("%d fixtures (%d searches incl. ladders, %d exchange), %d stat filters checked (%d option ids), invalid ids found = %d",
		fixtures, searches, exchanges, statFilters, optionIDs, invalid)
	if statFilters == 0 || optionIDs == 0 {
		t.Errorf("checked %d stat filters, %d option ids: the fixtures should exercise both", statFilters, optionIDs)
	}
}

// Option stats: the exact listed id, bounded by the number when the text has
// one, bare when it is a pure selector, and two options never merge.
func TestOptionStatFilters(t *testing.T) {
	ix := snapshotIndex(t)
	E := parser.ModExplicit
	amulet := &parser.Item{
		Class: "Amulets", Rarity: parser.RarityRare, Name: "Doom Charm", BaseType: "Gold Amulet", ItemLevel: 80,
		Mods: []parser.Mod{
			{Type: parser.ModEnchant, Text: "Allocates Doomsayer"},
			{Type: E, Tier: 1, Text: "+3 to Level of all Fireball Skills"},
			{Type: E, Tier: 1, Text: "+2 to Level of all Sacrifice Skills"},
		},
	}
	for i := range amulet.Mods {
		amulet.Mods[i].ItemClass = amulet.Class
	}
	p := BuildQuery(amulet, ix, gameStub{})
	got := map[string]*StatValue{}
	for _, g := range p.Search.Query.Stats {
		for _, f := range g.Filters {
			got[f.ID] = f.Value
		}
	}
	want := map[string]*StatValue{
		"enchant.stat_2954116742|57190": nil,
		"explicit.stat_448592698|57":    {Min: F(3)},
		"explicit.stat_448592698|10":    {Min: F(2)},
	}
	if len(got) != len(want) {
		t.Fatalf("stat filters = %v, want %v", keys(got), keys(want))
	}
	for id, w := range want {
		g, ok := got[id]
		switch {
		case !ok:
			t.Errorf("missing filter %s (got %v)", id, keys(got))
		case w == nil && g != nil:
			t.Errorf("%s value = %+v, want none", id, *g)
		case w != nil && (g == nil || g.Option != 0 || g.Min == nil || *g.Min != *w.Min):
			t.Errorf("%s value = %+v, want min %v", id, g, *w.Min)
		}
	}
}

type gameStub struct{}

func (gameStub) Category(class string) string     { return gamedata.ClassCategory(class) }
func (gameStub) ExchangeID(string) (string, bool) { return "", false }

func keys(m map[string]*StatValue) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// The fake matcher behind the golden queries must answer what the real index
// answers for every mod it knows, with the case's item class.
func TestFakeMatcherAgreesWithSnapshot(t *testing.T) {
	ix := snapshotIndex(t)
	statIDs := snapshotStatIDs(t)
	for key, m := range testMatcher {
		if !statIDs[m.ID] {
			t.Errorf("fake %q: id %q is not listed in stats.json", key, m.ID)
		}
	}
	seen := map[string]bool{}
	for _, tc := range queryCases() {
		for _, mod := range tc.item.Mods {
			key := string(mod.Type) + "|" + mod.Text
			fake, ok := testMatcher[key]
			if !ok {
				continue
			}
			seen[key] = true
			mod.ItemClass = tc.item.Class
			actual, ok := ix.Match(mod)
			if !ok || actual.ID != fake.ID || actual.Option != fake.Option || actual.Value != fake.Value {
				t.Errorf("%s %q: fake %s option %d value %v, real %s option %d value %v (found %v)",
					tc.name, key, fake.ID, fake.Option, fake.Value, actual.ID, actual.Option, actual.Value, ok)
			}
		}
	}
	for key := range testMatcher {
		if !seen[key] {
			t.Errorf("fake %q is used by no query case", key)
		}
	}
}
