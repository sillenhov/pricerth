package trade

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

// Stat filter thresholds for rare / magic gear. Tier 1 is the best tier in
// PoE2's advanced item text. The goal: required filters for what drives the
// price, and a count group so items sharing most of the remaining mods match.
const (
	// StatMinFactor: a stat filter asks for at least 90 % of the rolled value
	// (rounded; negative "reduced" values become a max instead of a min).
	StatMinFactor = 0.9
	// StrongTier: mods of tier 1–2 (and fractured mods) go to the "and" group.
	StrongTier = 2
	// WeakTier: mods of tier 6 and worse are filler and are not searched.
	WeakTier = 6
	// MaxRequired caps the "and" group; further strong mods join the count group.
	MaxRequired = 3
	// MaxStatFilters caps all stat filters (query complexity).
	MaxStatFilters = 10

	// The one relaxed retry (see Plan.Relaxed) asks for 80 % of each value,
	// caps the "and" group at 2 and needs one count-group mod fewer.
	RelaxedStatMinFactor = 0.8
	RelaxedMaxRequired   = 2
	RelaxedCountSlack    = 1

	// PseudoEleRes replaces the individual elemental resistance filters.
	PseudoEleRes = "pseudo.pseudo_total_elemental_resistance"
)

// statOptions are what differs between the strict search and the relaxed retry.
type statOptions struct {
	factor   float64         // share of each rolled value a listing must have
	maxAnd   int             // cap on the "and" group
	slack    int             // the count-group minimum is reduced by this, never below 1
	relaxed  bool            // cap the "and" group strictly (fractured mods included)
	rules    *modvalue.Rules // key / trash mod rules; nil = modvalue.Default()
	keysOnly bool            // search key mods only (uniques are found by name)
}

var (
	strictStats  = statOptions{factor: StatMinFactor, maxAnd: MaxRequired}
	relaxedStats = statOptions{factor: RelaxedStatMinFactor, maxAnd: RelaxedMaxRequired, slack: RelaxedCountSlack, relaxed: true}
)

// countMin is how many of n count-group mods a listing must have: ⌈2n/3⌉
// (1→1, 2→2, 3→2, 4→3, 5→4, 6→4).
func countMin(n int) int { return (2*n + 2) / 3 }

// searchedModTypes are the mod types that become stat filters. Implicits are
// fixed by the base type (already filtered), runes can be swapped and skills
// come with the base, so they are left out. (The total elemental resistance
// pseudo still counts implicit and rune resistances, as the trade site does.)
var searchedModTypes = map[parser.ModType]bool{
	parser.ModExplicit:   true,
	parser.ModFractured:  true,
	parser.ModDesecrated: true,
	parser.ModCrafted:    true,
	parser.ModEnchant:    true,
}

// StatSummary records how mods became stat filters.
type StatSummary struct {
	Required []string // stat ids in the "and" group
	Count    []string // stat ids in the "count" group
	CountMin int      // matches needed from Count
	Skipped  []string // weak (filler) and trash mods not searched, by text
	Trash    []string // trash mods among Skipped (reason "trash")
	// KeyUnmatched are key mods no trade stat matched: they cannot be required.
	KeyUnmatched []string
	Defence      []string // local defence mods left to the defence totals, by text
}

type statCandidate struct {
	id       string
	value    float64
	key      bool     // key mod: always required, strict factor
	texts    []string // pseudo: the mod texts it totals
	option   int      // sent as {"option": N}: only for old-style option blocks (see valueOption)
	tier     int      // 0 = unknown
	required bool
	order    int
}

