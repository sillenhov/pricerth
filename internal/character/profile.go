// Package character compares equipment contributions to user goals.
// Build summary totals are kept separately because they include passive
// skills, conversions, buffs and caps the item text does not describe.
package character

import (
	"fmt"
	"maps"
	"pricerth/internal/parser"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var Stats = []string{"Fire Resistance", "Cold Resistance", "Lightning Resistance", "Chaos Resistance", "Life", "Mana", "Strength", "Dexterity", "Intelligence", "Energy Shield", "Evasion Rating", "Armour", "Movement Speed", "Spirit"}

type Values map[string]float64
type Gear struct {
	Name  string
	Stats Values
}
type Profile struct {
	Label        string
	Items        map[string]Gear
	Goals, Build Values
}

func Empty() Profile { return Profile{Items: map[string]Gear{}, Goals: Values{}, Build: Values{}} }
func (p Profile) Clone() Profile {
	p.Goals, p.Build, p.Items = maps.Clone(p.Goals), maps.Clone(p.Build), maps.Clone(p.Items)
	return p
}
func (p Profile) Totals() Values {
	v := Values{}
	for _, g := range p.Items {
		for k, x := range g.Stats {
			v[k] += x
		}
	}
	return v
}
func (p Profile) Swap(slot string, g Gear) Profile { q := p.Clone(); q.Items[slot] = g; return q }
func (p Profile) Score() float64 {
	v := p.Totals()
	sum := 0.
	for _, k := range Stats {
		if n := p.Goals[k]; n > 0 {
			sum += min(1, v[k]/n)
		}
	}
	return sum
}
func Slots(class string) []string {
	switch class {
	case "Rings":
		return []string{"Ring 1", "Ring 2"}
	case "Body Armours":
		return []string{"Body Armour"}
	case "Helmets":
		return []string{"Helmet"}
	case "Boots", "Gloves":
		return []string{class}
	case "Belts":
		return []string{"Belt"}
	case "Amulets":
		return []string{"Amulet"}
	case "Shields", "Quivers", "Foci", "Bucklers":
		return []string{"Weapon 2"}
	case "Wands", "Sceptres", "Bows", "Crossbows", "Staves", "Quarterstaves", "One Hand Maces", "Two Hand Maces", "Spears", "Daggers", "Claws", "One Hand Swords", "Two Hand Swords", "Flails":
		return []string{"Weapon 1"}
	}
	return nil
}
func ValidSlot(slot string) bool {
	return slices.Contains([]string{"Helmet", "Body Armour", "Gloves", "Boots", "Ring 1", "Ring 2", "Ring 3", "Amulet", "Belt", "Weapon 1", "Weapon 2"}, slot)
}

var direct = regexp.MustCompile(`^([+-]?[0-9]+(?:\.[0-9]+)?)%? (?:to |increased )(.+)$`)
var property = regexp.MustCompile(`^(Energy Shield|Evasion Rating|Armour): ([0-9]+)$`)

// Only unconditional supported lines are additive. A local defence roll
// is already part of the displayed total on the item.
func ReadGear(name string, lines []string, properties map[string]float64) Gear {
	g := Gear{Name: name, Stats: Values{}}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if m := property.FindStringSubmatch(line); m != nil {
			g.Stats[m[1]], _ = strconv.ParseFloat(m[2], 64)
			continue
		}
		m := direct.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			continue
		}
		add := func(keys ...string) {
			for _, key := range keys {
				g.Stats[key] += v
			}
		}
		what := m[2]
		switch {
		case strings.HasSuffix(what, "Resistance") || strings.HasSuffix(what, "Resistances"):
			if !strings.Contains(line, "% to ") {
				continue
			}
			what = strings.TrimSuffix(strings.TrimSuffix(what, "s"), " Resistance")
			if what == "all Elemental" {
				what = "Fire and Cold and Lightning"
			}
			for _, word := range strings.Split(what, " and ") {
				key := word + " Resistance"
				if slices.Contains(Stats, key) {
					add(key)
				}
			}
		case what == "Movement Speed" && strings.Contains(line, "% increased "):
			add(what)
		case strings.Contains(line, "%") || !strings.Contains(line, " to "):
			continue
		case what == "maximum Life" || what == "maximum Mana":
			add(strings.TrimPrefix(what, "maximum "))
		case what == "all Attributes":
			add("Strength", "Dexterity", "Intelligence")
		case what == "Intelligence" || what == "Strength" || what == "Dexterity" || what == "Spirit":
			add(what)
		}
	}
	for _, k := range []string{"Energy Shield", "Evasion Rating", "Armour"} {
		if n := properties[k]; n > 0 {
			g.Stats[k] = n
		}
	}
	return g
}
func Equipped(it *parser.Item) Gear {
	var lines []string
	for _, m := range it.Mods {
		lines = append(lines, strings.Split(m.Text, "\n")...)
	}
	return ReadGear(it.DisplayName(), lines, it.Properties)
}
func (p Profile) Validate() error {
	if p.Items == nil || p.Goals == nil || len(p.Items) > 12 {
		return fmt.Errorf("incomplete equipment profile")
	}
	for k := range p.Items {
		if !ValidSlot(k) {
			return fmt.Errorf("unsupported equipment slot")
		}
	}
	for k, n := range p.Goals {
		if !slices.Contains(Stats, k) || n <= 0 || n > 1e7 {
			return fmt.Errorf("invalid equipment target")
		}
	}
	return nil
}
