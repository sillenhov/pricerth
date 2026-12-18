package price

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

func TestCapacityAndLimits(t *testing.T) {
	for _, class := range []string{"Rings", "Amulets", "Bows", "Helmets", "Boots", "Gloves", "Shields", "Body Armours"} {
		it := &parser.Item{Class: class, Rarity: parser.RarityRare, Advanced: true, Mods: []parser.Mod{{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Header: 1}, {Type: parser.ModExplicit, Affix: parser.AffixPrefix, Header: 1}, {Type: parser.ModRune, Text: "+1 Suffix Modifier allowed"}}}
		s := mineSummary(it, nil)
		if c := Capacity(s); !c.Known || c.Prefixes != 2 || c.Suffixes != 4 || c.SocketRoom != trade.ClassMaxSockets(class) {
			t.Fatalf("%s %+v", class, c)
		}
		it.Mods[2].Text = "Has 1 additional Prefix"
		if mineSummary(it, nil).SlotsKnown {
			t.Error("uncertain slots")
		}
		for _, p := range []*bool{&s.Fixed, &s.Corrupted, &s.Uncertain} {
			*p = true
			if _, ok := profileOf(s, class)[openSlotsKey]; ok || Capacity(s).Known {
				t.Error("unusable slot premium")
			}
			*p = false
		}
	}
}

func TestCapacityCache(t *testing.T) {
	var d trade.ItemDetails
	err := json.Unmarshal([]byte(`{"baseType":"Archon Crown","rarity":"Rare","ilvl":82,"sockets":[{}],"socketedItems":[],"properties":[{"name":"Energy Shield","values":[["123",1]]}],"explicitMods":[{"description":"+20 to Strength","mods":[{"name":"of the Bear","tier":"S3"}]}]}`), &d)
	if err != nil {
		t.Fatal(err)
	}
	s := listedItemSummaryWith(d, nil, nil, "Helmets")
	dir := t.TempDir()
	newResultCache(dir, nil).put("test", &queryResult{Saved: time.Now(), Listings: []listing{{Item: s, Build: s.CraftCopy()}}})
	got := newResultCache(dir, nil).get("test").Listings[0].Item
	if it := got.CraftCopy(); it == nil || it.Properties["Energy Shield"] != 123 || it.Mods[0].Header != 1 || Capacity(got).EmptySockets != 1 {
		t.Fatalf("%+v %+v", got, it)
	}
	d.SocketedItems = nil
	if Capacity(listedItemSummaryWith(d, nil, nil, "Helmets")).EmptyKnown {
		t.Error("missing socket occupants assumed empty")
	}
}
func TestCapacitySeparateMarkets(t *testing.T) {
	r, _ := bramblePool(t)
	res := Result{Item: r.item, Mine: r.mine, EstimatedAt: poolNow}
	before := *r.mine
	before.Quality = 0
	for i := range 18 {
		it := *r.mine
		it.Name = fmt.Sprintf("peer %d", i)
		if i < 6 {
			it.OpenPrefixes = 1
		}
		if i >= 12 {
			it.Quality = 0
		}
		c := compareIn(r.item.Class, r.mine, &it)
		res.Compared = append(res.Compared, Listing{Seller: it.Name, Item: &it, Status: ListingUsed, Cmp: &c, Divine: []float64{25, 20, 10}[i/6]})
	}
	p := res.SlotPremiums()
	if len(p) != 1 || p[0].Side != "Open prefix" || p[0].With != 6 {
		t.Fatalf("%+v", p)
	}
	base := Listing{Seller: "outside", Item: &before}
	a, _ := res.StageBenchmark(context.Background(), base, &before)
	b, _ := res.StageBenchmark(context.Background(), base, r.mine)
	if !a.Supported || !b.Supported || a.Fair != 10 || b.Fair != 20 || b.Near != 6 {
		t.Fatalf("before %v after %v", a.Fair, b.Fair)
	}
}

