package main

import (
	"fmt"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/numfmt"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
)

// What the pricing knows about sockets, tablets, gems, a clearly better listing and a base type
// the trade site does not know.

// withSockets adds the Sockets row the estimator's comparison has when
// either item has a socket above its class maximum (price.compareIn; the
// demo compares with price.Compare, which has no class).
func withSockets(class string, mine, theirs *price.ItemSummary, c price.Comparison) price.Comparison {
	if trade.ExtraSockets(class, mine.Sockets) == 0 && trade.ExtraSockets(class, theirs.Sockets) == 0 {
		return c
	}
	d := price.PropDiff{Name: "Sockets", Mine: float64(mine.Sockets), Theirs: float64(theirs.Sockets)}
	switch {
	case mine.Sockets > 0 && theirs.Sockets > 0 && theirs.Sockets > mine.Sockets:
		d.Kind = price.DiffBetter
	case mine.Sockets > 0 && theirs.Sockets > 0 && theirs.Sockets < mine.Sockets:
		d.Kind = price.DiffWorse
	case mine.Sockets > 0 && theirs.Sockets > 0:
		d.Kind = price.DiffSame
	case mine.Sockets > 0:
		d.Kind = price.DiffMissing
	default:
		d.Kind = price.DiffExtra
	}
	c.Props = append(c.Props, d)
	return c
}

// sockPelt is a corrupted rare body armour with a third socket (a Vaal
// Orb's): the class takes two. Corrupted, it is compared as it is (no 20 %
// quality note).
var sockPelt = demoItem{
	class: "Body Armours",
	mine: func() *price.ItemSummary {
		return &price.ItemSummary{Name: "Dread Pelt", BaseType: "Wolfskin Mantle", Rarity: "Rare", ItemLevel: 82, Quality: 23,
			Corrupted: true, Sockets: 3,
			Props:        []price.ItemProp{{Name: "Armour", Value: 640}, {Name: "Energy Shield", Value: 180}},
			OpenPrefixes: 0, OpenSuffixes: 2, SlotsKnown: true, Mods: peltMods(1, nil, false)}
	},
	theirs: func(n int, f float64, lack map[string]bool, extra bool) *price.ItemSummary {
		sockets := 3
		if extra { // here: one socket fewer
			sockets = 2
		}
		return &price.ItemSummary{Name: peltNames[n%len(peltNames)], BaseType: "Wolfskin Mantle", Rarity: "Rare",
			ItemLevel: 80 + n%4, Quality: 20, Corrupted: true, Sockets: sockets,
			Props:        []price.ItemProp{{Name: "Armour", Value: round(640 * f)}, {Name: "Energy Shield", Value: round(180 * f)}},
			OpenPrefixes: 0, OpenSuffixes: 2, SlotsKnown: true, Mods: peltMods(f, lack, false)}
	},
	drivers: func() []price.Driver {
		return []price.Driver{
			{Label: "Maximum Life", Amount: "209", Units: 1.6, Role: "normal"},
			{Label: "Armour", Amount: "640", Units: 1.2, Role: "normal"},
			{Label: "Sockets", Amount: "3", Units: 1.0},
			{Label: "Energy Shield", Amount: "180", Units: 0.9, Role: "normal"},
			{Label: "Quality above 20%", Amount: "23%", Units: 0.3},
			{Label: "Open slots", Amount: "0 prefixes, 2 suffixes", Units: 0.5},
		}
	},
	tried: func(rows []listing, headline float64) []string {
		return []string{
			"exact: 0 listings",
			"near: 1 listing",
			fmt.Sprintf("all stats: %d listings, ~%s (used)", len(rows), div(headline)),
		}
	},
}

func sockRows() []listing {
	return []listing{
		{div: 4, standing: price.StandingSame, gap: "same stats", age: 4 * h, sets: true},
		{div: 5.5, standing: price.StandingBetter, gap: "+31 life", age: 9 * h, f: 1.12},
		{div: 2.2, standing: price.StandingWorse, gap: "1 fewer socket", age: 2 * h, extra: true},
		{div: 2.6, standing: price.StandingWorse, gap: "1 fewer socket", age: 20 * h, f: 1.05, extra: true},
		{div: 1.4, standing: price.StandingWorse, gap: "no life", age: 6 * h, lack: "life", extra: true},
	}
}

// tabletMods are a Delirium Precursor Tablet's lines; uses is its implicit's
// count.
func tabletMods(uses int) []price.ItemMod {
	implicit := mod(fmt.Sprintf("Adds Delirium to a Map\n%d uses remaining", uses), "tablet_delirium", float64(uses), "", "")
	implicit.Domain, implicit.StatID = "implicit", "implicit.tablet_delirium"
	// The backend's markLines: its uses are the Uses remaining row (InProps)
	// and carry no units (trash).
	implicit.InProps, implicit.Role = true, modvalue.Trash
	return []price.ItemMod{
		implicit,
		mod("Delirium Fog in your Maps dissipates 15% slower", "delirium_fog", 15, "P1", "P"),
		mod("12% increased Quantity of Items found in your Maps", "map_quantity", 12, "S1", "S"),
	}
}

