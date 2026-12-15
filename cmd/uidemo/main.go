// Command uidemo opens the pricerth overlay with a fake item and fake price
// updates, for checking the look without the game or any price API.
//
//	go run ./cmd/uidemo                          # rare item at the cursor
//	go run ./cmd/uidemo -scenario unique -x 300 -y 300 -close-after 8s
//	go run ./cmd/uidemo -scenario error
//
// Scenarios: rare, rare-better (most listings beat yours), unique, currency (cheap stack priced via poe.ninja), divine,
// waystone (long source note), noprice, nofinal, error. Priced scenarios carry
// fake listings and rates: -listings expands them, -unit chaos switches unit.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

func main() {
	scenario := flag.String("scenario", "rare", "rare, unique, currency, divine, waystone, noprice, nofinal or error")
	x := flag.Int("x", -1, "fixed X position (global layout coordinates); -1 = at the cursor")
	y := flag.Int("y", -1, "fixed Y position")
	slow := flag.Float64("slow", 1, "stretch the fake timeline by this factor (e.g. 5 to screenshot the progressive state)")
	closeAfter := flag.Duration("close-after", 0, "close the overlay automatically after this long")
	mouse := flag.Bool("close-on-mouse-move", false, "close when the cursor moves away (as in real use)")
	debug := flag.Bool("debug", false, "log hyprctl commands")
	league := flag.String("league", "Conquerors of Wraeclast", "league shown in the footer")
	listings := flag.Bool("listings", false, "start with the listings expanded")
	unit := flag.String("unit", "", "start in this display unit: exalted, chaos or divine")
	tooltip := flag.Int("tooltip", 0, "render the tooltip of this listing (1-based) inline, for screenshots; implies -listings")
	png := flag.String("png", "", "render the window content to this PNG after the final result, then exit (use under GTK broadway)")
	flag.Parse()

	opts := ui.Options{
		CloseOnMouseMove: *mouse,
		League:           *league,
		AutoClose:        *closeAfter,
		Debug:            *debug,
		StartUnit:        price.Unit(*unit),
		StartListings:    *listings || *tooltip > 0,
		DemoTooltip:      *tooltip,
		DemoPNG:          *png,
		DemoCompare:      demoCompare,
	}
	if *x >= 0 && *y >= 0 {
		opts.Position, opts.FixedX, opts.FixedY = "fixed", *x, *y
	}

	if *scenario == "error" {
		ui.ShowError(errors.New("could not parse item data (copy an item with Ctrl+C first)"), opts)
		return
	}

	sc, ok := scenarios[*scenario]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown scenario %q\n", *scenario)
		os.Exit(2)
	}
	updates := make(chan price.Update, 8)
	final := make(chan *price.Result, 1)
	go func() {
		start := time.Now()
		wait := func(at time.Duration) {
			if d := time.Duration(float64(at)**slow) - time.Since(start); d > 0 {
				time.Sleep(d)
			}
		}
		for _, st := range sc.steps {
			wait(st.at)
			st.src.Elapsed = st.at
			updates <- price.Update{Source: st.src}
		}
		close(updates)
		if sc.result == nil { // nofinal: the sender gives up without a result
			wait(sc.finalAt)
			close(final)
			return
		}
		wait(sc.finalAt)
		res := *sc.result
		res.Item = sc.item
		for _, st := range sc.steps {
			res.Sources = append(res.Sources, st.src)
		}
		final <- &res
		close(final)
	}()
	ui.Show(sc.item, updates, final, opts)
}

type step struct {
	at  time.Duration
	src price.SourceResult
}

type scenario struct {
	item    *parser.Item
	steps   []step
	finalAt time.Duration
	result  *price.Result
}

func modR(text, domain, stat string, v float64, tier string, role modvalue.Role, affix string) price.ItemMod {
	m := mod(text, domain, stat, v, tier)
	m.Role, m.Affix = role, affix
	return m
}

const keyModText = "+1 to Level of all Spell Skills"

