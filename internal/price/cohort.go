package price

import (
	"cmp"
	"fmt"
	"pricerth/internal/modvalue"
	"slices"
	"strings"
)

// Cohort is a second estimate using independent, similar-strength offers
// that also preserve the item's defining combination. All prices are asks.
type Cohort struct {
	Signature, Warning                      string
	Features                                []string
	Sellers, Missing, Unusual, AtLeast      int
	Low, Median, High, Cheapest, UpgradeLow float64
	Upgrades                                int
}

type trait struct {
	key, label     string
	amount, weight float64
}

func features(s *ItemSummary, class string) []trait {
	var traits []trait
	if s == nil {
		return nil
	}
	profile := profileOf(s, class)
	for k, x := range profile {
		if k == socketsKey || k == openSlotsKey || x.Amount <= 0 || x.Units <= 0 || x.Role == modvalue.Minor {
			continue
		}
		score := x.Units
		if k == dpsKey || strings.HasPrefix(k, "def:") {
			score += 20
		}
		label := gapName(k, x.Label)
		if label == "" {
			continue
		}
		traits = append(traits, trait{k, label, x.Amount, score})
	}
	slices.SortFunc(traits, func(a, b trait) int {
		if a.weight == b.weight {
			return cmp.Compare(a.key, b.key)
		}
		return cmp.Compare(b.weight, a.weight)
	})
	if len(traits) > 2 {
		// Keep a third top-tier roll where the two main traits would hide it.
		extra := slices.IndexFunc(traits[2:], func(t trait) bool {
			return slices.ContainsFunc(s.Mods, func(m ItemMod) bool {
				return (m.Tier == "P1" || m.Tier == "S1" || m.Tier == "T1") && m.StatID != "" && (statKey(m.StatID) == t.key || m.Text == profile[t.key].Label)
			})
		})
		if extra >= 0 {
			traits[2] = traits[2+extra]
			traits = traits[:3]
		} else {
			traits = traits[:2]
		}
	}
	if s.Uses > 0 {
		traits = append(traits, trait{"uses", "Uses", float64(s.Uses), 1})
	}
	if d := propOf(s, PropTotalDPS); d > 0 {
		for _, kind := range []string{PropPhysicalDPS, PropElementalDPS} {
			if x := propOf(s, kind); x >= d*.65 {
				traits = append(traits, trait{"prop:" + kind, kind, x, 1})
			}
		}
	}
	return traits
}

func (r *Result) Cohort() Cohort {
	var c Cohort
	if r == nil || r.Item == nil || r.Mine == nil {
		return c
	}
	m := r.Mine
	traits := features(m, r.Item.Class)
	var names []string
	for _, t := range traits {
		c.Features = append(c.Features, fmt.Sprintf("%s · %.5g", t.label, t.amount))
		names = append(names, t.label)
	}
	if len(traits) == 0 {
		return c
	}
	slices.Sort(names)
	c.Signature = strings.Join(names, " + ")
	var asks, upgrades []float64
	for _, l := range r.independentPeers(false) {
		p := listingProfile(m, l.Item, r.Item.Class)
		match, higher, atLeast := true, false, true
		for _, t := range traits {
			x := p[t.key].Amount
			if t.key == "uses" {
				x = float64(l.Item.Uses)
			}
			if k, ok := strings.CutPrefix(t.key, "prop:"); ok {
				x = propOf(l.Item, k)
			}
			minRatio := .90
			if t.key == dpsKey {
				minRatio = .96
			}
			if t.key == "uses" {
				if x != t.amount {
					match = false
				}
				minRatio = 1
			}
			if x < t.amount*minRatio {
				match = false
			}
			if x < t.amount {
				atLeast = false
			}
			if x > t.amount*1.10 {
				higher = true
			}
		}
		if !match {
			if h, ok := r.Rates.ToDivine(r.Headline); ok && h > l.Divine {
				c.Missing++
			}
			continue
		}
		if atLeast {
			c.AtLeast++
		}
		if higher && l.Cmp.Deficit <= .15 {
			upgrades = append(upgrades, l.Divine)
			continue
		}
		if higher || l.Cmp.Deficit+l.Cmp.Surplus > LikeDistance+unitEpsilon {
			continue
		}
		asks = append(asks, l.Divine)
	}
	slices.Sort(upgrades)
	c.Upgrades = len(upgrades)
	if len(upgrades) >= 3 {
		c.UpgradeLow = quantile(upgrades, .25)
	}
	slices.Sort(asks)
	if len(asks) >= 4 && asks[0] < asks[1]*.6 && asks[3] <= asks[1]*1.6 {
		c.Cheapest, c.Unusual = asks[0], 1
		asks = asks[1:]
	}
	c.Sellers = len(asks)
	if len(asks) >= 3 {
		c.Low, c.Median, c.High = quantile(asks, .25), median(asks), quantile(asks, .75)
		h, ok := r.Rates.ToDivine(r.Headline)
		switch {
		case c.High > 2*c.Low:
			c.Warning = "Wide spread among close sellers. Review the range in Evidence."
		case ok && h > 0 && (h < c.Low*.7 && h < asks[0] || h > c.High*1.4 && h > asks[len(asks)-1]):
			c.Warning = "The estimate differs sharply from offers with the defining stats. Review Evidence."
		case c.Unusual > 0:
			c.Warning = "One matching ask is unusually low. Review independent prices in Evidence."
		}
	}
	return c
}

// Keep the calibrated baseline intact. A conflicting independent cohort
// withholds automatic asking prices and the recorded market signal.
func (r *Result) checkCohort() {
	if r.Basis != BasisSimilar || r.BoundKind != BoundNone || r.HeadlineSource != SourceTrade {
		return
	}
	if c := r.Cohort(); c.Warning != "" {
		r.Cautions = append(r.Cautions, c.Warning)
		r.Confidence = ConfidenceLow
		r.ConfidenceReason = "Conflicting asks for the defining stats"
	}
}
