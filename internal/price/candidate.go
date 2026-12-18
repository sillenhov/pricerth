package price

import (
	"pricerth/internal/parser"
	"pricerth/internal/trade"
	"strconv"
	"strings"
)

// CraftCopy is absent for merged rolls and uncertain
// identities. The engine independently validates every starting affix.
func (s *ItemSummary) CraftCopy() *parser.Item {
	if s == nil {
		return nil
	}
	return s.craftCopy
}
func listingCraftCopy(d trade.ItemDetails, s *ItemSummary, class string) *parser.Item {
	if s.Uncertain || class == "" || d.ItemLevel <= 0 || s.BaseType == "" || s.Corrupted || d.Mirrored || d.Duplicated || d.Sanctified || d.Unmodifiable || d.Unidentified {
		return nil
	}
	it := &parser.Item{Class: class, Rarity: parser.Rarity(d.Rarity), Name: s.Name, BaseType: s.BaseType, Quality: s.Quality, ItemLevel: d.ItemLevel, Advanced: true, RuneSockets: s.Sockets}
	if s.SocketContentsKnown {
		it.EmptyRuneSockets = s.Sockets - s.OccupiedSockets
	}
	it.Properties = map[string]float64{}
	for _, p := range s.Printed {
		switch p.Name {
		case PropTotalDPS, PropPhysicalDPS, PropElementalDPS:
		default:
			it.Properties[p.Name] = p.Value
		}
	}
	switch it.Rarity {
	case parser.RarityNormal, parser.RarityRare, parser.RarityMagic:
	default:
		return nil
	}
	for key, list := range d.Mods {
		if len(list) > 0 && !strings.Contains(" implicitMods explicitMods fracturedMods desecratedMods craftedMods runeMods enchantMods skillMods ", " "+key+" ") {
			return nil
		}
	}
	headers := map[trade.ModAffix]int{}
	prefix, suffix := "", ""
	for _, domain := range []string{"implicit", "explicit", "fractured", "desecrated", "crafted", "rune", "enchant", "skill"} {
		for _, em := range d.Mods[domain+"Mods"] {
			text := stripMarkup(em.Description)
			if text == "" {
				return nil
			}
			m := parser.Mod{Type: parser.ModType(domain), Text: text, Values: numbersIn(text), ItemClass: class}
			if explicitGroup(domain) {
				if len(em.Affixes) != 1 {
					return nil
				}
				a := em.Affixes[0]
				if len(a.Tier) < 2 || a.Name == "" {
					return nil
				}
				tier, err := strconv.Atoi(a.Tier[1:])
				if err != nil || tier < 1 {
					return nil
				}
				m.Name, m.Tier = a.Name, tier
				switch a.Tier[0] {
				case 'P':
					m.Affix = parser.AffixPrefix
					prefix = a.Name + " "
				case 'S':
					m.Affix = parser.AffixSuffix
					suffix = " " + a.Name
				default:
					return nil
				}
				if headers[a] == 0 {
					headers[a] = len(headers) + 1
				}
				m.Header = headers[a]
				if m.Type == parser.ModFractured {
					it.FracturedItem = true
				}
			}
			it.Mods = append(it.Mods, m)
		}
	}
	if (it.Rarity == parser.RarityNormal) != (len(headers) == 0) {
		return nil
	}
	if it.Rarity == parser.RarityMagic {
		it.BaseType = prefix + it.BaseType + suffix
	}
	return it
}

// PreparationCopy retains the displayed totals of merged rolls. Their
// individual affix values cannot be reconstructed, so this copy is only
// suitable for operations that leave every existing modifier untouched.
func (s *ItemSummary) PreparationCopy() *parser.Item {
	if s == nil || s.Rarity != "Rare" || s.BaseType == "" || s.ItemLevel <= 0 || len(s.Printed) == 0 {
		return nil
	}
	c := Capacity(s)
	if !c.Known || c.Blocked != "" || c.QualityMaterial == "" || c.Used == 0 || !c.EmptyKnown {
		return nil
	}
	// With merged rolls, only retain a socketed start when we can account
	// for its existing local bonus and have a confirmed free socket.
	allowRune := s.OccupiedSockets == 1 && c.EmptySockets > 0 && c.QualityMaterial == "Armourer's Scrap"
	if s.OccupiedSockets != 0 {
		lines := runeLines(s)
		if !allowRune || len(lines) != 1 || lines[0] != "18% increased armour, evasion and energy shield" {
			return nil
		}
	}
	it := &parser.Item{Class: s.Class, Rarity: parser.RarityRare, Name: s.Name, BaseType: s.BaseType, ItemLevel: s.ItemLevel, Quality: s.Quality, RuneSockets: s.Sockets, EmptyRuneSockets: c.EmptySockets, Properties: map[string]float64{}}
	for _, prop := range s.Printed {
		it.Properties[prop.Name] = prop.Value
	}
	for _, m := range s.Mods {
		if m.Text == "" || !(allowRune && m.Domain == "rune" || strings.Contains(" implicit explicit fractured desecrated crafted enchant skill ", " "+m.Domain+" ")) {
			return nil
		}
		it.Mods = append(it.Mods, parser.Mod{Type: parser.ModType(m.Domain), Text: m.Text, Values: numbersIn(m.Text), ItemClass: s.Class})
	}
	return it
}
