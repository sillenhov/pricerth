package price

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// Recomputing a changed item's properties (spec 9.6): the properties an armour piece or a
// DPS-priced weapon would print after a craft changes its local lines, from the checked item's
// printed properties, quality and local lines. Every line of the item counts, whatever its
// domain; the local lines are those localDefenceLine / localDamageLine accept (trade's local
// stat texts and their "reduced" forms).
//
// Armour, per defence D: printed = (base + flat) × (1 + inc / 100) × (1 + q / 100).
// Weapon: physical = (base + flat) × (1 + inc / 100) × (1 + q / 100) (averages),
// each element and chaos = base + flat, attacks per second = base × (1 + inc / 100).

// The local lines: trade's localDefenceStat and localDamageStat (numbers with or without a
// sign), and their "reduced" forms (e.g. a hybrid's "15% reduced Attack Speed"), which change
// the printed property the same way with the sign turned. These patterns are the one locality
// test of the price package (localDefenceLine, localDamageLine).
var (
	flatDefenceRe = regexp.MustCompile(`^([+-]?\d+(?:\.\d+)?) to (Armour|Evasion Rating|maximum Energy Shield)(?: \(Local\))?$`)
	incDefenceRe  = regexp.MustCompile(`^([+-]?\d+(?:\.\d+)?)% (increased|reduced) (Armour|Evasion Rating|Energy Shield|Armour and Evasion|` +
		`Armour and Energy Shield|Evasion and Energy Shield|Armour, Evasion and Energy Shield)(?: \(Local\))?$`)
	addsDamageRe = regexp.MustCompile(`^Adds ([+-]?\d+(?:\.\d+)?) to ([+-]?\d+(?:\.\d+)?) (Physical|Fire|Cold|Lightning|Chaos) Damage(?: \(Local\))?$`)
	incPhysRe    = regexp.MustCompile(`^([+-]?\d+(?:\.\d+)?)% (increased|reduced) Physical Damage(?: \(Local\))?$`)
	incSpeedRe   = regexp.MustCompile(`^([+-]?\d+(?:\.\d+)?)% (increased|reduced) Attack Speed(?: \(Local\))?$`)
)

// defencesNamed are the defences a local defence line's words name.
var defencesNamed = map[string][]string{
	"Armour":                            {"Armour"},
	"Evasion Rating":                    {"Evasion Rating"},
	"Energy Shield":                     {"Energy Shield"},
	"maximum Energy Shield":             {"Energy Shield"},
	"Armour and Evasion":                {"Armour", "Evasion Rating"},
	"Armour and Energy Shield":          {"Armour", "Energy Shield"},
	"Evasion and Energy Shield":         {"Evasion Rating", "Energy Shield"},
	"Armour, Evasion and Energy Shield": {"Armour", "Evasion Rating", "Energy Shield"},
}

// damageTypes are the damage properties of a weapon besides physical, each
// printed as "<type> Damage"; Fire, Cold and Lightning may print together as
// "Elemental Damage" (their sum).
var damageTypes = []string{"Fire", "Cold", "Lightning", "Chaos"}

const (
	propPhysical  = "Physical Damage"
	propElemental = "Elemental Damage"
	propAPS       = "Attacks per Second"
)

// localSums are the sums of an item's local lines.
type localSums struct {
	flatDef, incDef map[string]float64 // per defence
	flatPhys        float64            // average of the added range
	incPhys         float64
	flat            map[string]float64 // per damage type (Fire, Cold, Lightning, Chaos): averages
	incSpeed        float64
}

// sumsOf adds up the local lines of mods (an armour's local defence lines,
// a weapon's local damage and attack-speed lines; the caller knows which
// kind the item is).
func sumsOf(mods []parser.Mod) localSums {
	s := localSums{flatDef: map[string]float64{}, incDef: map[string]float64{}, flat: map[string]float64{}}
	num := func(x string) float64 {
		v, _ := strconv.ParseFloat(x, 64)
		return v
	}
	signed := func(x, word string) float64 {
		if word == "reduced" {
			return -num(x)
		}
		return num(x)
	}
	for _, m := range mods {
		text := strings.TrimSpace(m.Text)
		if g := flatDefenceRe.FindStringSubmatch(text); g != nil {
			for _, d := range defencesNamed[g[2]] {
				s.flatDef[d] += num(g[1])
			}
		} else if g := incDefenceRe.FindStringSubmatch(text); g != nil {
			for _, d := range defencesNamed[g[3]] {
				s.incDef[d] += signed(g[1], g[2])
			}
		} else if g := addsDamageRe.FindStringSubmatch(text); g != nil {
			avg := (num(g[1]) + num(g[2])) / 2
			if g[3] == "Physical" {
				s.flatPhys += avg
			} else {
				s.flat[g[3]] += avg
			}
		} else if g := incPhysRe.FindStringSubmatch(text); g != nil {
			s.incPhys += signed(g[1], g[2])
		} else if g := incSpeedRe.FindStringSubmatch(text); g != nil {
			s.incSpeed += signed(g[1], g[2])
		}
	}
	return s
}

// propsKind is itemKind for a parser item: an armour piece, or a weapon
// priced by its DPS (by its printed properties).
func propsKind(it *parser.Item) (armour, weapon bool) {
	if it == nil {
		return false, false
	}
	s := &ItemSummary{}
	for name, v := range it.Properties {
		s.Props = append(s.Props, ItemProp{name, v})
	}
	sortProps(s.Props)
	s.Props = withDPS(s.Props)
	return itemKind(s, it.Class)
}

