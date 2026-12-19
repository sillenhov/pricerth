package trade

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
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

	// Search matches the item stat for stat (no pseudo totals; uniques
	// excepted), every searched stat required. Ladder describes the searches
	// to try when Search finds too few listings: the near search, subsets of
	// the stats, weaker rolls (see Ladder). Built for rare / magic gear
	// with stat, defence or DPS filters and a known category; nil for every other
	// plan.
	Ladder *Ladder

	// Unmatched lists the value-bearing mods no trade stat matched.
	Unmatched []parser.Mod
	// Warnings are problems with the search itself, e.g. a key mod that no
	// trade stat matches.
	Warnings []string
	// Mods summarises the stat filters chosen (for debugging and the report).
	Mods StatSummary
	// FewerSockets is a unique's search with one socket fewer, sent when Search (which asks for
	// the item's sockets above its class maximum) finds no listing, or a corrupted gem's at its
	// level with one support socket fewer, sent when HigherLevel finds none either; nil
	// otherwise.
	FewerSockets *FallbackSearch
	// HigherLevel is a corrupted gem's search from its level up (its sockets kept), sent when
	// Search finds no listing; nil otherwise.
	HigherLevel *FallbackSearch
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
	return BuildQueryAdjusted(item, matcher, game, rules, SearchTuning{})
}

// SearchTuning is scoped to one gear check. Stat preferences are keyed
// by FilterStatID and equipment minima by property name. The caller
// validates them against the checked item.
type SearchTuning struct {
	KeepBase     bool
	Stats        map[string]StatPreference
	EquipmentMin map[string]float64
}

type StatPreference struct {
	Required bool
	Weight   float64
}

func (t SearchTuning) applyMinima(q *Query) {
	for _, d := range defenceProperties {
		if v := t.EquipmentMin[d.property]; v > 0 {
			q.SetFilter(GroupEquipment, d.filter, RangeFilter(F(v), nil))
		}
	}
	if v := t.EquipmentMin["Total DPS"]; v > 0 {
		q.SetFilter(GroupEquipment, "dps", RangeFilter(F(v), nil))
	}
}