func mod(text, domain, stat string, v float64, tier string) price.ItemMod {
	return price.ItemMod{Text: text, Domain: domain, StatID: stat, Value: v, Tier: tier}
}

// demoMine is the user's fake item.
func demoMine() *price.ItemSummary {
	return &price.ItemSummary{
		Name: "Doom Visor", BaseType: "Archon Crown", Rarity: "Rare", ItemLevel: 82, Quality: 20,
		Props:        []price.ItemProp{{Name: "Energy Shield", Value: 130}, {Name: "Armour", Value: 40}},
		OpenPrefixes: 1, OpenSuffixes: 1, SlotsKnown: true,
		Mods: []price.ItemMod{
			modR(keyModText, "explicit", "explicit.stat_gems", 1, "P1", modvalue.Key, "P"),
			mod("+74 to maximum Life", "explicit", "explicit.stat_life", 74, "P3"),
			mod("+30% to Fire Resistance", "explicit", "explicit.stat_fire", 30, "S4"),
			mod("+12% to Cold Resistance", "explicit", "explicit.stat_cold", 12, "S6"),
			mod("+10% to Lightning Resistance", "rune", "rune.stat_lightning", 10, ""),
		},
	}
}

// demoTheirs is the fake item behind a listing, varied by n so the listing
// rows show different matches and directions.
func demoTheirs(n int) *price.ItemSummary {
	return demoItem(n, []float64{0.95, 1.1, 1.0, 0.8, 1.3, 0.5, 0.7, 1.2, 1, 0.9}[n%10], n%3 == 0)
}

// demoBetter is an item better than the user's on every mod (scenario rare-better).
func demoBetter(n int) *price.ItemSummary { return demoItem(n, 1.3, false) }

// demoItem builds a fake item with its mods scaled by f; chaos swaps the
// lightning rune for a desecrated chaos resistance.
func demoItem(n int, f float64, chaos bool) *price.ItemSummary {
	it := &price.ItemSummary{
		Name: "Doom Visor", BaseType: "Archon Crown", Rarity: "Rare", ItemLevel: 84, Quality: 20 - n, Corrupted: n%2 == 0,
		Props:        []price.ItemProp{{Name: "Energy Shield", Value: 120}, {Name: "Spirit", Value: 30}},
		OpenPrefixes: n % 2, SlotsKnown: true,
		Mods: []price.ItemMod{
			modR(keyModText, "explicit", "explicit.stat_gems", 1, "P1", modvalue.Key, "P"),
			mod(fmt.Sprintf("+%.0f to maximum Life", 74*f+7), "explicit", "explicit.stat_life", 74*f+7, "P2"),
			mod(fmt.Sprintf("+%.0f%% to Fire Resistance", 30*f), "explicit", "explicit.stat_fire", 30*f, "S5"),
			mod("+12% to Cold Resistance", "explicit", "explicit.stat_cold", 12, "S6"),
		},
	}
	if chaos {
		it.Mods = append(it.Mods, mod("+9% to Chaos Resistance", "desecrated", "desecrated.stat_chaos", 9, "S1"))
	} else {
		it.Mods = append(it.Mods, mod(fmt.Sprintf("+%.0f%% to Lightning Resistance", 10*f), "rune", "rune.stat_lightning", 10*f, ""))
	}
	if n%2 == 1 { // odd listings carry a trash mod
		it.Mods = append(it.Mods, modR("+1 to Light Radius", "explicit", "explicit.stat_light", 1, "S2", modvalue.Trash, "S"))
	}
	return it
}

// demoWithoutKey is it minus the key mod (an incomparable listing).
func demoWithoutKey(it *price.ItemSummary) *price.ItemSummary {
	out := *it
	out.Mods = nil
	for _, m := range it.Mods {
		if m.Role != modvalue.Key {
			out.Mods = append(out.Mods, m)
		}
	}
	return &out
}