// itemBases are the base values backed out of an item's printed properties:
// per printed defence of an armour piece; a weapon's physical average,
// elemental and chaos averages and attacks per second.
type itemBases struct {
	Armour, Weapon bool
	Def            map[string]float64 // armour: per defence the item prints
	Phys           float64            // weapon: physical average (0 when it prints none)
	// Ele is the sum of the elemental averages when the item prints
	// "Elemental Damage"; else Elem holds each element's (and chaos's).
	Ele    float64
	EleSum bool
	Elem   map[string]float64
	APS    float64
}

// baseSlack is how far below 0 a backed-out base may come out (rounding of
// the printed values) before the lines do not explain the property.
const baseSlack = 0.5

// backOut backs the base values out of it; false when it is neither armour
// nor a DPS-priced weapon, or its lines do not explain a printed property
// (a base below −0.5).
func backOut(it *parser.Item) (itemBases, bool) {
	armour, weapon := propsKind(it)
	b := itemBases{Armour: armour, Weapon: weapon}
	q := 1 + float64(max(it.Quality, 0))/100
	s := sumsOf(it.Mods)
	switch {
	case armour:
		b.Def = map[string]float64{}
		for _, d := range defenceProps {
			printed := it.Properties[d]
			base := printed/((1+s.incDef[d]/100)*q) - s.flatDef[d]
			if base < -baseSlack {
				return b, false
			}
			if printed > 0 {
				// The printed total is rounded. Recover the whole base when it
				// reproduces that total, so a later quality or rune change does
				// not multiply the rounding error too.
				whole := math.Round(base)
				if math.Round((whole+s.flatDef[d])*(1+s.incDef[d]/100)*q) == printed {
					base = whole
				}
				b.Def[d] = base
			}
		}
	case weapon:
		b.Phys = it.Properties[propPhysical]/((1+s.incPhys/100)*q) - s.flatPhys
		if b.Phys < -baseSlack {
			return b, false
		}
		b.Elem = map[string]float64{}
		if sum, ok := it.Properties[propElemental]; ok {
			b.EleSum = true
			b.Ele = sum - s.flat["Fire"] - s.flat["Cold"] - s.flat["Lightning"]
			if b.Ele < -baseSlack {
				return b, false
			}
		}
		for _, x := range damageTypes {
			if b.EleSum && x != "Chaos" {
				continue
			}
			base := it.Properties[x+" Damage"] - s.flat[x]
			if base < -baseSlack {
				return b, false
			}
			b.Elem[x] = base
		}
		b.APS = it.Properties[propAPS] / (1 + s.incSpeed/100)
	default:
		return b, false
	}
	return b, true
}

// recomputeProps is the properties changed (a changed version of it) would
// print: the printed properties of it with the defences, or the damage and
// attacks per second, rebuilt from its base values and the local lines of
// changed at the quality of changed. Defences are whole numbers, attacks per
// second has two decimals. A defence it does not print is created only by a
// flat line; a property that comes to nothing is left out. False when the
// base values of it cannot be backed out (backOut).
func recomputeProps(it, changed *parser.Item) (map[string]float64, bool) {
	if it == nil || changed == nil {
		return nil, false
	}
	b, ok := backOut(it)
	if !ok {
		return nil, false
	}
	props := make(map[string]float64, len(it.Properties))
	for name, v := range it.Properties {
		props[name] = v
	}
	c := sumsOf(changed.Mods)
	q := 1 + float64(max(changed.Quality, 0))/100
	set := func(name string, v, least float64) {
		if v < least {
			delete(props, name)
			return
		}
		props[name] = v
	}
	if b.Armour {
		for _, d := range defenceProps {
			base, printed := b.Def[d]
			if !printed && c.flatDef[d] <= 0 {
				delete(props, d) // not created by an increase
				continue
			}
			set(d, math.Round((base+c.flatDef[d])*(1+c.incDef[d]/100)*q), 0.5)
		}
		return props, true
	}
	if _, printed := it.Properties[propPhysical]; printed || c.flatPhys > 0 {
		set(propPhysical, (b.Phys+c.flatPhys)*(1+c.incPhys/100)*q, 0.25)
	}
	if b.EleSum {
		set(propElemental, b.Ele+c.flat["Fire"]+c.flat["Cold"]+c.flat["Lightning"], 0.25)
	}
	for x, base := range b.Elem {
		set(x+" Damage", base+c.flat[x], 0.25)
	}
	if b.APS > 0 {
		props[propAPS] = math.Round(b.APS*(1+c.incSpeed/100)*100) / 100
	}
	return props, true
}

// localDefenceLine reports whether text is a local defence line of an armour piece: flat Armour,
// Evasion Rating or maximum Energy Shield, or a % increased or reduced defence or defence
// hybrid. With localDamageLine it is the one locality test of unpriced, markLines, profileOf and
// Replaceable, and sumsOf reads every line it accepts (TestLocalLineTest): it is
// trade.IsLocalDefenceText, which knows the "reduced" forms the matcher reads as the same
// (local) stat with the value negated. Such a line is part of the property it changes and never
// a value key of its own.
func localDefenceLine(text string) bool { return trade.IsLocalDefenceText(text) }

// localDamageLine reports whether text is a local damage or attack-speed
// line of a weapon: added damage, % increased or reduced physical damage,
// % increased or reduced attack speed (trade.IsLocalDamageText; see
// localDefenceLine).
func localDamageLine(text string) bool { return trade.IsLocalDamageText(text) }

// isLocalLine is the locality test for a line of an armour piece or of a
// weapon priced by its DPS (itemKind; the caller knows which).
func isLocalLine(text string, armour, weapon bool) bool {
	return armour && localDefenceLine(text) || weapon && localDamageLine(text)
}
