package price

import (
	"context"
	"slices"
	"strings"
)

// StageMarket reuses peer profiles for one sequential search with fixed
// comparison weights. Each new market snapshot gets its own cache.
type StageMarket struct {
	result *Result
	peers  map[*ItemSummary]profile
}

func (r *Result) Stages() *StageMarket {
	return &StageMarket{result: r, peers: map[*ItemSummary]profile{}}
}

func (r *Result) StageBenchmark(ctx context.Context, original Listing, stage *ItemSummary) (Benchmark, error) {
	return (&StageMarket{result: r}).Benchmark(ctx, original, stage)
}

// Benchmark keeps independent asking prices for the same amount of
// finishing. A clean item and a prepared item can have identical normalized
// defences. Mixing those groups can manufacture a premium in either direction.
func (m *StageMarket) Benchmark(ctx context.Context, original Listing, stage *ItemSummary) (Benchmark, error) {
	r := m.result
	if r == nil || stage == nil || original.Item == nil || r.IsOwn(original) || !strings.EqualFold(original.Item.BaseType, stage.BaseType) {
		return Benchmark{Reason: "Missing an independent starting item."}, nil
	}
	group := *r
	group.Compared = nil
	group.Sources = nil

	for _, l := range r.MarketListings() {
		t := l.Item
		if err := ctx.Err(); err != nil {
			return Benchmark{}, err
		}
		if !SamePreparation(stage, t) {
			continue
		}
		if stage.SlotsKnown && (!t.SlotsKnown || stage.OpenSuffixes != t.OpenSuffixes || stage.OpenPrefixes != t.OpenPrefixes) {
			continue
		}
		group.Compared = append(group.Compared, l)
	}
	if stage == original.Item {
		return group.benchmark(ctx, original, nil, m.peers)
	}
	changed := original
	changed.Item = stage
	return group.benchmark(ctx, changed, original.Item, m.peers)
}

// SamePreparation compares actual improvements independently of normalized defences.
func SamePreparation(a, b *ItemSummary) bool {
	return a != nil && b != nil && !b.Fixed && !b.Uncertain && a.Sockets == b.Sockets && a.Quality == b.Quality && (!a.SocketContentsKnown || !b.SocketContentsKnown || a.OccupiedSockets == b.OccupiedSockets) && slices.Equal(runeLines(a), runeLines(b))
}
func runeLines(s *ItemSummary) []string {
	var out []string
	var armour, physical []ItemMod
	for _, m := range s.Mods {
		if m.Domain != "rune" {
			continue
		}
		// Two Iron Runes may be printed as one combined local modifier.
		// Leave every other rune effect intact.
		m.Text = strings.ToLower(m.Text)
		switch {
		case strings.HasSuffix(m.Text, "% increased armour, evasion and energy shield"):
			armour = append(armour, m)
		case strings.HasSuffix(m.Text, "% increased physical damage"):
			physical = append(physical, m)
		default:
			out = append(out, m.Text)
		}
	}
	for _, mods := range [][]ItemMod{armour, physical} {
		if len(mods) > 0 {
			out = append(out, sumTextNumbers(mods))
		}
	}
	slices.Sort(out)
	return out
}
