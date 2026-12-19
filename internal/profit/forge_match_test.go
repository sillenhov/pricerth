package profit

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"pricerth/internal/price"
)

func raptorOffer(seller string, finished bool, ilvl, phys, attack, bolt int, ask float64) price.Listing {
	c := forgeRecipes[2].item(finished)
	return price.Listing{ID: seller, Seller: seller, Divine: ask, Item: &price.ItemSummary{
		Class: c.Class, Name: c.Name, BaseType: c.Base, Rarity: c.Rarity, ItemLevel: ilvl,
		Mods: []price.ItemMod{
			{Domain: "implicit", Text: fmt.Sprintf("%d%% increased Bolt Speed", bolt), Value: float64(bolt)},
			{Domain: "explicit", Text: fmt.Sprintf("%d%% increased Physical Damage", phys), Value: float64(phys)},
			{Domain: "explicit", Text: fmt.Sprintf("%d%% increased Attack Speed", attack), Value: float64(attack)},
			{Domain: "explicit", Text: "30% reduced Reload speed", Value: -30},
		},
	}}
}

func raptorReport() Report {
	f := &ForgePrices{ForgeRecipe: forgeRecipes[2], Start: .01, Ore: .10, Crest: .01, index: 1}
	r := Report{Rates: price.Rates{ExaltedPerDivine: 100}}
	r.Markets.Leads = []MarketLead{{Buy: f.Name, Sell: f.Upgrade, Forge: f, Cost: .12, Proceeds: .50, Profit: .38, CheckedAsks: true}}
	r.recipeStock = []price.Listing{
		raptorOffer("base", false, 67, 49, 31, 22, .01),
		raptorOffer("one", true, 81, 51, 34, 25, .61),
		raptorOffer("two", true, 70, 50, 32, 23, .71),
		raptorOffer("three", true, 82, 51, 34, 25, .80),
	}
	return r
}

func TestRampartRaptorMatchesEachPurchase(t *testing.T) {
	r := raptorReport()
	budget := price.Amount{Value: 12, Unit: price.UnitExalted}
	r.recipeStock = append(r.recipeStock,
		raptorOffer("low", false, 8, 58, 38, 24, .01),
		raptorOffer("other", false, 71, 45, 35, 28, .01),
		raptorOffer("weak", false, 72, 44, 30, 27, .01))
	deals := r.Ranked(budget)
	if len(deals) != 1 || deals[0].Buy[0].ID != "base" || math.Abs(deals[0].Gain-.18) > 1e-8 {
		t.Fatalf("reused the headline margin on unmatched bases: %+v", deals)
	}
	e := deals[0].Market.Forge.Evidence
	if !e.Supported() || e.EquipLevel != 38 || e.LowLevel != 70 || e.HighLevel != 82 || e.Sellers != 3 || e.LowestAsk != .61 ||
		!strings.Contains(e.Rolls, "49% physical damage · 31% attack speed · 22% bolt speed") {
		t.Fatalf("wrong comparison for the item level 67 base: %+v", e)
	}
	// Comparable asks in a low item level range can support a separate estimate.
	for i := range 3 {
		r.recipeStock = append(r.recipeStock, raptorOffer(fmt.Sprint("low-upgrade-", i), true, 10+i, 58, 39, 23, .90))
	}
	deals = r.Ranked(budget)
	if len(deals) != 2 || deals[0].Buy[0].ID != "low" || math.Abs(deals[0].Gain-.33) > 1e-8 ||
		deals[1].Buy[0].ID != "base" || math.Abs(deals[1].Gain-.18) > 1e-8 || r.Markets.Leads[0].Forge.Evidence != nil {
		t.Fatalf("expected two independent estimates: %+v", deals)
	}
	if len(r.Ranked(price.Amount{Value: 11, Unit: price.UnitExalted})) != 0 {
		t.Fatal("ignored material cost")
	}
}

func TestForgeNeedsThreeIndependentComparableSellers(t *testing.T) {
	for name, change := range map[string]func(l *price.Listing){
		"same seller":              func(l *price.Listing) { l.Seller = "ONE" },
		"input seller":             func(l *price.Listing) { l.Seller = "BASE" },
		"unreliable ask":           func(l *price.Listing) { l.Status = price.ListingBait },
		"other stage":              func(l *price.Listing) { l.Item.BaseType = "Runemastered Tense Crossbow" },
		"unknown item level":       func(l *price.Listing) { l.Item.ItemLevel = 0 },
		"beyond comparison window": func(l *price.Listing) { l.Item.ItemLevel = 83 },
		"weaker damage":            func(l *price.Listing) { l.Item.Mods[1].Value = 40 },
		"faster attacks":           func(l *price.Listing) { l.Item.Mods[2].Value = 39 },
		"faster bolts":             func(l *price.Listing) { l.Item.Mods[0].Value = 30 },
		"missing roll":             func(l *price.Listing) { l.Item.Mods = l.Item.Mods[:2] },
		"rune":                     func(l *price.Listing) { l.Item.Mods[3].Domain = "rune" },
		"corrupted":                func(l *price.Listing) { l.Item.Corrupted = true },
		"additional quality":       func(l *price.Listing) { l.Item.Quality = 20 },
		"extra socket":             func(l *price.Listing) { l.Item.Sockets = 1; l.Item.SocketContentsKnown = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := raptorReport()
			change(&r.recipeStock[3])
			if len(r.Ranked(price.Amount{Value: 1, Unit: price.UnitDivine})) != 0 {
				t.Fatal("unmatched sale turned into a recommendation")
			}
		})
	}
}

