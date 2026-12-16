package price

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// m2 (Q1f): a reduced local line changed on its own, its hybrid partner
// kept, is a local change valued through the property it feeds. The Kraken
// Breaker with "10% reduced Attack Speed" for its "15% reduced Attack
// Speed": the DPS rises, Δu is the DPS term alone (no slot changes), and it
// reads more than V0. The Energy Shield chest with "10% reduced Energy
// Shield" added: its Energy Shield falls, it reads less than V0.
func TestReducedLocalLineAlone(t *testing.T) {
	it := sampleItem(t, "items2_twomace_2div__06_Kraken_Breaker.txt")
	rv := handRevaluer(t, it)
	at := slices.IndexFunc(it.Mods, func(m parser.Mod) bool { return m.Text == "15% reduced Attack Speed" })
	if at < 0 {
		t.Fatal("no reduced attack speed line")
	}
	h := *it
	h.Mods = slices.Clone(it.Mods)
	h.Mods[at].Text, h.Mods[at].Values = "10% reduced Attack Speed", []float64{10}
	if v := rv.unpriced(&h); v != UnpricedDPS {
		t.Errorf("the reduced line changed alone is not a local change: %q", v)
	}
	ph := withProps(t, it, &h)
	du := rv.unitsOver(ph)
	ddps := DPSUnits * math.Log(weaponDPS(ph)/weaponDPS(it))
	_, _, _, _, v0 := rv.Model()
	if v := rv.Value(&h); ddps <= 0 || math.Abs(du-ddps) > 1e-9 || v.Unpriced != "" || v.Divine <= v0 {
		t.Errorf("10%% reduced Attack Speed: Δu %.4f, DPS term %.4f; %+v, V0 %v", du, ddps, v, v0)
	}

	pc := loadPoolCase(t, "chest_pandemonium_carapace")
	_, _, _, _, v0 = pc.rv.Model()
	ch := withText(pc.item, parser.ModExplicit, "10% reduced Energy Shield")
	if v := pc.rv.unpriced(ch); v != UnpricedDefences {
		t.Errorf("chest: the reduced line alone is not a local change: %q", v)
	}
	if v := pc.rv.Value(ch); v.Unpriced != "" || v.Divine >= v0 || v.Divine <= 0 {
		t.Errorf("chest with 10%% reduced Energy Shield: %+v, V0 %v", v, v0)
	}
}

// m2 (Q10): with the advice budget spent, CanWiden is true when the next
// search is cached (a cached search is free), and Widen then adds its
// listings without sending anything.
func TestCanWidenBudgetSpentNextCached(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)),
			c.w1: listed(12, div(1), ladderListed(c.less1...))}
	})
	rv := c.revaluer(t)
	for i := range MaxAdviceSearches {
		name, _, _ := strings.Cut(widenNames[i], ":")
		if _, err := rv.Search(context.Background(), withoutLine(c.item, name), nil); err != nil {
			t.Fatalf("search %d: %v", i, err)
		}
	}
	next := rv.widenSearches(rv.r.plan.Ladder)
	if len(next) == 0 || ladderWhat(next[0]) != c.w1Label {
		t.Fatalf("next searches %d", len(next))
	}
	// Another call (a second check of the item) cached it.
	key := cacheKey("search", rv.r.league, next[0].Search)
	if _, _, err := rv.r.cache.do(context.Background(), key, func(ctx context.Context) (*queryResult, bool, error) {
		return rv.r.search(ctx, next[0].Search)
	}); err != nil {
		t.Fatal(err)
	}
	sent := c.ls.api.count("search")
	if !rv.CanWiden() {
		t.Error("budget spent, the next search cached: CanWiden false")
	}
	added, tried, err := rv.Widen(context.Background(), nil)
	if added != 12 || err != nil || len(tried) != 1 || strings.Contains(tried[0], "not sent") || c.ls.api.count("search") != sent {
		t.Errorf("Widen from the cache: %d, %q, %v; %d sent", added, tried, err, c.ls.api.count("search")-sent)
	}
}

// m2 (Q13): the dump of a check whose own item is below 20 % quality (the
// Gale Thunder bow, quality 0) writes its properties as printed and loads
// back to the same summary, units and V0.
func TestDumpPoolRoundTripBelowFullQuality(t *testing.T) {
	const name = "bow_500__03_Gale_Thunder"
	pc := weaponPoolCase(t, name)
	if pc.rv.mine.Quality >= 20 {
		t.Fatalf("quality %d", pc.rv.mine.Quality)
	}
	res := &Result{Item: pc.item, League: testLeague, Mine: pc.rv.mine, Compared: slices.Clone(pc.rv.pool), EstimatedAt: poolNow}
	path := filepath.Join(t.TempDir(), "pool.json")
	if err := DumpPool(path, res); err != nil {
		t.Fatal(err)
	}
	var f, src poolFile
	for p, into := range map[string]*poolFile{path: &f, filepath.Join("testdata", "weapon_pools", name+".pool.json"): &src} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatal(err)
		}
	}
	for i, p := range f.Mine.Props {
		if math.Abs(p.Value-src.Mine.Props[i].Value) > 1e-9 {
			t.Errorf("the file's %s is %v, printed %v", p.Name, p.Value, src.Mine.Props[i].Value)
		}
	}
	back := loadPoolCaseAt(t, name, path)
	if !slices.Equal(back.rv.mine.Props, pc.rv.mine.Props) {
		t.Errorf("mine back %v, was %v", back.rv.mine.Props, pc.rv.mine.Props)
	}
	_, _, _, _, v0 := back.rv.Model()
	if _, _, _, _, want := pc.rv.Model(); v0 != want {
		t.Errorf("V0 %v, was %v", v0, want)
	}
}

// m4: the dump writes no live trade id: each listing's id is the first 16
// hex characters of its SHA-256, the same id the same digits.
func TestDumpPoolHashesListingIDs(t *testing.T) {
	pc := loadPoolCase(t, "skull_whorl")
	res := &Result{Item: pc.item, League: testLeague, Mine: pc.rv.mine, Compared: slices.Clone(pc.rv.pool), EstimatedAt: poolNow}
	var live []string
	for i := range res.Compared {
		res.Compared[i].ID = "0f3c9a7be4d21c5e8a6b3f9d2c1e7a40" + string(rune('a'+i%26))
		live = append(live, res.Compared[i].ID)
	}
	path := filepath.Join(t.TempDir(), "pool.json")
	if err := DumpPool(path, res); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f poolFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Listings) != len(live) {
		t.Fatalf("%d listings, want %d", len(f.Listings), len(live))
	}
	for i, l := range f.Listings {
		sum := sha256.Sum256([]byte(live[i]))
		if want := hex.EncodeToString(sum[:])[:16]; l.ID != want {
			t.Errorf("listing %d: id %q, want %q", i, l.ID, want)
		}
	}
	if strings.Contains(string(raw), "0f3c9a7be4d21c5e") {
		t.Error("a live trade id in the file")
	}
}
