package price

import (
	"context"
	"slices"
	"strings"
)

// StageBenchmark keeps independent asking prices for the same amount of
// finishing. A clean item and a prepared item can have identical normalized
// defences. Mixing those groups can manufacture a premium in either direction.
func (r *Result) StageBenchmark(ctx context.Context, original Listing, stage *ItemSummary) (Benchmark, error) {
	if r == nil || stage == nil || original.Item == nil || r.IsOwn(original) {
		return Benchmark{Reason: "Missing an independent starting item."}, nil
	}
	group := *r
	group.Compared = nil
	group.Sources = nil
	runes := runeLines(stage)
	for _, l := range r.MarketListings() {
		t := l.Item
		if t == nil || t.Fixed || t.Uncertain || stage.Sockets != t.Sockets || stage.Quality != t.Quality || !slices.Equal(runes, runeLines(t)) {
			continue
		}
		if stage.SlotsKnown && (!t.SlotsKnown || stage.OpenSuffixes != t.OpenSuffixes || stage.OpenPrefixes != t.OpenPrefixes) {
			continue
		}
		if stage.SocketContentsKnown && t.SocketContentsKnown && stage.OccupiedSockets != t.OccupiedSockets {
			continue
		}
		group.Compared = append(group.Compared, l)
	}
	if stage == original.Item {
		return group.BenchmarkOffer(ctx, original)
	}
	return group.BenchmarkCraft(ctx, original, stage)
}
func runeLines(s *ItemSummary) []string {
	var out []string
	for _, m := range s.Mods {
		if m.Domain == "rune" {
			out = append(out, strings.ToLower(m.Text))
		}
	}
	slices.Sort(out)
	return out
}