// demoCompare is price.Compare, or, while that is still a stub, a simple
// pairing on stat ids so the demo tooltips show real content.
func demoCompare(mine, theirs *price.ItemSummary) price.Comparison {
	if c := price.Compare(mine, theirs); len(c.Props) > 0 || len(c.Mods) > 0 {
		return demoRoles(mine, theirs, c)
	}
	var c price.Comparison
	kind := func(a, b float64) price.DiffKind {
		switch {
		case a == b:
			return price.DiffSame
		case b > a:
			return price.DiffBetter
		}
		return price.DiffWorse
	}
	c.Props = append(c.Props,
		price.PropDiff{Name: "Item Level", Mine: float64(mine.ItemLevel), Theirs: float64(theirs.ItemLevel), Kind: kind(float64(mine.ItemLevel), float64(theirs.ItemLevel))},
		price.PropDiff{Name: "Quality", Mine: float64(mine.Quality), Theirs: float64(theirs.Quality), Kind: kind(float64(mine.Quality), float64(theirs.Quality))})
	find := func(p []price.ItemProp, name string) (float64, bool) {
		for _, x := range p {
			if x.Name == name {
				return x.Value, true
			}
		}
		return 0, false
	}
	for _, p := range mine.Props {
		if t, ok := find(theirs.Props, p.Name); ok {
			c.Props = append(c.Props, price.PropDiff{Name: p.Name, Mine: p.Value, Theirs: t, Kind: kind(p.Value, t)})
		} else {
			c.Props = append(c.Props, price.PropDiff{Name: p.Name, Mine: p.Value, Kind: price.DiffMissing})
		}
	}
	for _, p := range theirs.Props {
		if _, ok := find(mine.Props, p.Name); !ok {
			c.Props = append(c.Props, price.PropDiff{Name: p.Name, Theirs: p.Value, Kind: price.DiffExtra})
		}
	}
	used := make([]bool, len(theirs.Mods))
	for i := range mine.Mods {
		m := &mine.Mods[i]
		d := price.ModDiff{Mine: m, Kind: price.DiffMissing}
		for j := range theirs.Mods {
			if !used[j] && theirs.Mods[j].StatID == m.StatID {
				used[j] = true
				d.Theirs, d.Kind, d.Delta = &theirs.Mods[j], kind(m.Value, theirs.Mods[j].Value), theirs.Mods[j].Value-m.Value
				break
			}
		}
		c.Mods = append(c.Mods, d)
	}
	for j := range theirs.Mods {
		if !used[j] {
			c.Mods = append(c.Mods, price.ModDiff{Theirs: &theirs.Mods[j], Kind: price.DiffExtra})
		}
	}
	for _, d := range c.Mods {
		switch d.Kind {
		case price.DiffBetter:
			c.Better++
		case price.DiffWorse:
			c.Worse++
		case price.DiffMissing:
			c.Missing++
		case price.DiffExtra:
			c.Extra++
		}
	}
	return demoRoles(mine, theirs, c)
}

// demoRoles makes sure the comparison carries the role effects the overlay
// shows (incomparable when theirs lacks a key mod of yours, trash extras
// counted apart), whatever the real Compare does yet.
func demoRoles(mine, theirs *price.ItemSummary, c price.Comparison) price.Comparison {
	if !c.Incomparable {
		for _, m := range mine.Mods {
			if m.Role != modvalue.Key {
				continue
			}
			found := false
			for _, t := range theirs.Mods {
				found = found || t.StatID == m.StatID
			}
			if !found {
				c.Incomparable, c.Reason = true, m.Text
				if c.Match > 0.35 {
					c.Match = 0.35
				}
				break
			}
		}
	}
	if c.Trash == 0 {
		for _, d := range c.Mods {
			if d.Kind == price.DiffExtra && d.Theirs != nil && d.Theirs.Role == modvalue.Trash {
				c.Trash++
				c.Extra--
			}
		}
	}
	return c
}

// demoRates are the fake exchange rates every priced scenario carries.
var demoRates = price.Rates{ExaltedPerDivine: 68.14, ChaosPerDivine: 16.55, Source: "poe.ninja"}