// betterTier merges tier t into c's best tier (lower is better; 0 = unknown).
func (c *statCandidate) betterTier(t int) {
	if t > 0 && (c.tier == 0 || t < c.tier) {
		c.tier = t
	}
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

// localDefenceStat matches the trade text of the stats that change an armour
// item's own Armour, Evasion or Energy Shield: flat, % and the % hybrids, with
// or without the "(Local)" marker the trade site adds where a global variant
// exists ("#% increased Energy Shield" and the hybrids have none and are local
// on armour). Global ("Global ..."), conditional ("... while ...") and
// "from Equipped ..." stats do not match. See TestLocalDefenceStats.
var localDefenceStat = regexp.MustCompile(`^(?:\+?# to (?:Armour|Evasion Rating|maximum Energy Shield)|` +
	`#% increased (?:Armour|Evasion Rating|Energy Shield|Armour and Evasion|Armour and Energy Shield|` +
	`Evasion and Energy Shield|Armour, Evasion and Energy Shield))(?: \(Local\))?$`)

// isLocalDefence reports whether match is a local defence stat (on an armour
// item; the caller checks that).
func isLocalDefence(match stats.Match) bool { return localDefenceStat.MatchString(match.Text) }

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

// otherSourceTypes are the mod types whose stat is searched by its explicit
// twin when the stat list has one: the buyer wants the stat, not its source.
var otherSourceTypes = map[parser.ModType]bool{parser.ModFractured: true, parser.ModDesecrated: true, parser.ModCrafted: true}

// statGroups turns the item's mods into an "and" group (strongest mods) and a
// "count" group (the rest), and lists the searched-type mods no stat matched.
// Elemental resistances become one total elemental resistance filter whose
// tier is the best tier of its parts; chaos resistance stays its own filter.
// With defenceTotals (an armour item searched by its displayed defences) the
// local defence mods are left out: the totals already include them.
func statGroups(item *parser.Item, matcher stats.Matcher, opt statOptions, defenceTotals bool) ([]StatGroup, []parser.Mod, StatSummary) {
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
		fracturedMod := m.Type == parser.ModFractured
		role := opt.rules.Role(item.Class, m.Text)
		if role == modvalue.Trash {
			sum.Skipped = append(sum.Skipped, m.Text)
			sum.Trash = append(sum.Trash, m.Text)
			continue
		}
		isKey := role == modvalue.Key
		if opt.keysOnly && !isKey {
			continue
		}
		if feeds := stats.PseudoParts(item.Class, m); len(feeds) > 0 {
			// A pseudo total replaces its parts, whatever their source.
			for _, id := range feeds {
				pc := pseudos[id]
				if pc == nil {
					pc = &statCandidate{id: id, order: i}
					pseudos[id] = pc
					pseudoOrder = append(pseudoOrder, pc)
				}
				pc.betterTier(m.Tier)
				pc.required = pc.required || fracturedMod
				pc.key = pc.key || isKey
				pc.texts = append(pc.texts, m.Text)
			}
			continue
		}
		var match stats.Match
		ok := false
		if matcher != nil {
			match, ok = matcher.Match(m)
		}
		if !ok || match.ID == "" {
			unmatched = append(unmatched, m)
			if isKey {
				sum.KeyUnmatched = append(sum.KeyUnmatched, m.Text)
			}
			continue
		}
		if defenceTotals && isLocalDefence(match) {
			sum.Defence = append(sum.Defence, m.Text)
			continue
		}
		if m.Tier >= WeakTier && !isKey {
			sum.Skipped = append(sum.Skipped, m.Text)
			continue
		}
		fractured := fracturedMod || match.Category == string(parser.ModFractured)
		if otherSourceTypes[m.Type] || otherSourceTypes[parser.ModType(match.Category)] {
			if em, can := matcher.(stats.ExplicitMapper); can {
				if id, found := em.ExplicitID(match.ID); found {
					match.ID, match.Category = id, string(parser.ModExplicit)
				}
			}
		}
		key := candidateKey(match)
		if c := byID[key]; c != nil {
			// The same stat from two mods (e.g. a hybrid and a flat prefix):
			// trade sums them, so do we.
			c.value += match.Value
			c.required = c.required || fractured
			c.key = c.key || isKey
			c.betterTier(m.Tier)
			continue
		}
		c := &statCandidate{id: match.ID, value: match.Value, option: valueOption(match), tier: m.Tier, required: fractured, key: isKey, order: i}
		byID[key] = c
		cands = append(cands, c)
	}
	if len(pseudoOrder) > 0 {
		totals := map[string]float64{}
		for _, p := range stats.Pseudo(withoutTrash(item, opt.rules)) {
			totals[p.ID] = p.Value
		}
		skipped := map[string]bool{}
		for _, pc := range pseudoOrder {
			switch pc.value = totals[pc.id]; {
			case pc.value <= 0:
				// Not positive: no pseudo filter.
			case pc.tier >= WeakTier && !pc.key:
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

	var keys, strong, rest []*statCandidate
	for _, c := range cands {
		switch {
		case c.key:
			keys = append(keys, c)
		case c.required || (c.tier > 0 && c.tier <= StrongTier):
			strong = append(strong, c)
		default:
			rest = append(rest, c)
		}
	}
	// Fractured first, then best tier, then item order.
	sort.SliceStable(strong, func(i, j int) bool {
		a, b := strong[i], strong[j]
		if a.required != b.required {
			return a.required
		}
		return a.tier < b.tier
	})
	// Key mods are always required and do not count against the cap.
	and := append([]*statCandidate(nil), keys...)
	capped := 0
	for _, c := range strong {
		if capped < opt.maxAnd || (c.required && !opt.relaxed) {
			and = append(and, c)
			capped++
		} else {
			rest = append(rest, c)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].order < rest[j].order })
	if room := MaxStatFilters - len(and); len(rest) > room {
		rest = rest[:max(room, 0)]
	}
	need := max(countMin(len(rest))-opt.slack, 1)
	if need == len(rest) && !opt.relaxed {
		// All of them are needed anyway: plain "and" is the same query.
		and = append(and, rest...)
		rest = nil
	}

	var groups []StatGroup
	if len(and) > 0 {
		g := StatGroup{Type: "and"}
		for _, c := range and {
			g.Filters = append(g.Filters, c.filter(c.factor(opt.factor)))
			sum.Required = append(sum.Required, c.id)
		}
		groups = append(groups, g)
	}
	if len(rest) > 0 {
		g := StatGroup{Type: "count", Value: &StatValue{Min: F(float64(need))}}
		for _, c := range rest {
			g.Filters = append(g.Filters, c.filter(opt.factor))
			sum.Count = append(sum.Count, c.id)
		}
		sum.CountMin = need
		groups = append(groups, g)
	}
	return groups, unmatched, sum
}

// factor is the share of the rolled value c asks for: key mods always use the
// strict factor, also in the relaxed retry.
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
	case c.option != 0:
		f.Value = &StatValue{Option: c.option}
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