// Use the original held-out pools and exclude shared listings from training.
// These bounded experiments are diagnostics only. A missing class cannot pass.
func TestCapacityCalibration(t *testing.T) {
	dir := os.Getenv("PRICERTH_CALIB_DIR")
	if dir == "" {
		t.Skip("requires recorded pools")
	}
	pools := loadCalibPools(t, dir)
	names := map[string]int{}
	for i, p := range pools {
		names[p.name] = i
	}
	var rows []marketExample
	classes := map[string]int{}
	calibCasePools(pools, modvalue.DefaultOpenSlotValue, func(p calibPool, y int, fate string, ls []Listing) {
		e := estimatePoolWith(ls, p.class, poolNow, defaultParams())
		if e.Value <= 0 {
			return
		}
		s := p.members[y].Item
		x := example(e, p.members[y].Divine, fate == "sold", names[p.name])
		x.x = capacityFeatures(s, p.class)
		rows = append(rows, x)
		classes[p.class]++
	})
	var old, newErr float64
	var severe, newSevere, n int
	for i := range pools {
		fit := trainCorrection(trainingRows(rows, pools, i))
		for _, x := range rows {
			if !x.gone || x.pool != i {
				continue
			}
			d := x.residual
			d2 := d - predictCorrection(fit, x)
			old += math.Abs(d)
			newErr += math.Abs(d2)
			n++
			if d < -calibGross {
				severe++
			}
			if d2 < -calibGross {
				newSevere++
			}
		}
	}
	if n == 0 {
		t.Fatal("no held-out examples")
	}
	t.Logf("classes %v · disappeared %d · mean absolute log10 error %.4f → %.4f · severe overestimates %d → %d", classes, n, old/float64(n), newErr/float64(n), severe, newSevere)
}

func capacityFeatures(s *ItemSummary, class string) [7]float64 {
	x := [7]float64{1}
	if s.SlotsKnown && !s.Corrupted && !s.Fixed {
		x[1] = math.Log1p(float64(s.OpenPrefixes))
		x[2] = math.Log1p(float64(s.OpenSuffixes))
	}
	if s.ItemLevel >= 82 {
		x[3] = 1
	}
	if s.Quality > 20 || trade.ExtraSockets(class, s.Sockets) > 0 {
		x[4] = 1
	}
	best := 0
	for _, m := range s.Mods {
		if m.Tier == "P1" || m.Tier == "S1" {
			best++
			if m.Domain == "fractured" {
				x[5] = 1
			}
		}
	}
	x[6] = math.Log1p(float64(max(0, best-1)))
	return x
}

func TestCapacitySideEvidence(t *testing.T) {
	r, _ := bramblePool(t)
	subject := r.mine
	res := Result{Item: r.item, Mine: subject, EstimatedAt: poolNow}
	for i := range 24 {
		peer := *subject
		peer.Name = fmt.Sprintf("peer %d", i)
		switch i / 6 {
		case 0:
			peer.OpenPrefixes = 1
		case 1:
			peer.OpenSuffixes = 1
		case 2:
			peer.OpenSuffixes = 1
			peer.Sockets++
		}
		c := compareIn(r.item.Class, subject, &peer)
		res.Compared = append(res.Compared, Listing{Seller: peer.Name, Item: &peer, Status: ListingUsed, Cmp: &c, Divine: []float64{25, 21, 100, 20}[i/6]})
	}
	diff := res.SlotPremiums()
	if len(diff) != 2 || diff[0].OpenAsk != 25 || diff[1].OpenAsk != 21 || diff[1].Without != 6 || diff[1].ClosedAsk != 20 || diff[1].With != 6 {
		t.Fatal(diff)
	}
}

func TestCapacityStackedRunes(t *testing.T) {
	for _, stat := range []string{"Physical Damage", "Armour, Evasion and Energy Shield"} {
		line := func(n int) ItemMod { return ItemMod{Domain: "rune", Text: fmt.Sprintf("%d%% increased %s", n, stat)} }
		a := &ItemSummary{Sockets: 2, Mods: []ItemMod{line(18), line(18)}}
		b := &ItemSummary{Sockets: 2, Mods: []ItemMod{line(36)}}
		if !SamePreparation(a, b) {
			t.Error(stat)
		}
		b.Mods[0] = line(18)
		if SamePreparation(a, b) {
			t.Error("one rune priced as two")
		}
	}
}
