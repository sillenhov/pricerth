package stats

import (
	"strconv"

	"pricerth/internal/parser"
)

// pseudoStat is a trade-site pseudo stat that totals several mods.
type pseudoStat struct {
	id, text string
	// parts maps a mod skeleton (see skeleton) to how many times its value
	// counts toward the total. A mod with such a skeleton "feeds" the stat.
	parts map[string]float64
	// globalOnly leaves out mods that are local on armour, where the same
	// text adds to the item's own defences instead.
	globalOnly bool
	// plus adds factor × the (parts) total of another pseudo stat: life
	// counts Strength twice, mana Intelligence twice. Such terms never make
	// the stat exist by themselves.
	plus []pseudoTerm
}

type pseudoTerm struct {
	from   string // id of another pseudo stat in the table
	factor float64
}

const (
	pseudoStrength = "pseudo.pseudo_total_strength"
	pseudoDex      = "pseudo.pseudo_total_dexterity"
	pseudoInt      = "pseudo.pseudo_total_intelligence"
)

// pseudoStats are the totals Pseudo computes, in result order. The ids and
// texts are checked against the stats snapshot by TestPseudoIDsInSnapshot.
var pseudoStats = []pseudoStat{
	{
		id:   "pseudo.pseudo_total_elemental_resistance",
		text: "+#% total Elemental Resistance",
		parts: map[string]float64{
			"#% to fire resistance":                 1,
			"#% to cold resistance":                 1,
			"#% to lightning resistance":            1,
			"#% to all elemental resistances":       3,
			"#% to fire and cold resistances":       2,
			"#% to fire and lightning resistances":  2,
			"#% to cold and lightning resistances":  2,
			"#% to fire and chaos resistances":      1,
			"#% to cold and chaos resistances":      1,
			"#% to lightning and chaos resistances": 1,
		},
	},
	{
		id:   "pseudo.pseudo_total_chaos_resistance",
		text: "+#% total to Chaos Resistance",
		parts: map[string]float64{
			"#% to chaos resistance":                1,
			"#% to fire and chaos resistances":      1,
			"#% to cold and chaos resistances":      1,
			"#% to lightning and chaos resistances": 1,
		},
	},
	{
		id:   pseudoStrength,
		text: "+# total to Strength",
		parts: map[string]float64{
			"# to strength":                  1,
			"# to strength and dexterity":    1,
			"# to strength and intelligence": 1,
			"# to all attributes":            1,
		},
	},
	{
		id:   pseudoDex,
		text: "+# total to Dexterity",
		parts: map[string]float64{
			"# to dexterity":                  1,
			"# to strength and dexterity":     1,
			"# to dexterity and intelligence": 1,
			"# to all attributes":             1,
		},
	},
	{
		id:   pseudoInt,
		text: "+# total to Intelligence",
		parts: map[string]float64{
			"# to intelligence":               1,
			"# to strength and intelligence":  1,
			"# to dexterity and intelligence": 1,
			"# to all attributes":             1,
		},
	},
	{
		id:    "pseudo.pseudo_total_life",
		text:  "+# total maximum Life",
		parts: map[string]float64{"# to maximum life": 1},
		plus:  []pseudoTerm{{pseudoStrength, 2}},
	},
	{
		id:    "pseudo.pseudo_total_mana",
		text:  "+# total maximum Mana",
		parts: map[string]float64{"# to maximum mana": 1},
		plus:  []pseudoTerm{{pseudoInt, 2}},
	},
	{
		id:         "pseudo.pseudo_total_energy_shield",
		text:       "+# total maximum Energy Shield",
		parts:      map[string]float64{"# to maximum energy shield": 1},
		globalOnly: true,
	},
	{
		id:         "pseudo.pseudo_increased_energy_shield",
		text:       "#% total increased maximum Energy Shield",
		parts:      map[string]float64{"#% increased maximum energy shield": 1},
		globalOnly: true,
	},
	{
		id:    "pseudo.pseudo_increased_movement_speed",
		text:  "#% increased Movement Speed",
		parts: map[string]float64{"#% increased movement speed": 1},
	},
}