func TestForgeResaleCapsAndUnsupportedBases(t *testing.T) {
	budget := price.Amount{Value: 1, Unit: price.UnitDivine}
	r := raptorReport()
	r.Markets.Leads[0].Forge.index = .55
	if deals := r.Ranked(budget); len(deals) != 1 || deals[0].Market.Proceeds != .27 {
		t.Fatal("exceeded half the fresh index rounded down", deals)
	}
	// A much better item priced below the cost threshold competes even
	// if it cannot be one of the three comparable rolls.
	r.recipeStock = append(r.recipeStock, raptorOffer("better", true, 45, 60, 40, 30, .47))
	if len(r.Ranked(budget)) != 0 {
		t.Fatal("ignored cheaper stronger competition")
	}
	stronger := r.recipeStock[len(r.recipeStock)-1].Item
	stronger.Sockets, stronger.OccupiedSockets, stronger.SocketContentsKnown = 1, 1, true
	stronger.Mods = append(stronger.Mods, price.ItemMod{Domain: "rune", Text: "18% increased Physical Damage", Value: 18})
	if len(r.Ranked(budget)) != 0 {
		t.Fatal("a cheaper stronger competitor with runes still caps resale")
	}
	for name, change := range map[string]func(r *Report){
		"index only":    func(r *Report) { r.Markets.Leads[0].CheckedAsks = false },
		"no index":      func(r *Report) { r.Markets.Leads[0].Forge.index = 0 },
		"no base rolls": func(r *Report) { r.recipeStock[0].Item.Mods = nil },
		"unknown sockets": func(r *Report) {
			for _, l := range r.recipeStock {
				l.Item.Sockets = 2
			}
		},
		"filled sockets": func(r *Report) {
			for _, l := range r.recipeStock {
				l.Item.SocketContentsKnown = true
				l.Item.Sockets = 2
				l.Item.OccupiedSockets = 1
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := raptorReport()
			change(&r)
			if len(r.Ranked(budget)) != 0 {
				t.Fatal("fell back to generic recipe profit")
			}
		})
	}
}

func TestForgeArmourRolls(t *testing.T) {
	for name, tc := range map[string]struct {
		mods  []price.ItemMod
		label string
	}{
		"Enfolding Dawn": {[]price.ItemMod{
			{Domain: "explicit", Text: "80% increased Armour and Energy Shield", Value: 80},
			{Domain: "explicit", Text: "+100 to Spirit", Value: 100},
			{Domain: "explicit", Text: "+11% to all Elemental Resistances", Value: 11},
		}, "80% armour and ES · +11% all elemental res"},
		"Lochtonial Caress": {[]price.ItemMod{
			{Domain: "explicit", Text: "12% increased Skill Speed", Value: 12},
			{Domain: "explicit", Text: "14% reduced maximum Mana", Value: -14},
			{Domain: "explicit", Text: "+55 to maximum Life", Value: 55},
			{Domain: "explicit", Text: "+21 to Armour", Value: 21},
		}, "12% skill speed · +55 life · 14% reduced mana · +21 armour"},
	} {
		t.Run(name, func(t *testing.T) {
			var f ForgePrices
			for _, recipe := range forgeRecipes {
				if recipe.Name == name {
					f = ForgePrices{ForgeRecipe: recipe, index: 1}
				}
			}
			item := price.ItemSummary{Name: name, Class: f.Class, Rarity: "Unique", BaseType: f.Base, ItemLevel: 70, Mods: tc.mods}
			base := price.Listing{Seller: "base", Item: &item}
			upgrade := item
			upgrade.BaseType = f.Upgrade
			r := Report{}
			for i := range 3 {
				r.recipeStock = append(r.recipeStock, price.Listing{Seller: fmt.Sprint(i), Item: &upgrade, Divine: .9})
			}
			if e := r.forgeEvidence(f, base); !e.Supported() || e.Rolls != tc.label || e.EquipLevel != 38 {
				t.Fatalf("bad evidence: %+v", e)
			}
		})
	}
}
