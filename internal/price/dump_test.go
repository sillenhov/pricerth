package price

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// ---- recording a pool for tests (PRICERTH_DUMP_POOL) ----

// A recorded pool's Result (the chest: listings of quality 18 to 20, their properties at 20 %
// quality in the summaries) dumped and loaded back with loadPoolCase: the same listings (their
// ids hashed), ages and searches, the same estimate and the same V0.
func TestDumpPoolRoundTrip(t *testing.T) {
	pc := loadPoolCase(t, "chest_pandemonium_carapace")
	res := &Result{Item: pc.item, League: testLeague, Mine: pc.rv.mine, Compared: slices.Clone(pc.rv.pool), EstimatedAt: poolNow}
	for i := range res.Compared {
		res.Compared[i].search = []string{"exact", "near"}[i%2]
	}
	path := filepath.Join(t.TempDir(), "pool.json")
	if err := DumpPool(path, res); err != nil {
		t.Fatal(err)
	}
	back := loadPoolCaseAt(t, "chest_pandemonium_carapace", path)
	if back.compared != pc.compared || len(back.rv.pool) != len(pc.rv.pool) {
		t.Fatalf("compared %d of %d, want %d of %d", back.compared, len(back.rv.pool), pc.compared, len(pc.rv.pool))
	}
	for i, l := range back.rv.pool {
		o := pc.rv.pool[i]
		if l.ID != dumpID(o.ID) || l.Divine != o.Divine || l.Amount != o.Amount || l.Currency != o.Currency ||
			math.Abs(l.Indexed.Sub(o.Indexed).Seconds()) > 1e-3 || !slices.Equal(l.Item.Props, o.Item.Props) {
			t.Errorf("listing %d: %+v\nwas %+v", i, l, o)
			break
		}
	}
	estimate := func(c poolCase) poolEstimate {
		ls := slices.Clone(c.rv.pool)
		for i := range ls {
			cmp := compareIn(c.class, c.rv.mine, ls[i].Item)
			ls[i].Cmp = &cmp
		}
		return estimatePoolWith(ls, c.class, poolNow, defaultParams())
	}
	if a, b := estimate(back), estimate(pc); a.Value != b.Value || a.N != b.N || a.Slope != b.Slope || a.Support != b.Support {
		t.Errorf("estimate %+v, was %+v", a, b)
	}
	_, _, _, _, v0 := back.rv.Model()
	if _, _, _, _, want := pc.rv.Model(); v0 != want {
		t.Errorf("V0 %v, was %v", v0, want)
	}
	var f poolFile
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.Class != "Body Armours" || f.Name != pc.item.Name || f.Mine.Props[0] != (ItemProp{"Energy Shield", 747}) ||
		f.Listings[0].Search != "exact" || f.Listings[1].Search != "near" {
		t.Errorf("file: name %q, class %q, mine %v, searches %q %q", f.Name, f.Class, f.Mine.Props, f.Listings[0].Search, f.Listings[1].Search)
	}
}

// The file holds no seller, account, whisper or hideout data: no such key
// and no account tag ("#1234"), whatever the Result carries.
func TestDumpPoolNoSellerData(t *testing.T) {
	pc := loadPoolCase(t, "skull_whorl")
	res := &Result{Item: pc.item, League: testLeague, Mine: pc.rv.mine, Compared: slices.Clone(pc.rv.pool), EstimatedAt: poolNow}
	for i := range res.Compared {
		res.Compared[i].Seller = "seller-key-0123"
		res.Compared[i].CurrencyName = "Divine Orb"
	}
	path := filepath.Join(t.TempDir(), "pool.json")
	if err := DumpPool(path, res); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				keys = append(keys, k)
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	walk(doc)
	for _, k := range keys {
		if l := strings.ToLower(k); strings.Contains(l, "seller") || strings.Contains(l, "account") || strings.Contains(l, "whisper") ||
			strings.Contains(l, "hideout") || strings.Contains(l, "stash") || strings.Contains(l, "character") {
			t.Errorf("key %q in the file", k)
		}
	}
	if regexp.MustCompile(`#\d{4}\b`).Match(raw) || strings.Contains(string(raw), "seller-key") {
		t.Error("an account tag or a seller key in the file")
	}
}

// A Result without a pool (no compared listing with its item) is not
// written; the environment variable unset writes nothing.
func TestDumpPoolNothingToWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pool.json")
	if err := DumpPool(path, &Result{Item: rareHelmet()}); err == nil {
		t.Error("no error for a Result without a pool")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
	t.Setenv(DumpPoolEnv, "")
	var msg strings.Builder
	DumpPoolFromEnv(&Result{Item: rareHelmet()}, &msg)
	if msg.Len() != 0 {
		t.Errorf("unset: %q", msg.String())
	}
	t.Setenv(DumpPoolEnv, path)
	DumpPoolFromEnv(&Result{Item: rareHelmet()}, &msg)
	if !strings.Contains(msg.String(), "pool") {
		t.Errorf("set, no pool: %q", msg.String())
	}
}

// A check's own Result: every pooled listing carries the label of the
// search that found it first, and the dump keeps it.
func TestDumpPoolFromACheck(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.exact: listed(2, div(7), ladderListed(c.all...)), c.near: listed(10, div(6), ladderListed(c.all...))}
	})
	path := filepath.Join(t.TempDir(), "pool.json")
	if err := DumpPool(path, c.res); err != nil {
		t.Fatal(err)
	}
	var f poolFile
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	searches := map[string]int{}
	for _, l := range f.Listings {
		searches[l.Search]++
	}
	if len(f.Listings) != 12 || searches["exact"] != 2 || searches[c.nearLabel] != 10 || f.Class != c.item.Class {
		t.Errorf("%d listings, searches %v, class %q", len(f.Listings), searches, f.Class)
	}
}
