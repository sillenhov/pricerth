package trade

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

// Stat filter thresholds for rare / magic gear. Tier 1 is the best tier in
// PoE2's advanced item text. Every searched mod is a hard filter (no count
// group: spec section 2); the fallback ladder gives up the least valuable
// ones first.
const (
	// StatMinFactor: a stat filter asks for at least 90 % of the rolled value
	// (rounded; negative "reduced" values become a max instead of a min).
	StatMinFactor = 0.9
	// WeakTier: mods of effective tier 6 and worse (see effectiveTier) are
	// filler and are not searched, unless key (spec 7.3: fractured mods are
	// not exempt).
	WeakTier = 6
	// MaxStatFilters caps all stat filters (query complexity): the
	// lowest-priority non-key filters beyond it are left out.
	MaxStatFilters = 10

	// RelaxedStatMinFactor is the share of each non-key value (and of the
	// defence and DPS totals) the loose fallback rung asks for.
	RelaxedStatMinFactor = 0.8

	// PseudoEleRes replaces the individual elemental resistance filters.
	PseudoEleRes = "pseudo.pseudo_total_elemental_resistance"
)

// statOptions are what differs between the exact search, the totals search
// and a unique's key-mod search.
type statOptions struct {
	tuning   SearchTuning
	factor   float64         // share of each rolled value a listing must have
	rules    *modvalue.Rules // key / trash mod rules; nil = modvalue.Default()
	keysOnly bool            // search key mods only (uniques are found by name)
	// perStat searches every mod by its own stat: a pseudo total only takes
	// the mods no stat of their own can search (no match, or a value that
	// is not positive).
	perStat bool
}

var (
	// exactStats is the exact search: stat for stat (spec section 1b).
	exactStats = statOptions{factor: StatMinFactor, perStat: true}
	// strictStats is the totals search, pseudo totals replacing their parts:
	// the fallback ladder is built from it (and uniques search their key
	// mods with it).
	strictStats = statOptions{factor: StatMinFactor}
)

// Implicits normally follow the base type. Belt charm slots vary on the
// same base and get a separate filter. The resistance pseudo also includes
// implicit and rune resistances.
var searchedModTypes = map[parser.ModType]bool{
	parser.ModExplicit:   true,
	parser.ModFractured:  true,
	parser.ModDesecrated: true,
	parser.ModCrafted:    true,
	parser.ModEnchant:    true,
}

// StatSummary records how mods became stat filters.
type StatSummary struct {
	Required []string // stat ids required (the "and" group), keys first, then priority order
	// Skipped are the mods not searched, by text: weak (filler), trash,
	// placeholders (a pending Forgemark) and the lowest-priority ones beyond
	// MaxStatFilters.
	Skipped []string
	Trash   []string // trash mods among Skipped (reason "trash")
	// KeyUnmatched are key mods no trade stat matched: they cannot be required.
	KeyUnmatched []string
	Defence      []string // local defence mods left to the defence totals, by text
	Damage       []string // local damage mods left to the DPS totals, by text
}

// placeholderRe matches a pending league mark printed as a mod line of its
// own ("Greater Forgemark"): not a stat (spec 7.4).
var placeholderRe = regexp.MustCompile(`^(?:(?:(?:Greater|Perfect|Upgrading) )?Forgemark|Bloodmark)(?: \([^)]*\))?$`)

// isPlaceholder reports whether a mod line is a placeholder, never searched.
func isPlaceholder(text string) bool { return placeholderRe.MatchString(strings.TrimSpace(text)) }

// IsPlaceholder reports whether a mod line is a placeholder (a pending
// Forgemark): not a stat, never searched or valued (spec 7.4).
func IsPlaceholder(text string) bool { return isPlaceholder(text) }

// modTextNumberRe matches a number in a mod's text, with its sign.
var modTextNumberRe = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)

// statText is a mod's text in the form of a trade stat text: numbers as "#".
func statText(text string) string {
	return modTextNumberRe.ReplaceAllString(strings.TrimSpace(text), "#")
}

// IsLocalDefenceText reports whether a mod's text is one of the stats that change an armour
// item's own defences (see localDefenceStat), "increased" or "reduced"; the caller checks that
// the item is armour. It is the one locality test of the price package.
func IsLocalDefenceText(text string) bool { return localDefenceStat.MatchString(statText(text)) }

