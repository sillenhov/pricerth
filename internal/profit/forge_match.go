package profit

import (
	"fmt"
	"math"
	"strings"

	"pricerth/internal/price"
)

// ForgeEvidence describes the finished items supporting a single purchase.
// It can be saved without retaining any listing or seller identifiers.
type ForgeEvidence struct {
	Sellers, LowLevel, HighLevel int
	LowestAsk, ResaleLimit       float64
	Rolls                        string
	EquipLevel                   int
}

func (e *ForgeEvidence) Supported() bool {
	return e != nil && e.Sellers >= minRecipeSellers && e.LowLevel > 0 && e.HighLevel >= e.LowLevel &&
		e.EquipLevel > 0 && e.Rolls != "" && valid(e.LowestAsk) && valid(e.ResaleLimit) && e.ResaleLimit <= e.LowestAsk
}

// These windows are comparison tolerances in points of the printed roll.
// Item level is a market filter, never the level required to equip or forge.
const forgeLevelWindow = 15

type forgeStat struct {
	domain, suffix, format string
	tolerance              int
}

type forgeProfile struct {
	equip int
	stats []forgeStat
}

// Compare the unique's rolls that survive the base change. Comparing DPS
// directly would measure a different base weapon on each side.
var forgeProfiles = map[string]forgeProfile{
	"Rampart Raptor": {38, []forgeStat{
		{"explicit", "% increased Physical Damage", "%d%% physical damage", 6},
		{"explicit", "% increased Attack Speed", "%d%% attack speed", 3},
		{"implicit", "% increased Bolt Speed", "%d%% bolt speed", 3},
	}},
	"Splinterheart": {40, []forgeStat{
		{"explicit", "% increased Physical Damage", "%d%% physical damage", 12},
		{"explicit", " to Accuracy Rating", "+%d accuracy", 6},
		{"explicit", "% increased Projectile Speed", "%d%% projectile speed", 3},
	}},
	"Enfolding Dawn": {38, []forgeStat{
		{"explicit", "% increased Armour and Energy Shield", "%d%% armour and ES", 15},
		{"explicit", "% to all Elemental Resistances", "+%d%% all elemental res", 3},
	}},
	"Lochtonial Caress": {38, []forgeStat{
		{"explicit", "% increased Skill Speed", "%d%% skill speed", 2},
		{"explicit", " to maximum Life", "+%d life", 6},
		{"explicit", "% reduced maximum Mana", "%d%% reduced mana", 2},
		{"explicit", " to Armour", "+%d armour", 3},
	}},
}

// Do not give a plain base credit for somebody else's installed augments.
func plainForgeItem(s *price.ItemSummary) bool {
	if s.OccupiedSockets != 0 || s.Sockets > 0 && !s.SocketContentsKnown {
		return false
	}
	for _, m := range s.Mods {
		if m.Domain == "rune" || m.Domain == "enchant" {
			return false
		}
	}
	return true
}

func (p forgeProfile) rolls(s *price.ItemSummary) []int {
	if s == nil || s.ItemLevel <= 0 || s.Rarity != "Unique" || s.Fixed || s.Uncertain ||
		s.Corrupted || s.TwiceCorrupted || s.Mirrored || s.Sanctified {
		return nil
	}
	values := make([]int, len(p.stats))
	for _, m := range s.Mods {
		for i, stat := range p.stats {
			if m.Domain != stat.domain || !strings.HasSuffix(m.Text, stat.suffix) {
				continue
			}
			n := int(math.Abs(m.Value))
			if n <= 0 || values[i] != 0 {
				return nil
			}
			if stat.suffix == "% reduced maximum Mana" {
				n = -n // less reduction is better
			}
			values[i] = n
		}
	}
	for _, v := range values {
		if v == 0 {
			return nil
		}
	}
	return values
}

// Each finished seller gets one vote. An equal or better item offered
// cheaply still caps resale even if it is outside the comparison window.
func (r *Report) forgeEvidence(p ForgePrices, base price.Listing) *ForgeEvidence {
	profile, ok := forgeProfiles[p.Name]
	if !ok || base.Seller == "" || base.Item == nil || base.Item.Class != p.Class {
		return nil
	}
	want := profile.rolls(base.Item)
	if want == nil || !plainForgeItem(base.Item) {
		return nil
	}
	ev := &ForgeEvidence{EquipLevel: profile.equip, LowestAsk: math.Inf(1), ResaleLimit: p.index}
	sellers := make(map[string]bool)
	for _, l := range r.recipeStock {
		t := l.Item
		if t == nil || t.Name != p.Name || t.Class != p.Class || t.BaseType != p.Upgrade ||
			l.Seller == "" || strings.EqualFold(l.Seller, base.Seller) || !valid(l.Divine) || l.UnreliableAsk() {
			continue
		}
		got := profile.rolls(t)
		if got == nil {
			continue
		}
		close := forgeDiff(t.ItemLevel, base.Item.ItemLevel) <= forgeLevelWindow &&
			t.Quality == base.Item.Quality && t.Sockets == base.Item.Sockets
		stronger := t.Quality >= base.Item.Quality && t.Sockets >= base.Item.Sockets
		for i, stat := range profile.stats {
			close = close && forgeDiff(got[i], want[i]) <= stat.tolerance
			stronger = stronger && got[i] >= want[i]
		}
		if stronger {
			ev.ResaleLimit = min(ev.ResaleLimit, l.Divine)
		}
		if !close || !plainForgeItem(t) {
			continue
		}
		if ev.LowLevel == 0 || t.ItemLevel < ev.LowLevel {
			ev.LowLevel = t.ItemLevel
		}
		ev.HighLevel = max(ev.HighLevel, t.ItemLevel)
		ev.LowestAsk = min(ev.LowestAsk, l.Divine)
		sellers[strings.ToLower(l.Seller)] = true
	}
	ev.Sellers = len(sellers)
	if ev.Sellers < minRecipeSellers {
		return nil
	}
	ev.ResaleLimit = min(ev.ResaleLimit, ev.LowestAsk)
	var labels []string
	for i, stat := range profile.stats {
		labels = append(labels, fmt.Sprintf(stat.format, int(math.Abs(float64(want[i])))))
	}
	ev.Rolls = strings.Join(labels, " · ")
	return ev
}

func forgeDiff(a, b int) int { return max(a, b) - min(a, b) }
