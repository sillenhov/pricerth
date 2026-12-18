package craft

import (
	"fmt"
	"slices"
	"strings"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// Capacity reports only the modifier families immediately available on this
// item. The target picker also contains families requiring a removal first.
func (p *TargetPlanner) Capacity() price.CraftCapacity {
	c := price.Capacity(price.CandidateSummary(p.in.Item, price.Deps{}))
	if c.Blocked != "" || !p.it.LimitsCertain {
		return c
	}
	c.Known, c.Verified = true, true
	if n := p.in.Item.EmptyRuneSockets; n > 0 && n <= p.in.Item.RuneSockets {
		c.EmptyKnown = true
		c.EmptySockets = n
	}
	c.Prefixes, c.Suffixes = p.Limits()
	if p.in.Item.Rarity == parser.RarityMagic {
		c.Prefixes, c.Suffixes = 1, 1
	}
	for _, m := range p.it.Mods {
		if m.Side == "prefix" {
			c.Prefixes--
		} else {
			c.Suffixes--
		}
		c.Groups = append(c.Groups, m.Groups...)
		if m.Fractured {
			c.Fractures = append(c.Fractures, m.Text)
		}
	}
	c.Families = map[string][]int{}
	for _, a := range p.choices {
		if a.assumed || a.step.Omen != "" || a.step.Currency != "exalt" && a.step.Currency != "augment" && a.step.Currency != "transmute" {
			continue
		}
		for _, o := range a.outcomes {
			m := o.Added
			if m == nil || o.P <= 0 {
				continue
			}
			k := targetID(m.Side, m.Text)
			if !slices.Contains(c.Families[k], m.Tier) {
				c.Families[k] = append(c.Families[k], m.Tier)
			}
		}
	}
	for _, tiers := range c.Families {
		slices.Sort(tiers)
	}
	return c
}

var ironRunes = []struct {
	name         string
	level, value int
}{{"Lesser Iron Rune", 1, 14}, {"Iron Rune", 15, 16}, {"Greater Iron Rune", 30, 18}, {"Perfect Iron Rune", 50, 20}}

// IronRunes lists the material names accepted by local preparation previews.
func IronRunes() []string {
	names := make([]string, len(ironRunes))
	for i, r := range ironRunes {
		names[i] = r.name
	}
	return names
}

type Preparation struct {
	Action, Material string
	Count            int
	Item             *parser.Item
	// Quality uses the maximum number of materials, one per point.
	UpperBound bool
}

// Preparations changes only a copy. Existing augments are never replaced.
// Socket information on an incomplete clipboard copy stays unknown.
func Preparations(it *parser.Item, c price.CraftCapacity) []Preparation {
	if it == nil || c.Blocked != "" || it.ItemLevel <= 0 || it.Rarity != parser.RarityRare && it.Rarity != parser.RarityMagic && it.Rarity != parser.RarityNormal {
		return nil
	}
	var out []Preparation
	copyItem := func() *parser.Item { x := *it; x.Note = nil; x.Raw = ""; x.Mods = slices.Clone(it.Mods); return &x }
	if c.QualityRoom > 0 && c.QualityMaterial != "" && it.Quality >= 0 {
		q := copyItem()
		q.Quality = 20
		if props, ok := price.ProjectProperties(it, q); ok {
			q.Properties = props
			out = append(out, Preparation{"Raise quality to 20%", c.QualityMaterial, c.QualityRoom, q, true})
		}
	}
	if c.SocketRoom > 0 {
		q := copyItem()
		q.RuneSockets++
		q.EmptyRuneSockets++
		out = append(out, Preparation{"Add a socket", "Artificer's Orb", 1, q, false})
	}
	if c.EmptySockets > 0 && c.EmptyKnown && c.QualityMaterial != "" {
		for _, r := range ironRunes {
			if it.ItemLevel < r.level {
				continue
			}
			q := copyItem()
			effect := "Armour, Evasion and Energy Shield"
			if strings.Contains(c.QualityMaterial, "Whetstone") {
				effect = "Physical Damage"
			}
			text := fmt.Sprintf("%d%% increased %s", r.value, effect)
			q.EmptyRuneSockets = max(0, q.EmptyRuneSockets-1)
			q.Mods = append(q.Mods, parser.Mod{Type: parser.ModRune, Text: text, ItemClass: q.Class, Values: []float64{float64(r.value)}})
			if props, ok := price.ProjectProperties(it, q); ok {
				q.Properties = props
				out = append(out, Preparation{"Socket " + r.name, r.name, 1, q, false})
			}
		}
	}
	return out
}
