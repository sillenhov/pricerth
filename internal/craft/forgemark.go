package craft

import (
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/gamedata"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// Replacement models one chosen ordinary affix, never simultaneous marks.
type Replacement struct {
	Target     string
	Net, Ahead float64
}

func (ad *advisor) forgemarks(a *Advice, ordinary []string) {
	p := ad.p
	// Eligibility is independent of the advisor's much narrower list of
	// modifiers cheap enough to give up without comparing the outcome.
	slot := markSlot(p)
	mats, _, ok := slotGrades(slot, p.ItemLevel)
	if !ok {
		return
	}
	for _, m := range mats {
		label := m.Name
		if m.Floor > 0 {
			label += " · modifier level " + strconv.Itoa(m.Floor) + "+"
		}
		f := ad.choice(a, true, label, "Choose one modifier to replace. The bench reveals a random permanent fracture.", m.Name)
		if f == nil {
			continue
		}
		f.Forgemark = true
		f.Details = []string{"Apply all intended marks before using the Reforging Bench. Each mark costs one material."}
		if m.Floor > 0 {
			f.Details = append(f.Details, "Minimum level of the new modifier\t"+strconv.Itoa(m.Floor))
		}
		if f.Known && ad.in.PriceBound == BoundNone && nowValued(a.Now) {
			f.Replacements = ad.replacements(a, m.Floor, f.Cost)
		}
		if len(f.Replacements) == 0 {
			f.Details = append(f.Details, "Current ordinary modifiers · check what you would lose")
			f.Details = append(f.Details, ordinary...)
		}
	}
}

// The engine knows the normal replacement pool after the exact affix
// has gone. Restrict its distribution to that removal, side and level
// floor and renormalise. There are no published bench-specific odds.
func (ad *advisor) replacements(a *Advice, floor int, cost float64) []Replacement {
	var pool []Outcome
	for _, row := range a.Steps {
		if row.Kind != KindChaos {
			continue
		}
		for _, s := range append([]*Step{row}, row.Variants...) {
			if s.Engine.Strength == "" && s.Engine.Omen == "" {
				pool = s.Outcomes
				break
			}
		}
	}
	if len(pool) == 0 {
		return nil
	}
	p := ad.p
	var comparisons []Replacement
	for _, m := range p.Mods {
		if m.Header == 0 || m.Type != parser.ModExplicit || (m.Affix != parser.AffixSuffix && m.Affix != parser.AffixPrefix) {
			continue
		}
		role := ad.in.Rules.Role(p.Class, m.Text)
		if role == modvalue.Key || role == modvalue.Valuable || trade.IsLocalDefenceText(m.Text) || trade.IsLocalDamageText(m.Text) {
			continue
		}
		// Keep the choice unambiguous. Omitting a line of a hybrid would
		// understate the value at stake.
		if slices.ContainsFunc(p.Mods, func(x parser.Mod) bool { return x.Header == m.Header && x.Text != m.Text }) {
			continue
		}
		var mass, total, ahead float64
		for _, o := range pool {
			if o.Removed != m.Text || o.Roll == nil || o.Roll.Side != string(m.Affix) || o.Roll.ItemLevel < floor || o.P <= 0 {
				continue
			}
			if o.Why != Valued || !nowValued(o.Value) {
				mass = 0
				break
			}
			mass += o.P
			total += o.P * o.Value.Divine
			if above(o.Value.Divine, a.Now.Divine+cost, a.Now.Divine) {
				ahead += o.P
			}
		}
		if mass > 0 && finite(mass) && finite(total) {
			comparisons = append(comparisons, Replacement{Target: m.Text, Net: total/mass - a.Now.Divine - cost, Ahead: ahead / mass})
		}
	}
	slices.SortStableFunc(comparisons, func(a, b Replacement) int {
		if a.Net > b.Net {
			return -1
		}
		if a.Net < b.Net {
			return 1
		}
		return 0
	})
	return comparisons[:min(len(comparisons), 3)]
}

func markSlot(p *parser.Item) string {
	if strings.HasPrefix(gamedata.ClassCategory(p.Class), "weapon.") {
		return "iron"
	}
	return slotClass(p.Class)
}
func upgradeMaterial(p *parser.Item) string {
	switch markSlot(p) {
	case "iron":
		return "Crimson Copper"
	case "gold":
		return "Crimson Silver"
	}
	return "Crimson Leather"
}