// applies reports whether p can be a total on items of class.
func (p *pseudoStat) applies(armour bool) bool { return !(p.globalOnly && armour) }

// partValue is mod text's contribution to p: its weight × value, and whether
// the mod feeds p at all.
func (p *pseudoStat) partValue(text string) (float64, bool) {
	key, nums := skeleton(text, false)
	weight, ok := p.parts[key]
	if !ok || len(nums) != 1 {
		return 0, false
	}
	v, err := strconv.ParseFloat(nums[0], 64)
	if err != nil {
		return 0, false
	}
	return weight * v, true
}

// PseudoParts lists the pseudo stat ids (in table order) that mod m feeds on
// an item of class, whatever its sign: the totals Pseudo reports replace
// these mods' own stats in a search. Global-only stats (maximum Energy
// Shield) are left out on armour, where the text is a local defence.
func PseudoParts(class string, m parser.Mod) []string {
	armour := contextOf(class) == "armour"
	var out []string
	for i := range pseudoStats {
		p := &pseudoStats[i]
		if _, ok := p.partValue(m.Text); ok && p.applies(armour) {
			out = append(out, p.id)
		}
	}
	return out
}

// PseudoPart is what one mod adds to a pseudo total: Direct when the mod is
// one of the total's parts, false when it counts through another total (the
// life a Strength mod adds).
type PseudoPart struct {
	ID     string
	Value  float64
	Direct bool
	Text   string // the total's trade text, e.g. "+#% total Elemental Resistance"
}

// PseudoContributions lists what the mod text adds to each pseudo total (the
// table Pseudo totals by), the direct parts first in table order, then the
// totals that count others (life: twice the Strength, mana: twice the
// Intelligence). With armour, the global-only totals (maximum Energy Shield)
// are left out. nil when the mod feeds no total.
func PseudoContributions(text string, armour bool) []PseudoPart {
	var out []PseudoPart
	direct := map[string]float64{}
	for i := range pseudoStats {
		p := &pseudoStats[i]
		if v, ok := p.partValue(text); ok && p.applies(armour) {
			out = append(out, PseudoPart{ID: p.id, Value: v, Direct: true, Text: p.text})
			direct[p.id] = v
		}
	}
	for i := range pseudoStats {
		p := &pseudoStats[i]
		if _, fed := direct[p.id]; fed || !p.applies(armour) {
			continue
		}
		total, via := 0.0, false
		for _, t := range p.plus {
			if v, ok := direct[t.from]; ok {
				total, via = total+t.factor*v, true
			}
		}
		if via {
			out = append(out, PseudoPart{ID: p.id, Value: total, Text: p.text})
		}
	}
	return out
}

// directTotal sums the parts of p over the item's mods (every type).
func directTotal(p *pseudoStat, item *parser.Item) (total float64, fed bool) {
	for _, m := range item.Mods {
		if v, ok := p.partValue(m.Text); ok {
			total += v
			fed = true
		}
	}
	return total, fed
}

// Pseudo totals an item's mods into trade-site pseudo stats (see pseudoStats):
// resistance, attribute, life, mana, energy shield and movement speed totals.
// Mods of every type count; life and mana add twice the Strength and
// Intelligence totals, as the trade site's totals do. A stat is reported only
// when at least one mod feeds it directly and its total is positive.
func Pseudo(item *parser.Item) []Match {
	if item == nil {
		return nil
	}
	armour := contextOf(item.Class) == "armour"
	direct := map[string]float64{}
	var out []Match
	for i := range pseudoStats {
		p := &pseudoStats[i]
		if !p.applies(armour) {
			continue
		}
		total, fed := directTotal(p, item)
		direct[p.id] = total
		if !fed {
			continue
		}
		for _, t := range p.plus {
			total += t.factor * direct[t.from]
		}
		if total > 0 {
			out = append(out, Match{ID: p.id, Category: "pseudo", Text: p.text, Value: total, Values: []float64{total}})
		}
	}
	return out
}
