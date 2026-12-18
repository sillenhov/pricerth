package craft

import (
	"context"
	"errors"
	"math"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"slices"
	"strings"
)

// EditOption is an eligible, level-specific tier on this base. Values are in
// displayed stat order. Groups of lines on a hybrid share one modifier slot.
type EditOption struct {
	ID, Label, Side, Description string
	Tier                         int
	Ranges                       [][2]float64
	roll                         *htc.Roll
}

func (p *TargetPlanner) EditOptions(replace int, keep []string) []EditOption {
	used := routeItem{}
	found := replace == 0
	var pre, suf int
	for _, m := range p.it.Mods {
		if m.Header == replace {
			if m.Fractured || slices.Contains(keep, targetID(m.Side, m.Text)) {
				return nil
			}
			found = true
			continue
		}
		used.mods = append(used.mods, m)
		if m.Side == "prefix" {
			pre++
		} else {
			suf++
		}
	}
	if !found {
		return nil
	}
	seen := map[string]bool{}
	var list []EditOption
	for _, a := range p.pools {
		if a.step.Currency != "exalt" || a.step.Strength != "" || a.step.Omen != "" {
			continue
		}
		for _, o := range a.outcomes {
			r := o.Added
			if r == nil || o.P <= 0 || r.ItemLevel > p.in.Item.ItemLevel || r.Side == "prefix" && pre >= p.it.MaxPrefixes || r.Side == "suffix" && suf >= p.it.MaxSuffixes || used.excludes(htc.Placed{ModID: r.ModID, Groups: r.Groups}) {
				continue
			}
			text, ok := rangeText(r.Text, r.Ranges)
			id := targetID(r.Side, r.Text)
			label := strings.ReplaceAll(text, "\n", " · ")
			if !ok || seen[label] {
				continue
			}
			seen[label] = true
			list = append(list, EditOption{id, p.mods[id].Label(), r.Side, label, r.Tier, slices.Clone(r.Ranges), r})
		}
	}
	slices.SortStableFunc(list, func(a, b EditOption) int {
		if a.Label != b.Label {
			return strings.Compare(a.Label, b.Label)
		}
		return a.Tier - b.Tier
	})
	return list
}

// Edit changes only a hypothetical item. No currency action or probability
// is implied. A zero header appends, a nil option deletes an existing header.
func (p *TargetPlanner) Edit(ctx context.Context, header int, want *EditOption, values []float64, keep []string) (*TargetPlanner, error) {
	fail := errors.New("choose an unlocked modifier and a legal tier for this item")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	h := *p.in.Item
	h.Raw, h.Note, h.Advanced = "", nil, true
	h.BaseType = htc.BaseName(&h)
	h.Mods = slices.Clone(h.Mods)
	expected := len(p.it.Mods)
	if header != 0 {
		i := slices.IndexFunc(p.it.Mods, func(m htc.Placed) bool { return m.Header == header })
		if i < 0 {
			return nil, fail
		}
		m := p.it.Mods[i]
		if m.Fractured || slices.Contains(keep, targetID(m.Side, m.Text)) {
			return nil, fail
		}
		h.Mods = slices.DeleteFunc(h.Mods, func(m parser.Mod) bool { return m.Header == header })
		expected--
	} else if want == nil {
		return nil, fail
	}
	if want != nil {
		var r *htc.Roll
		for _, opt := range p.EditOptions(header, keep) {
			if opt.roll == want.roll {
				r = opt.roll
				break
			}
		}
		if r == nil || len(values) != len(r.Ranges) {
			return nil, fail
		}
		for i, v := range values {
			lo, hi := r.Ranges[i][0], r.Ranges[i][1]
			scale := math.Pow10(max(decimals(lo), decimals(hi)))
			if !finite(v) || v < min(lo, hi) || v > max(lo, hi) || math.Abs(v*scale-math.Round(v*scale)) > 1e-6 {
				return nil, errors.New("enter values within each tier range at the displayed precision")
			}
		}
		n := 0
		a := parseWithValues(&h, KindExalt, r, func(lo, hi float64) float64 { v := values[n]; n++; return v })
		if !a.ok || n != len(values) {
			return nil, fail
		}
		if header == 0 {
			for _, m := range h.Mods {
				header = max(header, m.Header)
			}
			header++
		}
		for _, m := range a.mods {
			m.Header = header
			h.Mods = append(h.Mods, m)
		}
		expected++
	}
	if h.Rarity != parser.RarityRare {
		sides := map[parser.Affix]map[int]bool{}
		for _, m := range h.Mods {
			if m.Affix == parser.AffixPrefix || m.Affix == parser.AffixSuffix {
				if sides[m.Affix] == nil {
					sides[m.Affix] = map[int]bool{}
				}
				sides[m.Affix][m.Header] = true
			}
		}
		h.Rarity = parser.RarityNormal
		if expected > 0 {
			h.Rarity = parser.RarityMagic
		}
		if len(sides[parser.AffixPrefix]) > 1 || len(sides[parser.AffixSuffix]) > 1 {
			h.Rarity = parser.RarityRare
		}
	}
	h.Properties, _ = price.ProjectProperties(p.in.Item, &h)
	next, err := p.ForItem(ctx, &h)
	if err != nil {
		return nil, err
	}
	if len(next.it.Mods) != expected {
		return nil, fail
	}
	return next, nil
}