// BuildQueryAdjusted applies the same per-item requirements to the exact
// and broader gear searches, including the last loose fallback.
func BuildQueryAdjusted(item *parser.Item, matcher stats.Matcher, game GameData, rules *modvalue.Rules, tuning SearchTuning) *Plan {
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
		q.Stats, _, sum = statGroups(item, matcher, keys, localTotals{})
		p.Mods = sum
		socketFilter(q, item)
		// A unique tablet is worth its uses too; before fewerSockets copies the search.
		usesFilter(q, item, StatMinFactor)
		p.FewerSockets = fewerSockets(p.Search, item)
		for _, t := range sum.KeyUnmatched {
			p.Warnings = append(p.Warnings, fmt.Sprintf("could not require %q in the search", t))
		}
	case item.IsWaystone():
		waystoneQuery(q, item)
	case item.IsGem():
		gemQuery(q, item)
		p.HigherLevel, p.FewerSockets = gemFallbacks(p.Search, item)
	default:
		exact, totals := exactStats, strictStats
		exact.rules, totals.rules = rules, rules
		exact.tuning, totals.tuning = tuning, tuning
		_, p.Unmatched, p.Mods = gearQuery(q, item, matcher, game, exact)
		for _, t := range p.Mods.KeyUnmatched {
			p.Warnings = append(p.Warnings, fmt.Sprintf("could not require %q in the search", t))
		}
		if item.Rarity != parser.RarityNormal && hasValueFilters(q) && q.Filters[GroupType] != nil && q.Filters[GroupType].Filters["category"].Option != "" {
			t := newSearchRequest()
			sel, _, _ := gearQuery(&t.Query, item, matcher, game, totals)
			p.Ladder = newLadder(t, item, sel)
			p.Ladder.tuning = tuning
			if tuning.KeepBase {
				p.Ladder.base.Type = q.Type
			}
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
	// A corrupted gem can gain neither a level nor a socket: exactly its level, at least its
	// sockets. An uncorrupted one is searched from its level up, its sockets left open (they can
	// be added).
	corrupted := item.Corrupted || item.TwiceCorrupted
	if item.GemLevel > 0 {
		var top *float64
		if corrupted {
			top = F(float64(item.GemLevel))
		}
		q.SetFilter(GroupMisc, "gem_level", RangeFilter(F(float64(item.GemLevel)), top))
	}
	if corrupted && item.GemSockets > 0 {
		q.SetFilter(GroupMisc, "gem_sockets", RangeFilter(F(float64(item.GemSockets)), nil))
	}
	if item.Quality > 0 {
		q.SetFilter(GroupType, "quality", RangeFilter(F(float64(item.Quality)), nil))
	}
	q.SetFilter(GroupMisc, "corrupted", BoolFilter(corrupted))
	if corrupted {
		q.SetFilter(GroupMisc, "twice_corrupted", BoolFilter(item.TwiceCorrupted))
	}
}

// gemFallbacks are a corrupted gem's searches for when s, its exact search, finds nothing: from
// its level up with its sockets kept (a ceiling: a higher level is worth more), and at its level
// with one support socket fewer, no socket filter at 0 (a floor). Both nil for an uncorrupted
// gem; fewer nil without support sockets.
func gemFallbacks(s *SearchRequest, item *parser.Item) (higher, fewer *FallbackSearch) {
	if !(item.Corrupted || item.TwiceCorrupted) {
		return nil, nil
	}
	if item.GemLevel > 0 {
		req := &SearchRequest{Query: s.Query.clone(), Sort: s.Sort}
		req.Query.SetFilter(GroupMisc, "gem_level", RangeFilter(F(float64(item.GemLevel)), nil))
		higher = &FallbackSearch{Search: req, Kind: FallbackGemLevel, Level: item.GemLevel}
	}
	if item.GemSockets > 0 {
		req := &SearchRequest{Query: s.Query.clone(), Sort: s.Sort}
		if n := item.GemSockets - 1; n > 0 {
			req.Query.SetFilter(GroupMisc, "gem_sockets", RangeFilter(F(float64(n)), nil))
		} else {
			delete(req.Query.Filters[GroupMisc].Filters, "gem_sockets")
		}
		fewer = &FallbackSearch{Search: req, Kind: FallbackSockets, Sockets: item.GemSockets}
	}
	return higher, fewer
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

// gearQuery fills q for magic / rare / normal gear and returns how the mods
// became stat filters. Unidentified items can still show belt charm slots.
func gearQuery(q *Query, item *parser.Item, matcher stats.Matcher, game GameData, opt statOptions) (statSelection, []parser.Mod, StatSummary) {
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
		q.Type = item.MagicBaseType()
	default:
		q.Type = strings.TrimPrefix(item.BaseType, "Superior ")
	}

	var sel statSelection
	var unmatched []parser.Mod
	var sum StatSummary
	if !item.Unidentified {
		// Magic / rare armour is searched by its displayed defences and
		// weapons by their DPS, which replace the local mods that feed them
		// (a normal base's follow from its type and quality).
		var totals localTotals
		if item.Rarity != parser.RarityNormal {
			if strings.HasPrefix(cat, "armour.") {
				totals.defence = defenceFilters(q, item, opt.factor)
			}
			totals.damage = dpsFilters(q, item, WeaponDPSFactor, opt.factor)
		}
		opt.tuning.applyMinima(q)
		sel, unmatched, sum = selectStats(item, matcher, opt, totals)
		q.Stats = statGroupsOf(sel.keys, sel.and, opt.factor)
	} else if c := beltCharmKey(item); c != nil {
		sel.keys = []*statCandidate{c}
		sum.Required = []string{c.id}
		q.Stats = statGroupsOf(sel.keys, nil, opt.factor)
	}
	usesFilter(q, item, opt.factor)

	// Bases (no stat, defence or DPS filters) are priced by exact-or-higher item
	// level; items with them by their item level band.
	if item.ItemLevel > 0 && !IsTablet(item.Class) { // a tablet's item level says nothing
		min := item.ItemLevel
		if hasValueFilters(q) {
			min = ilvlBandMin(item.ItemLevel)
		}
		if min > 0 {
			q.SetFilter(GroupType, "ilvl", RangeFilter(F(float64(min)), nil))
		}
	}
	stateFilters(q, item)
	socketFilter(q, item)
	baseQualityFilter(q, item)
	// Fractured items only while the search asks for a stat a fractured modifier feeds (spec
	// section 2): a fractured line that is not searched (trash, weak filler, a line in a defence
	// or DPS total) says nothing about the market of a finished item.
	if fracturable(item) && anyFractured(sel.keys, sel.and) {
		q.SetFilter(GroupMisc, "fractured_item", BoolFilter(true))
	}
	return sel, unmatched, sum
}

// fracturable reports whether item's searches may ask for fractured items:
// a fractured magic or rare item (a unique is found by its name).
func fracturable(item *parser.Item) bool {
	return item.FracturedItem && (item.Rarity == parser.RarityMagic || item.Rarity == parser.RarityRare)
}

// defenceProperties maps the parser's armour properties to their
// equipment_filters ids; quality says whether the trade site compares the
// value at 20 % quality (spec 7.1: Runic Ward is not scaled).
var defenceProperties = []struct {
	property, filter string
	quality          bool
}{
	{"Armour", "ar", true},
	{"Evasion Rating", "ev", true},
	{"Energy Shield", "es", true},
	{"Runic Ward", "ward", false},
}

// QualityAsIs keeps the printed values for corrupted items. Players cannot
// raise their quality and the trade site compares them as listed.
func QualityAsIs(corrupted, twiceCorrupted bool) bool { return corrupted || twiceCorrupted }

// defenceFilters asks for at least factor × each defence the item displays,
// Armour, Evasion and Energy Shield as at 20 % quality (the trade site
// filters them so), a corrupted item's as they are (QualityAsIs). The
// displayed value already includes the local defence mods. It reports
// whether it set any filter.
func defenceFilters(q *Query, item *parser.Item, factor float64) bool {
	set := false
	asIs := QualityAsIs(item.Corrupted, item.TwiceCorrupted)
	for _, d := range defenceProperties {
		if v := item.Properties[d.property]; v > 0 {
			if d.quality && !asIs {
				v = modvalue.QualityNorm(v, item.Quality)
			}
			q.SetFilter(GroupEquipment, d.filter, RangeFilter(F(statBound(v, factor)), nil))
			set = true
		}
	}
	return set
}

// weaponDPS is a weapon's damage per second as the trade site filters it
// (spec 7.2): pdps = physical damage × attacks per second at 20 % quality
// (asIs: at its own; QualityAsIs), edps = elemental (Elemental, Fire, Cold
// and Lightning Damage) × attacks per second, dps = pdps + edps + chaos
// damage × attacks per second. ok is false without "Attacks per Second" or
// any damage.
func weaponDPS(props map[string]float64, quality int, asIs bool) (dps, pdps, edps float64, ok bool) {
	aps := props["Attacks per Second"]
	if aps <= 0 {
		return 0, 0, 0, false
	}
	pdps = props["Physical Damage"] * aps
	if !asIs {
		pdps = modvalue.QualityNorm(pdps, quality)
	}
	edps = (props["Elemental Damage"] + props["Fire Damage"] + props["Cold Damage"] + props["Lightning Damage"]) * aps
	dps = pdps + edps + props["Chaos Damage"]*aps
	return dps, pdps, edps, dps > 0
}

// dpsFilters asks a weapon for at least dpsFactor × its DPS, and × its
// physical or elemental DPS when that is at least half of it (spec 7.2,
// 9.9: WeaponDPSFactor or WeaponLooseDPSFactor), and for its attacks per
// second at apsBound of the search's factor (spec 7.2b). It reports whether
// it set any filter.
func dpsFilters(q *Query, item *parser.Item, dpsFactor, factor float64) bool {
	dps, pdps, edps, ok := weaponDPS(item.Properties, item.Quality, QualityAsIs(item.Corrupted, item.TwiceCorrupted))
	if !ok {
		return false
	}
	q.SetFilter(GroupEquipment, "dps", RangeFilter(F(statBound(dps, dpsFactor)), nil))
	if pdps > 0 && pdps >= dps/2 {
		q.SetFilter(GroupEquipment, "pdps", RangeFilter(F(statBound(pdps, dpsFactor)), nil))
	}
	if edps > 0 && edps >= dps/2 {
		q.SetFilter(GroupEquipment, "edps", RangeFilter(F(statBound(edps, dpsFactor)), nil))
	}
	q.SetFilter(GroupEquipment, "aps", RangeFilter(F(apsBound(item.Properties["Attacks per Second"], factor)), nil))
	return true
}

// apsBound is the least attacks per second a search with factor asks of a
// weapon with aps: aps × (1 − (1 − factor)/2) rounded down to two decimals
// (0.95 of it at 90 %, 0.90 at 80 %; spec 7.2b). No upper bound: a faster
// weapon is still a comparable.
func apsBound(aps, factor float64) float64 {
	return math.Floor(aps*(1-(1-factor)/2)*100+1e-6) / 100
}

// Sockets and belt charm slots alone must not lower a crafting base's
// item-level requirement or allow a fallback across unrelated bases.
func hasValueFilters(q *Query) bool {
	for _, group := range q.Stats {
		for _, f := range group.Filters {
			if f.ID != beltCharmStat {
				return true
			}
		}
	}
	if g := q.Filters[GroupEquipment]; g != nil {
		for id := range g.Filters {
			if id != socketFilterID {
				return true
			}
		}
	}
	return false
}

const beltCharmStat = "implicit.stat_1416292992"

var beltCharmLine = regexp.MustCompile(`^Has \+?([1-9]) Charm Slots?$`)

// BeltCharmSlots reads the roll on the item. Bonuses from the character,
// other gear and socketed runes do not change this implicit.
func BeltCharmSlots(item *parser.Item) int {
	if item == nil || item.Class != "Belts" {
		return 0
	}
	for _, mod := range item.Mods {
		if mod.Type == parser.ModImplicit {
			if match := beltCharmLine.FindStringSubmatch(mod.Text); match != nil {
				n, _ := strconv.Atoi(match[1])
				return n
			}
		}
	}
	return 0
}

// Sockets above the class maximum: a weapon or armour class takes at most one or two sockets; a
// drop with one more (an "Exceptional" base) or a corruption that added one is a different item
// on the market, so its searches ask for its sockets like a key.
const socketFilterID = "total_augment_sockets"

// twoSocketClasses are the classes that take two sockets; every other
// weapon and armour class (oneSocketClasses) takes one, other classes none.
var (
	twoSocketClasses = []string{"Body Armours", "Bows", "Crossbows", "Quarterstaves", "Staves", "Talismans",
		"Two Hand Maces", "Two Hand Swords", "Two Hand Axes"}
	oneSocketClasses = []string{"Helmets", "Gloves", "Boots", "Shields", "Bucklers", "Foci", "One Hand Maces",
		"One Hand Swords", "One Hand Axes", "Spears", "Flails", "Wands", "Sceptres", "Claws", "Daggers"}
)

// ClassMaxSockets is how many sockets an item of class takes without an exceptional base or a
// corruption: 2, 1 or 0. "Fishing Rods" and "Traps" are left at 0 on purpose: they carry no
// sockets. An unknown class counts 0 too, so any socket on such an item is kept in its search.
func ClassMaxSockets(class string) int {
	switch {
	case slices.Contains(twoSocketClasses, class):
		return 2
	case slices.Contains(oneSocketClasses, class):
		return 1
	}
	return 0
}

// ExtraSockets is how many of sockets an item of class has above its class
// maximum (0 at or below it).
func ExtraSockets(class string, sockets int) int {
	return max(0, sockets-ClassMaxSockets(class))
}

// Tablets: a tablet's price follows how many uses it has left, and its type (Irradiated,
// Delirium Precursor, …) is a different market. Every tablet search keeps the base type and asks
// for ceil(uses × the search's factor) uses remaining; none filters the item level.
const PseudoUsesRemaining = "pseudo.pseudo_number_of_uses_remaining"

// usesRe reads the uses of a tablet's implicit ("… to a Map\n17 uses
// remaining", the trade site's "… to a Map \n10 uses remaining").
var usesRe = regexp.MustCompile(`(\d+) uses? remaining`)

// IsTablet reports whether class is the tablets' item class.
func IsTablet(class string) bool { return class == "Tablet" || class == "Tablets" }

// UsesRemaining is the uses in a tablet implicit's text; false when text
// has none.
func UsesRemaining(text string) (int, bool) {
	m := usesRe.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// TabletUses is the uses remaining of a tablet: the number of its implicit
// whose text says "uses remaining"; 0 for any other item.
func TabletUses(item *parser.Item) int {
	if item == nil || !IsTablet(item.Class) {
		return 0
	}
	for _, m := range item.Mods {
		if n, ok := UsesRemaining(m.Text); ok && m.Type == parser.ModImplicit {
			return n
		}
	}
	return 0
}

// usesFilter asks a tablet's search for ceil(uses × factor) uses remaining,
// at least 1, in its "and" group.
func usesFilter(q *Query, item *parser.Item, factor float64) {
	u := TabletUses(item)
	if u <= 0 {
		return
	}
	f := StatFilter{ID: PseudoUsesRemaining, Value: &StatValue{Min: F(max(1, math.Ceil(float64(u)*factor-1e-9)))}}
	if len(q.Stats) == 0 {
		q.Stats = []StatGroup{{Type: "and"}}
	}
	q.Stats[0].Filters = append(q.Stats[0].Filters, f)
}

// QualityAboveFull reports whether item is a Normal or Magic item with quality above 20 %, which
// no currency adds (an "Exceptional" drop: up to 30 %): on a base bought for crafting it is the
// price. A rare's or unique's quality is in its defences and damage.
func QualityAboveFull(item *parser.Item) bool {
	return (item.Rarity == parser.RarityNormal || item.Rarity == parser.RarityMagic) && item.Quality > modvalue.FullQuality
}

// baseQualityFilter asks for the quality of a QualityAboveFull item, on
// every search it sends (the filter the gem search uses).
func baseQualityFilter(q *Query, item *parser.Item) {
	if QualityAboveFull(item) {
		q.SetFilter(GroupType, "quality", RangeFilter(F(float64(item.Quality)), nil))
	}
}

// socketFilter asks for the item's sockets when it has more than its class takes, on any item
// (corrupted or not).
func socketFilter(q *Query, item *parser.Item) {
	if ExtraSockets(item.Class, item.RuneSockets) > 0 {
		q.SetFilter(GroupEquipment, socketFilterID, RangeFilter(F(float64(item.RuneSockets)), nil))
	}
}

// fewerSockets is a unique's search s with one socket fewer than the item
// has: the minimum lowered by one, none once that is the class maximum;
// nil when s asks for no sockets.
func fewerSockets(s *SearchRequest, item *parser.Item) *FallbackSearch {
	if ExtraSockets(item.Class, item.RuneSockets) <= 0 {
		return nil
	}
	req := &SearchRequest{Query: s.Query.clone(), Sort: s.Sort}
	g := req.Query.Filters[GroupEquipment]
	if n := item.RuneSockets - 1; n > ClassMaxSockets(item.Class) {
		g.Filters[socketFilterID] = RangeFilter(F(float64(n)), nil)
	} else {
		delete(g.Filters, socketFilterID)
		if len(g.Filters) == 0 {
			delete(req.Query.Filters, GroupEquipment)
		}
	}
	return &FallbackSearch{Search: req, Kind: FallbackSockets, Sockets: item.RuneSockets}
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
