package trade

import (
	"fmt"
	"strings"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

// GameData is the game data BuildQuery needs. *gamedata.Data implements it;
// tests use fakes.
type GameData interface {
	// Category maps an "Item Class:" value to a trade category ("" if unknown).
	Category(itemClass string) string
	// ExchangeID maps a currency-like item name to its bulk-exchange id.
	ExchangeID(name string) (string, bool)
}

// Kind says which trade endpoint prices an item.
type Kind int

const (
	KindSearch   Kind = iota // trade search + fetch
	KindExchange             // bulk currency exchange
)

func (k Kind) String() string {
	if k == KindExchange {
		return "exchange"
	}
	return "search"
}

// Plan is the trade query for one item.
type Plan struct {
	Kind     Kind
	Search   *SearchRequest   // set for KindSearch
	Exchange *ExchangeRequest // set for KindExchange

	// ExchangeID is the item's bulk-exchange id ("" if unknown).
	ExchangeID string
	// Invert is set when Exchange quotes the inverse market: the Exalted Orb is
	// priced from the exalted→divine market, so its unit price in divine is
	// 1 / (exalted per divine).
	Invert bool

	// Relaxed is the one relaxed retry for rare / magic gear with stat or
	// defence filters and a known category, used when Search finds too few
	// listings: no base type (category and item level band kept), the "and"
	// group capped at RelaxedMaxRequired, the count minimum reduced by
	// RelaxedCountSlack and every value (defence totals included) at
	// RelaxedStatMinFactor. nil for every other plan.
	Relaxed *SearchRequest

	// Unmatched lists the value-bearing mods no trade stat matched.
	Unmatched []parser.Mod
	// Warnings are problems with the search itself, e.g. a key mod that no
	// trade stat matches.
	Warnings []string
	// Mods summarises the stat filters chosen (for debugging and the report).
	Mods StatSummary
}

// Exchange currencies.
const (
	CurrencyExalted = "exalted"
	CurrencyDivine  = "divine"
)

// BuildQuery builds the trade query for item. game may be nil (no categories,
// no exchange ids). matcher may be nil (no stat filters).
func BuildQuery(item *parser.Item, matcher stats.Matcher, game GameData) *Plan {
	return BuildQueryWith(item, matcher, game, nil)
}

// BuildQueryWith is BuildQuery with explicit key / trash mod rules (nil =
// modvalue.Default()).
func BuildQueryWith(item *parser.Item, matcher stats.Matcher, game GameData, rules *modvalue.Rules) *Plan {
	if item == nil {
		return nil
	}
	if game == nil {
		game = noGameData{}
	}
	if item.IsCurrency() && !item.IsUnique() {
		if id, ok := exchangeID(item, game); ok {
			return exchangePlan(id)
		}
	}

	p := &Plan{Kind: KindSearch, Search: newSearchRequest()}
	q := &p.Search.Query
	// sale_type is omitted on purpose: its default in 1.0 is "Buyout or Fixed
	// Price", which is what pricing wants ("priced" no longer exists).

	switch {
	case item.IsCurrency():
		// Stackable without an exchange id: plain search by type.
		q.Type = item.BaseType
		if q.Type == "" {
			q.Type = item.Name
		}
	case item.IsUnique():
		uniqueQuery(q, item)
		// A unique is found by name, but its key mods (e.g. a rolled movement
		// speed) still have to be on the listing to compare with it.
		keys := strictStats
		keys.rules, keys.keysOnly = rules, true
		var sum StatSummary
		q.Stats, _, sum = statGroups(item, matcher, keys, false)
		p.Mods = sum
		for _, t := range sum.KeyUnmatched {
			p.Warnings = append(p.Warnings, fmt.Sprintf("could not require %q in the search", t))
		}
	case item.IsWaystone():
		waystoneQuery(q, item)
	case item.IsGem():
		gemQuery(q, item)
	default:
		strict, relaxed := strictStats, relaxedStats
		strict.rules, relaxed.rules = rules, rules
		p.Unmatched, p.Mods = gearQuery(q, item, matcher, game, strict)
		for _, t := range p.Mods.KeyUnmatched {
			p.Warnings = append(p.Warnings, fmt.Sprintf("could not require %q in the search", t))
		}
		if item.Rarity != parser.RarityNormal && hasValueFilters(q) && q.Filters[GroupType] != nil && q.Filters[GroupType].Filters["category"].Option != "" {
			p.Relaxed = newSearchRequest()
			gearQuery(&p.Relaxed.Query, item, matcher, game, relaxed)
			p.Relaxed.Query.Type = ""
		}
	}
	return p
}

// newSearchRequest is an empty item search: instant buyout, cheapest first.
func newSearchRequest() *SearchRequest {
	return &SearchRequest{Query: Query{Status: &Option{Option: StatusSecurable}}, Sort: Sort{Price: "asc"}}
}

type noGameData struct{}

func (noGameData) Category(string) string           { return "" }
func (noGameData) ExchangeID(string) (string, bool) { return "", false }

func exchangeID(item *parser.Item, game GameData) (string, bool) {
	for _, n := range []string{item.BaseType, item.Name} {
		if n == "" {
			continue
		}
		if id, ok := game.ExchangeID(n); ok && id != "" {
			return id, true
		}
	}
	return "", false
}

// exchangePlan prices currency id in exalted. The Exalted Orb itself is priced
// from the exalted→divine market and inverted; Divine Orbs use that market directly.
func exchangePlan(id string) *Plan {
	p := &Plan{Kind: KindExchange, ExchangeID: id}
	switch id {
	case CurrencyExalted:
		p.Exchange = NewExchangeRequest(CurrencyExalted, CurrencyDivine)
		p.Invert = true
	default:
		p.Exchange = NewExchangeRequest(CurrencyExalted, id)
	}
	return p
}

func uniqueQuery(q *Query, item *parser.Item) {
	if item.Name != "" && !item.Unidentified {
		q.Name = item.Name
	}
	q.Type = item.BaseType
	if q.Name == "" {
		q.SetFilter(GroupType, "rarity", OptionFilter("unique"))
	}
	stateFilters(q, item)
}

func waystoneQuery(q *Query, item *parser.Item) {
	if t := item.WaystoneTier; t > 0 {
		q.Type = fmt.Sprintf("Waystone (Tier %d)", t)
		q.SetFilter(GroupMap, "map_tier", RangeFilter(F(float64(t)), F(float64(t))))
	} else {
		q.Type = item.BaseType
	}
	if r := rarityOption(item.Rarity); r != "" {
		q.SetFilter(GroupType, "rarity", OptionFilter(r))
	}
	q.SetFilter(GroupMisc, "corrupted", BoolFilter(item.Corrupted || item.TwiceCorrupted))
}

func gemQuery(q *Query, item *parser.Item) {
	q.Type = item.BaseType
	if q.Type == "" {
		q.Type = item.Name
	}
	if item.GemLevel > 0 {
		q.SetFilter(GroupMisc, "gem_level", RangeFilter(F(float64(item.GemLevel)), nil))
	}
	if item.Quality > 0 {
		q.SetFilter(GroupType, "quality", RangeFilter(F(float64(item.Quality)), nil))
	}
	q.SetFilter(GroupMisc, "corrupted", BoolFilter(item.Corrupted || item.TwiceCorrupted))
}

// Item level bands for rares/magic gear with stat filters: endgame mod tiers
// unlock around 65 (maps), 75 and 82, so an item is compared with items of at
// least the lower edge of its band. Below 65 item level is not filtered.
var ilvlBands = []int{82, 75, 65}

func ilvlBandMin(ilvl int) int {
	for _, b := range ilvlBands {
		if ilvl >= b {
			return b
		}
	}
	return 0
}

func gearQuery(q *Query, item *parser.Item, matcher stats.Matcher, game GameData, opt statOptions) ([]parser.Mod, StatSummary) {
	cat := game.Category(item.Class)
	if cat != "" {
		q.SetFilter(GroupType, "category", OptionFilter(cat))
	}
	switch {
	case item.Unidentified:
		if r := rarityOption(item.Rarity); r != "" {
			q.SetFilter(GroupType, "rarity", OptionFilter(r))
		}
	case item.Rarity == parser.RarityNormal:
		q.SetFilter(GroupType, "rarity", OptionFilter("normal"))
	default:
		q.SetFilter(GroupType, "rarity", OptionFilter("nonunique"))
	}

	switch item.Rarity {
	case parser.RarityMagic:
		q.Type = magicBaseType(item)
	default:
		q.Type = strings.TrimPrefix(item.BaseType, "Superior ")
	}

	var unmatched []parser.Mod
	var sum StatSummary
	if !item.Unidentified {
		// Magic / rare armour is searched by its displayed defences, which
		// replace the local defence mods (a normal base's defences follow
		// from its type and quality).
		totals := false
		if strings.HasPrefix(cat, "armour.") && item.Rarity != parser.RarityNormal {
			totals = defenceFilters(q, item, opt.factor)
		}
		q.Stats, unmatched, sum = statGroups(item, matcher, opt, totals)
	}

	// Bases (no stat or defence filters) are priced by exact-or-higher item
	// level; items with them by their item level band.
	if item.ItemLevel > 0 {
		min := item.ItemLevel
		if hasValueFilters(q) {
			min = ilvlBandMin(item.ItemLevel)
		}
		if min > 0 {
			q.SetFilter(GroupType, "ilvl", RangeFilter(F(float64(min)), nil))
		}
	}
	stateFilters(q, item)
	// A fractured local defence mod is searched only as part of the defence
	// total, which would lose the "fractured" part: ask for fractured items.
	if item.FracturedItem && (item.Rarity == parser.RarityMagic || item.Rarity == parser.RarityRare) {
		q.SetFilter(GroupMisc, "fractured_item", BoolFilter(true))
	}
	return unmatched, sum
}

// defenceProperties maps the parser's armour properties to their
// equipment_filters ids.
var defenceProperties = []struct{ property, filter string }{
	{"Armour", "ar"},
	{"Evasion Rating", "ev"},
	{"Energy Shield", "es"},
	{"Runic Ward", "ward"},
}

// defenceFilters asks for at least factor × each defence the item displays.
// The displayed value already includes quality and the local defence mods;
// it is not scaled up to 20 % quality, which keeps the filter on the loose
// side. It reports whether it set any filter.
func defenceFilters(q *Query, item *parser.Item, factor float64) bool {
	set := false
	for _, d := range defenceProperties {
		if v := item.Properties[d.property]; v > 0 {
			q.SetFilter(GroupEquipment, d.filter, RangeFilter(F(statBound(v, factor)), nil))
			set = true
		}
	}
	return set
}

// hasValueFilters reports whether q filters on rolled values (stats or
// defence totals) rather than only on the base.
func hasValueFilters(q *Query) bool {
	return len(q.Stats) > 0 || q.Filters[GroupEquipment] != nil
}

// stateFilters sets corrupted / twice_corrupted / sanctified / mirrored from the item.
func stateFilters(q *Query, item *parser.Item) {
	corrupted := item.Corrupted || item.TwiceCorrupted
	q.SetFilter(GroupMisc, "corrupted", BoolFilter(corrupted))
	if corrupted {
		q.SetFilter(GroupMisc, "twice_corrupted", BoolFilter(item.TwiceCorrupted))
	}
	q.SetFilter(GroupMisc, "sanctified", BoolFilter(item.Sanctified))
	q.SetFilter(GroupMisc, "mirrored", BoolFilter(item.Mirrored))
	if item.Unidentified {
		q.SetFilter(GroupMisc, "identified", BoolFilter(false))
	}
}

func rarityOption(r parser.Rarity) string {
	switch r {
	case parser.RarityNormal:
		return "normal"
	case parser.RarityMagic:
		return "magic"
	case parser.RarityRare:
		return "rare"
	case parser.RarityUnique:
		return "unique"
	}
	return ""
}

// magicBaseType strips the affix names (known from the advanced clipboard
// format) from a magic item's name: "Abundant Gargantuan Life Flask of the
// Endless" → "Gargantuan Life Flask". When the names are unknown (plain format)
// the base cannot be told apart from the affixes and "" is returned; the
// category and stat filters still apply.
func magicBaseType(item *parser.Item) string {
	name := item.BaseType
	stripped, affixes := false, false
	for _, m := range item.Mods {
		switch {
		case m.Affix == parser.AffixPrefix && m.Name != "" && strings.HasPrefix(name, m.Name+" "):
			name = strings.TrimPrefix(name, m.Name+" ")
			stripped = true
		case m.Affix == parser.AffixSuffix && m.Name != "" && strings.HasSuffix(name, " "+m.Name):
			name = strings.TrimSuffix(name, " "+m.Name)
			stripped = true
		}
		if m.Affix == parser.AffixPrefix || m.Affix == parser.AffixSuffix || m.Type == parser.ModExplicit {
			affixes = true
		}
	}
	if stripped || !affixes {
		return name
	}
	return ""
}