// tablet is a Delirium Precursor Tablet with 10 uses; listings with 10, 7
// and 3 (Comparison "Uses remaining").
var tablet = demoItem{
	mine: func() *price.ItemSummary {
		return &price.ItemSummary{Name: "Planar Challenge", BaseType: "Delirium Precursor Tablet", Rarity: "Rare", ItemLevel: 84,
			Uses: 10, Mods: tabletMods(10)}
	},
	theirs: func(n int, f float64, lack map[string]bool, extra bool) *price.ItemSummary {
		uses := []int{10, 7, 3, 10, 7}[n%5]
		return &price.ItemSummary{Name: []string{"Dream Gate", "Woven Path", "Mad Chart", "Grim Atlas", "Lost Way"}[n%5],
			BaseType: "Delirium Precursor Tablet", Rarity: "Rare", ItemLevel: 79 + n, Uses: uses, Mods: tabletMods(uses)}
	},
	drivers: func() []price.Driver {
		return []price.Driver{
			{Label: "Uses remaining", Amount: "10", Units: 1.4},
			{Label: "Quantity of Items found in your Maps", Amount: "12%", Units: 0.8, Role: "normal"},
		}
	},
	tried: func(rows []listing, headline float64) []string {
		return []string{"exact: 2 listings", "near: 3 listings", fmt.Sprintf("similar rolls: %d listings, ~%s (used)", len(rows), div(headline))}
	},
}

func tabletRows() []listing {
	return []listing{
		// The uses gap first (the backend's usesGap): 7, 3, 10 and 7 uses
		// against 10.
		{div: 1.5, standing: price.StandingSame, gap: "same stats", age: 3 * h, sets: true},
		{div: 0.9, standing: price.StandingWorse, gap: "3 fewer uses", age: 5 * h},
		{div: 0.4, standing: price.StandingWorse, gap: "7 fewer uses", age: 8 * h},
		{div: 1.7, standing: price.StandingSame, gap: "same stats", age: 26 * h},
		{div: 0.8, standing: price.StandingWorse, gap: "3 fewer uses", age: 2 * h},
	}
}

// gemEntries are trade listings of a corrupted Lightning Arrow at level with
// sockets support sockets (searched with gem_sockets and gem_level).
func gemEntries(level float64, sockets int) []price.Listing {
	e := func(amount float64, age time.Duration, sockets int, seller string) price.Listing {
		it := &price.ItemSummary{BaseType: "Lightning Arrow", Rarity: "Gem", Quality: 20, Corrupted: true, Sockets: sockets,
			Props: []price.ItemProp{{Name: "Level", Value: level}}}
		return price.Listing{Amount: amount, Currency: "exalted", CurrencyName: "Exalted Orb", Divine: amount / demoRates.ExaltedPerDivine,
			Seller: seller, Status: price.ListingUsed, Indexed: demoNow.Add(-age), Item: it}
	}
	return []price.Listing{
		e(60, 2*time.Hour, sockets, "Arrowsmith"), e(65, 30*time.Minute, sockets, "Quiver"), e(70, 5*time.Hour, sockets, "Fletch"),
		e(85, 9*time.Hour, sockets, "Bowyer"), e(120, 20*time.Hour, sockets, "Nock"),
	}
}