// IsLocalDamageText reports whether a mod's text is one of the stats that
// only feed a weapon's own damage and attack speed (see localDamageStat),
// "increased" or "reduced"; the caller checks that the item is a weapon with
// DPS.
func IsLocalDamageText(text string) bool { return localDamageStat.MatchString(statText(text)) }

// localCritStat is a weapon's local "#% increased Critical Hit Chance"
// ("reduced" too), as statText writes it; the flat "+#% to Critical Hit
// Chance" and "… for Spells" do not match.
var localCritStat = regexp.MustCompile(`^#% (?:increased|reduced) Critical Hit Chance$`)

// IsLocalCritText reports whether a mod's text is "#% increased Critical Hit Chance" (or
// "reduced"): on a weapon a local modifier of its own Critical Hit Chance.
func IsLocalCritText(text string) bool { return localCritStat.MatchString(statText(text)) }

// DeadCrit reports whether a weapon with these properties has a Critical Hit Chance of 0 (shown,
// and 0): its local increased crit lines multiply 0 and do nothing (trash on both sides, never
// searched).
func DeadCrit(props map[string]float64) bool {
	crit, ok := props["Critical Hit Chance"]
	return ok && crit == 0 && props["Attacks per Second"] > 0
}

type statCandidate struct {
	required bool    // user lock: keep the full roll, even on loose searches
	boost    float64 // relative change to search priority
	id       string
	value    float64
	key      bool     // key mod: always required, strict factor
	valuable bool     // a valuable mod (a pseudo total: one of its parts is)
	minor    bool     // a minor mod (several mods: every one of them is)
	pseudo   bool     // a pseudo total
	texts    []string // the mod texts behind it (a pseudo: the mods it totals)
	text     string   // the trade stat's text, e.g. "#% increased Rarity of Items found"
	option   int      // sent as {"option": N}: only for old-style option blocks (see valueOption)
	tier     int      // best tier of its mods (the game's); 0 = unknown
	weakTier int      // best effective tier of its mods (see effectiveTier): the weak rule
	order    int      // index of its first mod in the item
	units    float64  // value units of the mods it totals (LadderStat.Units)
	// fractured: a fractured modifier of the item feeds it (its own stat, or a pseudo total it
	// adds to). A search asks for fractured items only while it keeps such a stat (spec section
	// 2).
	fractured bool
}

// betterTier merges a mod of tier t and effective tier eff into c's best
// tiers (lower is better; 0 = unknown).
func (c *statCandidate) betterTier(t, eff int) {
	if t > 0 && (c.tier == 0 || t < c.tier) {
		c.tier = t
	}
	if eff > 0 && (c.weakTier == 0 || eff < c.weakTier) {
		c.weakTier = eff
	}
}

// role ranks c's role for the order: valuable 0, normal 1, minor 2.
func (c *statCandidate) role() int {
	switch {
	case c.valuable:
		return 0
	case c.minor:
		return 2
	}
	return 1
}

// effectiveTier is the tier the weak rule judges a mod by: a valuable mod's
// tier counts modvalue.ValuableTierBonus better, never better than 1. An
// unknown tier (0) stays unknown.
func effectiveTier(tier int, valuable bool) int {
	if valuable && tier > 0 {
		return max(1, tier-modvalue.ValuableTierBonus)
	}
	return tier
}

// tierRank orders tiers best first, an unknown tier after every known one.
func tierRank(t int) int {
	if t <= 0 {
		return math.MaxInt
	}
	return t
}

// before reports whether a has priority over b, i.e. is dropped later by the
// fallback ladder (spec 7.3): role (valuable, normal, minor), then tier (best
// first, unknown last), then item order. Fractured mods get no boost.
func (a *statCandidate) before(b *statCandidate) bool {
	if a.boost != b.boost {
		return a.boost > b.boost
	}
	if ra, rb := a.role(), b.role(); ra != rb {
		return ra < rb
	}
	if ra, rb := tierRank(a.tier), tierRank(b.tier); ra != rb {
		return ra < rb
	}
	return a.order < b.order
}

// byPriority sorts cs by priority (see before), keeping ties in their order.
func byPriority(cs []*statCandidate) {
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].before(cs[j]) })
}

