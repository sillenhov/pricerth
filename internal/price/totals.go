package price

import (
	"slices"
	"strings"

	"pricerth/internal/itemstats"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// ItemTotals keeps actual equipment properties separate from contributions to
// character totals. Keys beginning with pseudo. can also identify search filters.
type ItemTotals map[string]float64

func Totals(s *ItemSummary, normalized bool) ItemTotals {
	t := ItemTotals{}
	if s == nil {
		return t
	}
	ps := s.Printed
	if normalized || len(ps) == 0 {
		ps = s.Props
	}
	for _, p := range ps {
		t[p.Name] = p.Value
	}
	armour, _ := itemKind(s, s.Class)
	var lines []string
	for _, m := range s.Mods {
		for _, l := range strings.Split(m.Text, "\n") {
			lines = append(lines, l)
			for _, part := range stats.PseudoContributions(l, armour) {
				t[part.ID] += part.Value
			}
		}
	}
	gear := itemstats.ReadGear("", lines, nil)
	for _, key := range []string{"Fire Resistance", "Cold Resistance", "Lightning Resistance", "Life", "Mana", "Spirit"} {
		if _, printed := t[key]; !printed {
			t[key] = gear.Stats[key]
		}
	}
	if s.Corrupted || s.Fixed {
		t["Open prefixes"], t["Open suffixes"] = 0, 0
	} else if s.SlotsKnown && !s.Uncertain {
		t["Open prefixes"] = float64(s.OpenPrefixes)
		t["Open suffixes"] = float64(s.OpenSuffixes)
	}
	if trade.ClassMaxSockets(s.Class) > 0 || s.Sockets > 0 {
		t["Sockets"] = float64(s.Sockets)
		if (s.SocketContentsKnown || s.Sockets == 0) && s.OccupiedSockets >= 0 && s.OccupiedSockets <= s.Sockets {
			t["Empty sockets"] = float64(s.Sockets - s.OccupiedSockets)
		}
	}
	t["Quality"] = float64(s.Quality)
	if s.GemLevel > 0 {
		t["Gem level"] = float64(s.GemLevel)
	}
	if s.WaystoneTier > 0 {
		t["Waystone tier"] = float64(s.WaystoneTier)
	}
	if s.Uses > 0 {
		t["Uses remaining"] = float64(s.Uses)
	}
	return t
}

func (s *ItemSummary) CanNormalize() bool {
	return s != nil && len(s.Printed) > 0 && !slices.Equal(s.Printed, s.Props)
}

const pseudo = "pseudo.pseudo_"

type TotalStat struct {
	ID, Label string
	Percent   bool
}

var TotalStats = []TotalStat{
	{"Gem level", "Gem level", false}, {"Waystone tier", "Waystone tier", false}, {"Uses remaining", "Uses remaining", false},
	{PropTotalDPS, PropTotalDPS, false}, {PropPhysicalDPS, PropPhysicalDPS, false}, {PropElementalDPS, PropElementalDPS, false},
	{"Energy Shield", "Energy Shield", false}, {"Evasion Rating", "Evasion", false}, {"Armour", "Armour", false},
	{"Block Chance", "Block chance", true}, {"Block chance", "Block chance", true},
	{pseudo + "increased_movement_speed", "Movement speed", true}, {"Spirit", "Spirit", false},
	{"Life", "Maximum life", false}, {pseudo + "total_life", "Life incl. strength", false},
	{"Mana", "Maximum mana", false}, {pseudo + "total_mana", "Mana incl. intelligence", false},
	{pseudo + "total_elemental_resistance", "Elemental resistance", true},
	{"Fire Resistance", "Fire resistance", true}, {"Cold Resistance", "Cold resistance", true}, {"Lightning Resistance", "Lightning resistance", true},
	{pseudo + "total_chaos_resistance", "Chaos resistance", true},
	{pseudo + "total_strength", "Strength", false}, {pseudo + "total_dexterity", "Dexterity", false}, {pseudo + "total_intelligence", "Intelligence", false},
	{pseudo + "total_energy_shield", "Global energy shield", false}, {pseudo + "increased_energy_shield", "Increased energy shield", true},
	{"Open prefixes", "Open prefixes", false}, {"Open suffixes", "Open suffixes", false}, {"Quality", "Quality", true}, {"Sockets", "Sockets", false}, {"Empty sockets", "Empty sockets", false},
}