var demoNow = time.Now()

// demoListings builds a trade-like listing list: a few cheap ones, bait, a
// duplicate seller, an unpriced one, one listed in another currency.
func demoListings() []price.Listing { return demoListingsWith(demoTheirs) }

// demoListingsWith is demoListings with the item behind each listing from
// theirs. Cheapest first by divine value, unpriced last, as in production.
func demoListingsWith(theirs func(int) *price.ItemSummary) []price.Listing {
	l := func(amount float64, cur, name, seller string, age time.Duration, st price.ListingStatus) price.Listing {
		e := price.Listing{Amount: amount, Currency: cur, CurrencyName: name, Seller: seller, Status: st, Indexed: demoNow.Add(-age)}
		switch cur {
		case "divine":
			e.Divine = amount
		case "exalted":
			e.Divine = amount / demoRates.ExaltedPerDivine
		case "chaos":
			e.Divine = amount / demoRates.ChaosPerDivine
		case "alch":
			e.Divine = amount * 0.0016
		}
		return e
	}
	out := demoTradeListings(l)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Divine, out[j].Divine
		if (a == 0) != (b == 0) {
			return b == 0
		}
		return a < b
	})
	for i := range out {
		out[i].Item = theirs(i)
	}
	// One listing lacks the key mod: incomparable.
	out[3].Status = price.ListingIncomparable
	out[3].Item = demoWithoutKey(out[3].Item)
	return out
}

func demoTradeListings(l func(float64, string, string, string, time.Duration, price.ListingStatus) price.Listing) []price.Listing {
	return []price.Listing{
		l(0.2, "divine", "Divine Orb", "Fraudster#1234", 5*time.Minute, price.ListingBait),
		l(13.2, "chaos", "Chaos Orb", "Kalandra#0042", 12*time.Minute, price.ListingUsed),
		l(1.2, "divine", "Divine Orb", "Mirrorlord", 3*time.Hour, price.ListingUsed),
		l(1.5, "divine", "Divine Orb", "Kalandra#0042", 2*time.Hour, price.ListingDuplicate),
		l(100, "exalted", "Exalted Orb", "SomeVeryLongAccountName#99", 26*time.Hour, price.ListingUsed),
		l(25, "chaos", "Chaos Orb", "Tinkerer", 20*time.Second, price.ListingUsed),
		l(1.9, "divine", "Divine Orb", "Hoarder", 50*time.Hour, price.ListingAbove),
		l(2.1, "divine", "Divine Orb", "Greedy", 4*time.Hour, price.ListingAbove),
		l(2, "mirror", "Mirror of Kalandra", "Dreamer", 9*time.Minute, price.ListingUnpriced),
		l(2.4, "divine", "Divine Orb", "Seller7", 5*time.Hour, price.ListingAbove),
		l(2.6, "divine", "Divine Orb", "Seller8", 6*time.Hour, price.ListingAbove),
		l(3, "divine", "Divine Orb", "Seller9", 8*time.Hour, price.ListingAbove),
		l(3.5, "divine", "Divine Orb", "Seller10", 9*time.Hour, price.ListingAbove),
		l(4, "divine", "Divine Orb", "Seller11", 30*time.Hour, price.ListingAbove),
		l(5, "divine", "Divine Orb", "Seller12", 60*time.Hour, price.ListingAbove),
		{Amount: 1, Currency: "alch", CurrencyName: "Orb of Alchemy", Divine: 0.0016, Status: price.ListingBait, Indexed: demoNow.Add(-40 * time.Minute)},
	}
}

func demoOffers() []price.Listing {
	e := func(amount float64, seller string, stock int, st price.ListingStatus) price.Listing {
		return price.Listing{Amount: amount, Currency: "exalted", CurrencyName: "Exalted Orb", Divine: amount / demoRates.ExaltedPerDivine,
			Seller: seller, Stock: stock, Status: st, Indexed: demoNow.Add(-7 * time.Minute)}
	}
	return []price.Listing{
		e(0.9, "ScrollBaron", 1200, price.ListingUsed),
		e(1, "Merchant#5", 200, price.ListingUsed),
		e(1, "Wholesale", 8000, price.ListingUsed),
		e(1.2, "Trader", 90, price.ListingAbove),
	}
}

