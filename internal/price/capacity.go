package price

import (
	"regexp"
	"slices"
	"strings"

	"pricerth/internal/gamedata"
	"pricerth/internal/modvalue"
	"pricerth/internal/trade"
)

// Capacity is the cheap part of inspection. The planner fills the pool fields
// from the engine when the user asks for an action on this exact item.
type CraftCapacity struct {
	Used, Prefixes, Suffixes, Level       int
	Known, Verified                       bool
	Blocked                               string
	QualityMaterial                       string
	QualityRoom, SocketRoom, EmptySockets int
	EmptyKnown                            bool
	Groups, Fractures                     []string
	Families                              map[string][]int
}

var limitLine = regexp.MustCompile("(?i)\\b(prefix(es)?|suffix(es)?|affix(es)?)\\b")

func (s *ItemSummary) checkLimits(usedS int) {
	extra := false
	for _, m := range s.Mods {
		if m.Domain != "implicit" && m.Domain != "enchant" && m.Domain != "rune" {
			continue
		}
		if m.Domain == "rune" && strings.EqualFold(m.Text, "+1 Suffix Modifier allowed") && !extra && s.Rarity == "Rare" {
			extra = true
			continue
		}
		if limitLine.MatchString(m.Text) {
			s.Uncertain = true
		}
	}
	if extra && s.SlotsKnown {
		s.OpenSuffixes = max(0, 4-usedS)
	}
	if s.Uncertain {
		s.SlotsKnown = false
	}
}

func Capacity(s *ItemSummary) CraftCapacity {
	c := CraftCapacity{}
	switch {
	case s == nil:
		c.Blocked = "No item details."
	case s.Corrupted || s.Fixed:
		c.Blocked = "This item cannot be modified."
	case s.Uncertain:
		c.Blocked = "Check the modifier identities and limits."
	case s.Rarity != "Rare" && s.Rarity != "Magic" && s.Rarity != "Normal":
		c.Blocked = "No ordinary equipment craft."
	}
	if c.Blocked != "" {
		return c
	}
	c.Known, c.Prefixes, c.Suffixes, c.Level = s.SlotsKnown, s.OpenPrefixes, s.OpenSuffixes, s.ItemLevel
	if c.Known {
		p, suffix, ok := modvalue.MaxAffixes(s.Class, s.Rarity)
		if s.Rarity == "Rare" && slices.ContainsFunc(s.Mods, func(m ItemMod) bool {
			return m.Domain == "rune" && strings.EqualFold(m.Text, "+1 Suffix Modifier allowed")
		}) {
			suffix++
		}
		c.Used = p + suffix - c.Prefixes - c.Suffixes
		if !ok || c.Used < 0 {
			c.Known = false
		}
	}
	n := trade.ClassMaxSockets(s.Class)
	if n == 0 {
		return c
	}
	cat := gamedata.ClassCategory(s.Class)
	switch {
	case strings.HasPrefix(cat, "armour."):
		c.QualityMaterial = "Armourer's Scrap"
	case strings.HasPrefix(cat, "weapon.") && !slices.Contains([]string{"Wands", "Staves", "Sceptres"}, s.Class):
		c.QualityMaterial = "Blacksmith's Whetstone"
	default:
		return c
	}
	c.QualityRoom = max(0, 20-s.Quality)
	c.SocketRoom = max(0, n-s.Sockets)
	c.EmptyKnown = s.SocketContentsKnown || s.Sockets == 0
	if c.EmptyKnown {
		c.EmptySockets = max(0, s.Sockets-s.OccupiedSockets)
	}
	return c
}

type SlotEvidence struct {
	Side               string
	With, Without      int
	OpenAsk, ClosedAsk float64
}

// SlotPremiums contrasts asks with the opposite side fixed. These are
// observations, never a second markup on the current price.
func (r *Result) SlotPremiums() []SlotEvidence {
	if r == nil || !Capacity(r.Mine).Known {
		return nil
	}
	m := r.Mine
	peers := r.independentPeers(true)
	var out []SlotEvidence
	for _, prefix := range []bool{true, false} {
		side := "Open suffix"
		if prefix {
			side = "Open prefix"
		}
		var open, closed []float64
		for _, l := range peers {
			t := l.Item
			if !Capacity(t).Known || !strings.EqualFold(m.BaseType, t.BaseType) || !SamePreparation(m, t) {
				continue
			}
			n, other, target := t.OpenSuffixes, t.OpenPrefixes, m.OpenPrefixes
			if prefix {
				n, other, target = t.OpenPrefixes, t.OpenSuffixes, m.OpenSuffixes
			}
			if other != target {
				continue
			}
			if n == 1 {
				open = append(open, l.Divine)
			} else if n == 0 {
				closed = append(closed, l.Divine)
			}
		}
		if len(open) < 3 || len(closed) < 3 {
			continue
		}
		slices.Sort(open)
		slices.Sort(closed)
		if quantile(open, .75) > 2*quantile(open, .25) || quantile(closed, .75) > 2*quantile(closed, .25) {
			continue
		}
		out = append(out, SlotEvidence{side, len(open), len(closed), median(open), median(closed)})
	}
	return out
}