func init() {
	// sockets: a corrupted rare body armour with 3 sockets against listings
	// with 3 and 2.
	pelt := &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, Name: "Dread Pelt", BaseType: "Wolfskin Mantle",
		ItemLevel: 82, Quality: 23, Corrupted: true, RuneSockets: 3, Advanced: true}
	res := rareResultFor(sockPelt, price.BasisSimilar, 4, sockRows())
	res.Diagnostics = nil
	scenarios["sockets"] = scenario{item: pelt, steps: rareStepsFor(sockPelt, price.BasisSimilar, 4, price.ConfidenceMedium, sockRows()),
		finalAt: 1500 * time.Millisecond, result: res}

	// tablet: 10 uses against listings with 10, 7 and 3.
	tab := &parser.Item{Class: "Tablet", Rarity: parser.RarityRare, Name: "Planar Challenge", BaseType: "Delirium Precursor Tablet",
		ItemLevel: 84, Mods: []parser.Mod{{Text: "Adds Delirium to a Map\n10 uses remaining", Type: parser.ModImplicit}}}
	res = rareResultFor(tablet, price.BasisSimilar, 1.5, tabletRows())
	res.Diagnostics = nil
	scenarios["tablet"] = scenario{item: tab, steps: rareStepsFor(tablet, price.BasisSimilar, 1.5, price.ConfidenceMedium, tabletRows()),
		finalAt: 1500 * time.Millisecond, result: res}

	// gem: a corrupted level-20 skill gem with 5 support sockets.
	gem := &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Lightning Arrow", GemLevel: 20, Quality: 20,
		Corrupted: true, GemSockets: 5}
	entries := gemEntries(20, 5)
	scenarios["gem"] = scenario{item: gem,
		steps: []step{{at: 600 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, URL: demoTradeURL,
			Note: "searching…"}}},
		finalAt: 1300 * time.Millisecond,
		result: &price.Result{Headline: ex(65), Confidence: price.ConfidenceMedium, ConfidenceReason: "5 listings",
			HeadlineSource: price.SourceTrade, Basis: price.BasisAsks, Listings: 5, Rates: demoRates, TradeURL: demoTradeURL,
			League: demoLeague, // a gem is priced from the asks: no summary of yours
			Sources: []price.SourceResult{{Source: price.SourceTrade, Estimate: ex(65), Listings: 5, Total: 5,
				Confidence: price.ConfidenceMedium, URL: demoTradeURL, Entries: entries,
				Tried: []string{"exact: 5 listings, ~65 exalted (used)"}}}}}

	// better-bound: a clearly better listing bounds the price: "under",
	// confidence at most low, BoundBetter; its sentence (BoundReason, not in
	// Cautions) is the meaning line.
	rows := []listing{
		{div: 3, standing: price.StandingBetter, gap: "+31 life", age: 2 * h, f: 1.15, sets: true},
		{div: 5, standing: price.StandingSame, gap: "same stats", age: 9 * h},
		{div: 6, standing: price.StandingSame, gap: "same stats", age: 30 * h},
		{div: 1.2, standing: price.StandingWorse, gap: "no rarity", age: 5 * h, lack: "rarity"},
	}
	res = rareResult(price.BasisBelow, 3, rows)
	res.Confidence, res.ConfidenceReason = price.ConfidenceLow, "few listings like yours" // the estimator's low reason
	res.Diagnostics, res.BetterBound = nil, true
	// The backend's cautionAmount: two significant digits, no trailing zeros.
	res.BoundKind = price.BoundBetter
	res.BoundReason = fmt.Sprintf("A clearly better item is listed at %s %s.", numfmt.Num(3, numfmt.SigEstimate), price.UnitDivine)
	res.Cautions = []string{`2 mods are not in the price: "Grants 1 additional Skill Slot" and "Unrevealed Desecrated Modifier".`}
	scenarios["better-bound"] = scenario{item: ring(false), steps: rareSteps(price.BasisBelow, 3, price.ConfidenceLow, rows),
		finalAt: 1500 * time.Millisecond, result: res}

	// unknown-base: the trade site does not know the base type: no price.
	odd := &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, Name: "Vile Shell", BaseType: "Advanced Wolfskin Mantle",
		ItemLevel: 82, Advanced: true}
	unknownNote := fmt.Sprintf("the trade site does not know the base type %q", odd.BaseType)
	unknownErr := fmt.Errorf("trade search: HTTP 400: Unknown item base type")
	scenarios["unknown-base"] = scenario{item: odd,
		steps: []step{{at: 600 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL,
			Err: unknownErr, Note: unknownNote, Tried: []string{"exact: failed: refused"}}}},
		finalAt: 1100 * time.Millisecond,
		result: &price.Result{Rates: demoRates, TradeURL: demoTradeURL, League: demoLeague,
			Diagnostics: []string{"no source could price this item"},
			Sources: []price.SourceResult{{Source: price.SourceTrade, URL: demoTradeURL, Err: unknownErr, Note: unknownNote,
				Tried: []string{"exact: failed: refused"}}}}}

	// sockets-unique: a unique with a third socket that none is listed
	// with: priced from ones with fewer, a floor ("over"; kindBound's
	// caution first, confidence at most low).
	king := &parser.Item{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate",
		ItemLevel: 79, Corrupted: true, RuneSockets: 3}
	ue := uniqueEntries()
	scenarios["sockets-unique"] = boundScenario(king, ex(38), price.BasisAbove, ue,
		"None is listed with 3 sockets: priced from ones with fewer.",
		"closest listings have fewer sockets", "with one socket fewer")

	// gem-floor: a corrupted level-20 gem with 5 sockets that none is
	// listed with: priced from ones with fewer ("over").
	g5 := &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Lightning Arrow", GemLevel: 20, Quality: 20,
		Corrupted: true, GemSockets: 5}
	scenarios["gem-floor"] = boundScenario(g5, ex(60), price.BasisAbove, gemEntries(20, 4),
		"None is listed with 5 sockets: priced from ones with fewer.",
		"closest listings have fewer sockets", "with one socket fewer")

	// gem-ceiling: a corrupted level-19 gem that none is listed at: priced
	// from higher-level gems ("under").
	g19 := &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Lightning Arrow", GemLevel: 19, Quality: 20,
		Corrupted: true, GemSockets: 5}
	scenarios["gem-ceiling"] = boundScenario(g19, ex(60), price.BasisBelow, gemEntries(20, 5),
		"None is listed at level 19: priced from higher-level gems.",
		"closest listings are a higher level", "at a higher level")

	// rare-caution-cheap: a rare priced under 1 exalted (basis below, no bound) whose one
	// interesting mod is not in the price: "Not worth listing.", and the caution still shows.
	cheap := []listing{
		{div: 0.0031, standing: price.StandingBetter, gap: "+12 life", age: 6 * h, sets: true},
		{div: 0.0036, standing: price.StandingBetter, gap: "+9% fire resistance", age: 20 * h},
		{div: 0.0051, standing: price.StandingBetter, gap: "+31 life", age: 3 * h},
	}
	res = rareResult(price.BasisBelow, 0.003, cheap)
	res.Confidence, res.ConfidenceReason, res.Diagnostics = price.ConfidenceLow, "few listings like yours", nil
	res.Cautions = []string{`1 mod is not in the price: "Grants 1 additional Skill Slot".`}
	scenarios["rare-caution-cheap"] = scenario{item: ring(false), steps: rareSteps(price.BasisBelow, 0.003, price.ConfidenceLow, cheap),
		finalAt: 1500 * time.Millisecond, result: res}

	// sockets-aggregator: an item with an extra socket that only poe.ninja priced: "over", its
	// caution is the meaning.
	scenarios["sockets-aggregator"] = scenario{item: king,
		steps: []step{
			{at: 500 * time.Millisecond, src: price.SourceResult{Source: price.SourceNinja, Estimate: ex(42), Listings: 88,
				Confidence: price.ConfidenceHigh, URL: "https://poe.ninja/poe2/economy/conquerors-of-wraeclast/unique-armours"}},
			{at: 1100 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL,
				Tried: []string{"exact: 0 listings", "with one socket fewer: 0 listings"}}},
		},
		finalAt: 1400 * time.Millisecond,
		result: &price.Result{Headline: ex(42), Confidence: price.ConfidenceLow, ConfidenceReason: "priced without its extra socket",
			HeadlineSource: price.SourceNinja, Basis: price.BasisAbove, Listings: 88, Rates: demoRates, TradeURL: demoTradeURL,
			League:      demoLeague,
			BoundKind:   price.BoundAggregator,
			BoundReason: "poe.ninja prices this item without its extra socket: treat it as a floor.",
			Sources: []price.SourceResult{
				{Source: price.SourceNinja, Estimate: ex(42), Listings: 88, Confidence: price.ConfidenceHigh,
					URL: "https://poe.ninja/poe2/economy/conquerors-of-wraeclast/unique-armours"},
				{Source: price.SourceTrade, URL: demoTradeURL, Tried: []string{"exact: 0 listings", "with one socket fewer: 0 listings"}},
			}}}
}