func div(v float64) price.Amount { return price.Amount{Value: v, Unit: price.UnitDivine} }
func ex(v float64) price.Amount  { return price.Amount{Value: v, Unit: price.UnitExalted} }

const (
	demoTradeURL    = "https://www.pathofexile.com/trade2/search/poe2/Conquerors%20of%20Wraeclast/demo"
	demoExchangeURL = "https://www.pathofexile.com/trade2/exchange/poe2/Conquerors%20of%20Wraeclast/demo"
)

func init() {
	// rare-better: most used listings beat the user's item, so the overlay
	// shows its "likely under" verdict.
	sc := scenarios["rare"]
	sc.steps = append([]step(nil), sc.steps...)
	sc.steps[0].src.Entries = demoListingsWith(demoBetter)
	scenarios["rare-better"] = sc
}

var scenarios = map[string]scenario{
	"rare": {
		item: &parser.Item{
			Class: "Helmets", Rarity: parser.RarityRare, Name: "Doom Visor", BaseType: "Archon Crown",
			ItemLevel: 82, Quality: 20, Advanced: true,
		},
		steps: []step{
			{600 * time.Millisecond, price.SourceResult{
				Source: price.SourceTrade, Estimate: div(1.5), Low: div(0.8), High: div(2.1),
				Listings: 14, Total: 63, Confidence: price.ConfidenceHigh, URL: demoTradeURL,
				Note:    "similar items (relaxed search); 3 bait listings ignored",
				Entries: demoListings(),
			}},
			{1300 * time.Millisecond, price.SourceResult{
				Source: price.SourceScout, Err: errors.New("poe2scout: 503 Service Unavailable"),
			}},
		},
		finalAt: 2 * time.Second,
		result: &price.Result{
			Headline: div(1.5), Low: div(0.8), High: div(2.1), Confidence: price.ConfidenceHigh, Listings: 14,
			HeadlineSource: price.SourceTrade, TradeURL: demoTradeURL, Rates: demoRates, Mine: demoMine(),
			Warnings: []string{"2 mods could not be matched: \"Grants 1 additional Skill Slot\""},
		},
	},
	"unique": {
		item: &parser.Item{
			Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate",
			ItemLevel: 79, Corrupted: true,
		},
		steps: []step{
			{500 * time.Millisecond, price.SourceResult{
				Source: price.SourceNinja, Estimate: ex(42), Listings: 88, Confidence: price.ConfidenceHigh,
				URL: "https://poe.ninja/poe2/economy/conquerors-of-wraeclast/unique-armours",
			}},
			{1100 * time.Millisecond, price.SourceResult{
				Source: price.SourceScout, Err: errors.New("context deadline exceeded (Client.Timeout exceeded while awaiting headers)"),
			}},
			{1700 * time.Millisecond, price.SourceResult{
				Source: price.SourceTrade, Estimate: ex(38), Low: ex(30), High: ex(55),
				Listings: 6, Total: 6, Confidence: price.ConfidenceMedium, URL: demoTradeURL,
				Note: "prices vary widely", Entries: demoListings()[1:7],
			}},
		},
		finalAt: 2 * time.Second,
		result: &price.Result{
			Headline: ex(38), Low: ex(30), High: ex(55), Confidence: price.ConfidenceMedium, Listings: 6,
			HeadlineSource: price.SourceTrade, Rates: demoRates, Mine: demoMine(),
			TradeURL: demoTradeURL,
			Warnings: []string{"corrupted: compared with corrupted listings only"},
		},
	},
	"currency": { // cheap stack, headline from poe.ninja (no listing count)
		item: &parser.Item{
			Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Scroll of Wisdom", StackSize: 8, MaxStackSize: 40,
		},
		steps: []step{
			{500 * time.Millisecond, price.SourceResult{
				Source: price.SourceNinja, Estimate: ex(0.00438), Confidence: price.ConfidenceMedium,
			}},
			{1200 * time.Millisecond, price.SourceResult{
				Source: price.SourceExchange, Estimate: ex(1), Listings: 10, Total: 25, Confidence: price.ConfidenceHigh,
				URL:  demoExchangeURL,
				Note: "sold in bulk: 1 exalted buys about 230 scrolls", Entries: demoOffers(),
			}},
			{1600 * time.Millisecond, price.SourceResult{
				Source: price.SourceScout, Err: errors.New("poe2scout: 503 Service Unavailable"),
			}},
		},
		finalAt: 1900 * time.Millisecond,
		result: &price.Result{
			Headline: ex(0.00438), Confidence: price.ConfidenceMedium, HeadlineSource: price.SourceNinja,
			TradeURL: demoExchangeURL, Rates: demoRates,
		},
	},
	"divine": {
		item: &parser.Item{
			Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 3, MaxStackSize: 20,
		},
		steps: []step{
			{400 * time.Millisecond, price.SourceResult{
				Source: price.SourceNinja, Estimate: ex(412), Confidence: price.ConfidenceHigh,
			}},
			{900 * time.Millisecond, price.SourceResult{
				Source: price.SourceScout, Estimate: ex(405), Confidence: price.ConfidenceMedium,
			}},
			{1600 * time.Millisecond, price.SourceResult{
				Source: price.SourceExchange, Err: errors.New("rate limited, retry in 40s"),
				Note: "trade API rate limit: 5 requests / 10 s",
			}},
		},
		finalAt: 1900 * time.Millisecond,
		result: &price.Result{
			Headline: ex(412), Low: ex(398), High: ex(425), Confidence: price.ConfidenceHigh,
			HeadlineSource: price.SourceNinja, Rates: demoRates,
		},
	},
	"waystone": { // long trade note that used to be cut off
		item: &parser.Item{
			Class: "Waystones", Rarity: parser.RarityMagic, BaseType: "Shattering Waystone (Tier 6) of Shocking",
			WaystoneTier: 6, ItemLevel: 80,
		},
		steps: []step{
			{900 * time.Millisecond, price.SourceResult{
				Source: price.SourceTrade, Estimate: ex(4.24), Low: ex(3), High: ex(6), Listings: 10, Total: 866,
				Confidence: price.ConfidenceHigh, URL: demoTradeURL,
				Note:    "mostly listed at 1 Chaos Orb; similar items (relaxed search: tier 6, any modifiers)",
				Entries: demoListings()[1:],
			}},
		},
		finalAt: 1300 * time.Millisecond,
		result: &price.Result{
			Headline: ex(4.24), Low: ex(3), High: ex(6), Confidence: price.ConfidenceHigh, Listings: 10,
			HeadlineSource: price.SourceTrade, TradeURL: demoTradeURL, Rates: demoRates, Mine: demoMine(),
		},
	},
	"noprice": {
		item: &parser.Item{
			Class: "Rings", Rarity: parser.RarityMagic, BaseType: "Sapphire Ring of the Penguin", ItemLevel: 12,
		},
		steps: []step{
			{800 * time.Millisecond, price.SourceResult{Source: price.SourceTrade, Total: 0}},
		},
		finalAt: 1200 * time.Millisecond,
		result:  &price.Result{TradeURL: demoTradeURL, Warnings: []string{"no listings online"}},
	},
	"nofinal": {
		item: &parser.Item{
			Class: "Waystones", Rarity: parser.RarityNormal, BaseType: "Waystone (Tier 15)", WaystoneTier: 15, ItemLevel: 79,
		},
		steps: []step{
			{700 * time.Millisecond, price.SourceResult{Source: price.SourceTrade, Err: errors.New("400 Invalid query")}},
		},
		finalAt: 1 * time.Second,
	},
}