// label names c for the user: a pseudo total by its trade text with the
// total ("+83% total Elemental Resistance"), one mod by its text, several mods
// of one stat by the stat's text with their sum when it has exactly one "#"
// ("27% increased Rarity of Items found"; the first mod's sign is kept), else
// by the first mod's text.
func (c *statCandidate) label() string {
	switch {
	case c.pseudo && c.text != "":
		return strings.Replace(c.text, "#", formatValue(c.value), 1)
	case len(c.texts) == 0:
		return c.id
	case len(c.texts) > 1 && strings.Count(c.text, "#") == 1 && c.value > 0 && c.option == 0:
		text := strings.Replace(c.text, "#", formatValue(c.value), 1)
		if strings.HasPrefix(c.texts[0], "+") && !strings.HasPrefix(text, "+") {
			text = "+" + text
		}
		return text
	}
	return c.texts[0]
}

// formatValue writes v without trailing zeros (83, 31.5).
func formatValue(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

// valueOption is the option a stat filter sends as its value. The 1.0 stat
// list names each option of an option stat by its own id, "<base>|<option>"
// (e.g. "enchant.stat_2954116742|57190" for "Allocates Doomsayer"), and the
// bare base id is not a stat: such ids are sent exactly as listed, with no
// option value. Only a stat from an old-style "option" block, listed under
// the bare id, takes its option as the value.
func valueOption(m stats.Match) int {
	if m.Option != 0 && !strings.Contains(m.ID, "|") {
		return m.Option
	}
	return 0
}

// candidateKey identifies a stat filter: two mods with the same key are one
// filter. Different options are different stats and never merge.
func candidateKey(m stats.Match) string {
	if opt := valueOption(m); opt != 0 {
		return m.ID + "|" + strconv.Itoa(opt)
	}
	return m.ID
}

// localDefenceStat matches the trade text of the stats that change an armour item's own Armour,
// Evasion or Energy Shield: flat, % and the % hybrids, with or without the "(Local)" marker the
// trade site adds where a global variant exists ("#% increased Energy Shield" and the hybrids
// have none and are local on armour). Global ("Global ..."), conditional ("... while ...") and
// "from Equipped ..." stats do not match. See TestLocalDefenceStats. A mod text's "reduced" form
// matches too (the matcher reads it as the same stat with the value negated); the trade site's
// stat texts never say "reduced" for these stats, so the search is the same.
var localDefenceStat = regexp.MustCompile(`^(?:\+?# to (?:Armour|Evasion Rating|maximum Energy Shield)|` +
	`#% (?:increased|reduced) (?:Armour|Evasion Rating|Energy Shield|Armour and Evasion|Armour and Energy Shield|` +
	`Evasion and Energy Shield|Armour, Evasion and Energy Shield))(?: \(Local\))?$`)

// isLocalDefence reports whether match is a local defence stat (on an armour
// item; the caller checks that).
func isLocalDefence(match stats.Match) bool { return localDefenceStat.MatchString(match.Text) }

// localDamageStat matches the trade text of the stats that only feed a
// weapon's own damage and attack speed (spec 7.2): added physical or
// elemental / chaos damage, increased physical damage and attack speed, with
// or without "(Local)", "increased" or "reduced" (see localDefenceStat).
// Critical hit, leech, skill levels and the rest do not match.
var localDamageStat = regexp.MustCompile(`^(?:Adds # to # (?:Physical|Fire|Cold|Lightning|Chaos) Damage|` +
	`#% (?:increased|reduced) (?:Physical Damage|Attack Speed))(?: \(Local\))?$`)

// isLocalDamage reports whether match is a local damage stat (on a weapon
// searched by its DPS; the caller checks that).
func isLocalDamage(match stats.Match) bool { return localDamageStat.MatchString(match.Text) }

// localTotals says which equipment totals a search has, replacing the local
// mods that feed them.
type localTotals struct {
	defence bool // Armour / Evasion / Energy Shield / Runic Ward (armour)
	damage  bool // DPS (weapons)
}

// modUnits are the value units of a mod of role and tier (estimator spec
// 8.2).
func modUnits(role modvalue.Role, tier int) float64 {
	return role.Weight() * modvalue.TierFactor(tier)
}

// pseudoUnits are the value units of the pseudo total id: those of every mod
// of item (any type; trash mods weigh 0, placeholders are left out) whose
// first direct part it is, as the estimator's profile counts them.
func pseudoUnits(item *parser.Item, id string, rules *modvalue.Rules) float64 {
	units := 0.0
	for _, m := range item.Mods {
		if isPlaceholder(m.Text) {
			continue
		}
		if parts := stats.PseudoParts(item.Class, m); len(parts) > 0 && parts[0] == id {
			units += modUnits(rules.Role(item.Class, m.Text), m.Tier)
		}
	}
	return units
}

// withoutTrash is item without its trash mods: they feed no pseudo total.
func withoutTrash(item *parser.Item, rules *modvalue.Rules) *parser.Item {
	cp := *item
	cp.Mods = nil
	for _, m := range item.Mods {
		if rules.Role(item.Class, m.Text) != modvalue.Trash {
			cp.Mods = append(cp.Mods, m)
		}
	}
	return &cp
}

// FilterStatID groups a searched stat with its crafted, desecrated
// and fractured forms. Implicits and runes cannot satisfy an affix lock.
func FilterStatID(domain, id string) string {
	d := parser.ModType(domain)
	if !searchedModTypes[d] || id == "" {
		return ""
	}
	if otherSourceTypes[d] {
		d = parser.ModExplicit
	}
	if _, suffix, ok := strings.Cut(id, "."); ok {
		id = suffix
	}
	return string(d) + "." + id
}

// otherSourceTypes are the mod types whose stat is searched by its explicit
// twin when the stat list has one: the buyer wants the stat, not its source.
var otherSourceTypes = map[parser.ModType]bool{parser.ModFractured: true, parser.ModDesecrated: true, parser.ModCrafted: true}

// statSelection is how the item's stat candidates became filters: what the
// fallback ladder (see fallbacks) takes apart.
type statSelection struct {
	keys   []*statCandidate // key mods: always required, at the strict factor
	and    []*statCandidate // the other stats, all required, in priority order
	totals localTotals      // the equipment totals the search has
}

// anyFractured reports whether one of cs is fed by a fractured modifier.
func anyFractured(cs ...[]*statCandidate) bool {
	for _, list := range cs {
		for _, c := range list {
			if c.fractured {
				return true
			}
		}
	}
	return false
}

// statGroupsOf is the one "and" group requiring keys and and (none when both
// are empty); every non-key value at factor, key values at StatMinFactor.
func statGroupsOf(keys, and []*statCandidate, factor float64) []StatGroup {
	if len(keys)+len(and) == 0 {
		return nil
	}
	g := StatGroup{Type: "and"}
	for _, c := range keys {
		g.Filters = append(g.Filters, c.filter(c.factor(factor)))
	}
	for _, c := range and {
		g.Filters = append(g.Filters, c.filter(c.factor(factor)))
	}
	return []StatGroup{g}
}

// statGroups turns the item's mods into one "and" group and lists the
// searched-type mods no stat matched. See selectStats.
func statGroups(item *parser.Item, matcher stats.Matcher, opt statOptions, totals localTotals) ([]StatGroup, []parser.Mod, StatSummary) {
	sel, unmatched, sum := selectStats(item, matcher, opt, totals)
	return statGroupsOf(sel.keys, sel.and, opt.factor), unmatched, sum
}

// selectStats chooses the item's stat filters: every searched mod is
// required, key mods first, then the others in priority order (see
// statCandidate.before), at most MaxStatFilters in all. Not searched: trash,
// placeholders, weak mods (effective tier WeakTier or worse, unless key) and
// mods no stat matches. Elemental resistances become one total elemental
// resistance filter whose tier is the best tier of its parts; chaos
// resistance stays its own filter (stat for stat, perStat: only the parts no
// stat of their own can search). With totals.defence (an armour item searched
// by its displayed defences) the local defence mods are left out, with
// totals.damage (a weapon searched by its DPS) the local damage mods: the
// totals already include them.
func selectStats(item *parser.Item, matcher stats.Matcher, opt statOptions, totals localTotals) (statSelection, []parser.Mod, StatSummary) {
	var sum StatSummary
	var unmatched []parser.Mod
	byID := map[string]*statCandidate{}
	var cands []*statCandidate
	pseudos := map[string]*statCandidate{} // pseudo stats fed by the mods, by id
	var pseudoOrder []*statCandidate
	for i, m := range item.Mods {
		if !searchedModTypes[m.Type] {
			continue
		}
		if isPlaceholder(m.Text) {
			sum.Skipped = append(sum.Skipped, m.Text)
			continue
		}
		role := opt.rules.Role(item.Class, m.Text)
		if DeadCrit(item.Properties) && IsLocalCritText(m.Text) {
			role = modvalue.Trash // multiplies a Critical Hit Chance of 0 (A6)
		}
		var match stats.Match
		var ok bool
		var pref StatPreference
		if len(opt.tuning.Stats) != 0 && matcher != nil {
			match, ok = matcher.Match(m)
			if ok {
				pref = opt.tuning.Stats[FilterStatID(string(m.Type), match.ID)]
			}
		}
		if role == modvalue.Trash && !pref.Required {
			sum.Skipped = append(sum.Skipped, m.Text)
			sum.Trash = append(sum.Trash, m.Text)
			continue
		}
		isKey := role == modvalue.Key || pref.Required
		if opt.keysOnly && !isKey {
			continue
		}
		valuable, minor := role == modvalue.Valuable, role == modvalue.Minor
		eff := effectiveTier(m.Tier, valuable)
		feeds := stats.PseudoParts(item.Class, m)
		if !ok && matcher != nil && (len(feeds) == 0 || opt.perStat) {
			match, ok = matcher.Match(m)
		}
		// Keep an edited resistance (or attribute) distinct from its
		// pseudo total so a different element cannot stand in for it.
		individual := pref.Required || pref.Weight > 0
		tunedTotal := slices.ContainsFunc(feeds, func(id string) bool { _, set := opt.tuning.Stats[id]; return set })
		if len(feeds) > 0 && !individual && (tunedTotal || !(opt.perStat && ok && match.ID != "" && match.Value > 0)) {
			// A pseudo total replaces its parts, whatever their source (stat
			// for stat: only the parts that cannot be searched by themselves).
			for _, id := range feeds {
				pc := pseudos[id]
				if pc == nil {
					pc = &statCandidate{id: id, pseudo: true, minor: true, order: i}
					pseudos[id] = pc
					pseudoOrder = append(pseudoOrder, pc)
				}
				pc.betterTier(m.Tier, eff)
				pc.key = pc.key || isKey
				pc.valuable = pc.valuable || valuable
				pc.minor = pc.minor && minor
				// A fractured part makes the total fractured only when it would be searched on
				// its own (not weak, or a key): a weak fractured line in a total is filler.
				pc.fractured = pc.fractured || m.Type == parser.ModFractured && (eff < WeakTier || isKey)
				pc.texts = append(pc.texts, m.Text)
			}
			continue
		}
		if !ok || match.ID == "" {
			unmatched = append(unmatched, m)
			if isKey {
				sum.KeyUnmatched = append(sum.KeyUnmatched, m.Text)
			}
			continue
		}
		if !pref.Required && totals.defence && isLocalDefence(match) {
			sum.Defence = append(sum.Defence, m.Text)
			continue
		}
		if !pref.Required && totals.damage && isLocalDamage(match) {
			sum.Damage = append(sum.Damage, m.Text)
			continue
		}
		if eff >= WeakTier && !isKey && pref.Weight <= 1 {
			sum.Skipped = append(sum.Skipped, m.Text)
			continue
		}
		if otherSourceTypes[m.Type] || otherSourceTypes[parser.ModType(match.Category)] {
			if em, can := matcher.(stats.ExplicitMapper); can {
				if id, found := em.ExplicitID(match.ID); found {
					match.ID, match.Category = id, string(parser.ModExplicit)
				}
			}
		}
		units, boost := modUnits(role, m.Tier), 0.0
		if pref.Weight > 0 {
			units *= pref.Weight
			boost = pref.Weight - 1
		}
		key := candidateKey(match)
		if c := byID[key]; c != nil {
			// The same stat from two mods (e.g. a hybrid and a flat prefix):
			// trade sums them, so do we.
			c.value += match.Value
			c.units += units
			c.required = c.required || pref.Required
			c.key = c.key || isKey
			c.valuable = c.valuable || valuable
			c.minor = c.minor && minor
			c.fractured = c.fractured || m.Type == parser.ModFractured
			c.betterTier(m.Tier, eff)
			c.texts = append(c.texts, m.Text)
			continue
		}
		c := &statCandidate{required: pref.Required, boost: boost, id: match.ID, value: match.Value, option: valueOption(match), key: isKey,
			valuable: valuable, minor: minor, texts: []string{m.Text}, text: match.Text, order: i, units: units,
			fractured: m.Type == parser.ModFractured}
		c.betterTier(m.Tier, eff)
		byID[key] = c
		cands = append(cands, c)
	}
	if len(pseudoOrder) > 0 {
		totals := map[string]stats.Match{}
		for _, p := range stats.Pseudo(withoutTrash(item, opt.rules)) {
			totals[p.ID] = p
		}
		if len(opt.tuning.Stats) > 0 {
			for _, p := range stats.Pseudo(item) {
				if _, ok := opt.tuning.Stats[p.ID]; ok {
					totals[p.ID] = p
				}
			}
		}
		skipped := map[string]bool{}
		for _, pc := range pseudoOrder {
			pc.units = pseudoUnits(item, pc.id, opt.rules)
			if pref, ok := opt.tuning.Stats[pc.id]; ok {
				pc.key = pc.key || pref.Required
				pc.required = pref.Required
				if pref.Weight > 0 {
					pc.units *= pref.Weight
					pc.boost = pref.Weight - 1
				}
			}
			pc.text = totals[pc.id].Text
			switch pc.value = totals[pc.id].Value; {
			case pc.value <= 0:
				// Not positive: no pseudo filter.
			case pc.weakTier >= WeakTier && !pc.key && pc.boost <= 0:
				for _, text := range pc.texts {
					if !skipped[text] {
						skipped[text] = true
						sum.Skipped = append(sum.Skipped, text)
					}
				}
			default:
				cands = append(cands, pc)
			}
		}
		sort.SliceStable(cands, func(i, j int) bool { return cands[i].order < cands[j].order })
	}

	var keys, and []*statCandidate
	if c := beltCharmKey(item); c != nil {
		keys = append(keys, c)
	}
	for _, c := range cands {
		if c.key {
			keys = append(keys, c)
		} else {
			and = append(and, c)
		}
	}
	byPriority(and)
	// Key mods are always required; the lowest-priority others beyond
	// MaxStatFilters are left out.
	if room := max(MaxStatFilters-len(keys), 0); len(and) > room {
		for _, c := range and[room:] {
			for _, text := range c.texts {
				if !slices.Contains(sum.Skipped, text) {
					sum.Skipped = append(sum.Skipped, text)
				}
			}
		}
		and = and[:room]
	}

	for _, c := range keys {
		sum.Required = append(sum.Required, c.id)
	}
	for _, c := range and {
		sum.Required = append(sum.Required, c.id)
	}
	return statSelection{keys: keys, and: and, totals: totals}, unmatched, sum
}

func beltCharmKey(item *parser.Item) *statCandidate {
	if slots := BeltCharmSlots(item); slots > 0 {
		return &statCandidate{id: beltCharmStat, key: true, value: float64(slots)}
	}
	return nil
}

// factor is the share of the rolled value c asks for: key mods always use the
// strict factor, also in the loose fallback rung.
func (c *statCandidate) factor(f float64) float64 {
	if c.key {
		return StatMinFactor
	}
	return f
}

// filter is c's stat filter: an old-style option goes in the value; any other
// stat (an "id|option" one included) is bounded by its value when it has one
// ("+3 to Level of all Fireball Skills") and sent bare when it has none
// ("Allocates Doomsayer", "Upgrades Radius to Medium").
func (c *statCandidate) filter(factor float64) StatFilter {
	f := StatFilter{ID: c.id}
	switch {
	case c.id == beltCharmStat:
		// The belt's own roll survives every relaxation. A one-slot
		// belt needs an upper bound or it also finds two-slot belts.
		f.Value = &StatValue{Min: F(2)}
		if c.value == 1 {
			f.Value = &StatValue{Min: F(1), Max: F(1)}
		}
	case c.option != 0:
		f.Value = &StatValue{Option: c.option}
	case c.required && c.value > 0:
		f.Value = &StatValue{Min: F(c.value)}
	case c.required && c.value < 0:
		f.Value = &StatValue{Max: F(c.value)}
	case c.value > 0:
		f.Value = &StatValue{Min: F(statBound(c.value, factor))}
	case c.value < 0:
		// Negated stat ("35% reduced" for an "increased" stat): more negative
		// is the better roll, so bound it from above.
		f.Value = &StatValue{Max: F(statBound(c.value, factor))}
	}
	return f
}

// StatBound is value × StatMinFactor rounded to an integer (to one decimal for
// fractional values such as "1.5% of ... Leeched").
func StatBound(v float64) float64 { return statBound(v, StatMinFactor) }

func statBound(v, factor float64) float64 {
	b := v * factor
	if v == math.Trunc(v) {
		return math.Round(b)
	}
	return math.Round(b*10) / 10
}