// boundScenario is an item priced by the trade site from a search that
// cannot find it (BoundSearch): a floor (basis above) or a ceiling (below),
// its sentence in BoundReason (not in Cautions), confidence at most low.
func boundScenario(it *parser.Item, headline price.Amount, basis price.Basis, entries []price.Listing, reason, note, what string) scenario {
	n := len(entries)
	src := price.SourceResult{Source: price.SourceTrade, Estimate: headline, Listings: n, Total: n,
		Confidence: price.ConfidenceLow, URL: demoTradeURL, Entries: entries, Note: note,
		Tried: []string{"exact: 0 listings", fmt.Sprintf("%s: %d listings, ~%.1f %s (used)", what, n, headline.Value, headline.Unit)}}
	return scenario{item: it,
		steps: []step{{at: 600 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, URL: demoTradeURL,
			Note: "searching…"}}},
		finalAt: 1300 * time.Millisecond,
		result: &price.Result{Headline: headline, Confidence: price.ConfidenceLow, ConfidenceReason: fmt.Sprintf("%d listings", n),
			HeadlineSource: price.SourceTrade, Basis: basis, Listings: n, Rates: demoRates, TradeURL: demoTradeURL,
			League: demoLeague, BoundKind: price.BoundSearch, BoundReason: reason, Sources: []price.SourceResult{src}}}
}
