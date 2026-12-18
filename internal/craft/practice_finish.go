package craft

import (
	"context"
	"errors"
	"maps"
	"math/rand/v2"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"slices"
)

// FinishPreview describes an explicit example. No probability is assigned to
// survival, destruction, corruption effects, or the choice of branch.
type FinishPreview struct {
	State            CraftState
	Uses             []Use
	Cost             float64
	Known, Destroyed bool
}

func (p *TargetPlanner) PreviewFinish(ctx context.Context, s CraftState, locks []string, material string, destroy bool, seed uint64) (FinishPreview, error) {
	fail := errors.New("this finish is unavailable on the current copy or would put a Keep lock at risk")
	it := s.Item
	if it == nil || it.Unmodifiable || it.Unidentified || it.Mirrored || it.TwiceCorrupted || it.Sanctified || len(s.Pending) > 0 || len(locks) > 0 || !equipment(it) || destroy && material != "Architect's Orb" {
		return FinishPreview{}, fail
	}
	if it.Corrupted != (material == "Architect's Orb") {
		return FinishPreview{}, fail
	}
	h := *it
	h.Raw, h.Note = "", nil
	use := []string{material}
	switch material {
	case "Omen of Sanctification":
		if it.Rarity != parser.RarityRare {
			return FinishPreview{}, fail
		}
		rng := rand.New(rand.NewPCG(seed, ^seed))
		scaled := sanctifiedCopy(&h, func() int { return 78 + rng.IntN(45) })
		if scaled == nil {
			return FinishPreview{}, fail
		}
		h = *scaled
		h.Properties, _ = price.ProjectProperties(it, &h)
		use = append(use, "Divine Orb")
	case "Vaal Orb":
		h.Corrupted = true
	case "Architect's Orb":
		h.TwiceCorrupted = true
	default:
		return FinishPreview{}, fail
	}
	select {
	case <-ctx.Done():
		return FinishPreview{}, ctx.Err()
	case p.lock <- struct{}{}:
	}
	defer func() { <-p.lock }()
	ad := advisor{ctx: ctx, in: p.in, costs: maps.Clone(p.quotes)}
	if ad.costs == nil {
		ad.costs = map[string]Use{}
	}
	f := FinishPreview{State: s, Known: true, Destroyed: destroy}
	for _, name := range use {
		u := ad.use(name)
		f.Uses = append(f.Uses, u)
		f.Known = f.Known && u.Known
		f.Cost += u.Each
	}
	p.quotes = ad.costs
	f.State.Item = &h
	f.State.Affixes = slices.Clone(s.Affixes)
	for i, m := range f.State.Affixes {
		var lines []string
		for _, mod := range h.Mods {
			if mod.Header == m.Header {
				lines = append(lines, mod.Text)
			}
		}
		if len(lines) > 0 {
			f.State.Affixes[i].Lines = lines
		}
	}
	if destroy {
		f.State.Affixes = nil
		f.State.Item = nil
	}
	return f, ctx.Err()
}
