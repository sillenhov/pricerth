package craft

import (
	"context"
	"fmt"
	"strings"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// PrepQuote compares the same starting equipment at two actual stages.
// Cost includes any sockets needed for the runes. Preview is a separate
// search for the projected item and cannot qualify a profit recommendation.
type PrepQuote struct {
	Preparation
	Current, After                    price.Benchmark
	Sockets                           int
	Cost, SocketCost                  float64
	Known, SocketKnown, MaterialKnown bool
	Change                            string
	Preview                           price.CraftPreview
}

func (q PrepQuote) Net() float64    { return q.After.Fair - q.Current.Fair - q.Cost }
func (q PrepQuote) Supported() bool { return q.Known && q.Current.Supported && q.After.Supported }

const socketOrb = "Artificer's Orb"

func statChange(it, after *parser.Item) string {
	var parts []string
	for _, stat := range []struct{ prop, short string }{
		{"Energy Shield", "ES"}, {"Evasion Rating", "evasion"}, {"Armour", "armour"}, {price.PropPhysicalDPS, "physical DPS"},
	} {
		from, to := it.Properties[stat.prop], after.Properties[stat.prop]
		if to <= 0 {
			continue
		}
		if stat.prop == price.PropPhysicalDPS && from == 0 {
			from = it.Properties["Physical Damage"] * it.Properties["Attacks per Second"]
		}
		if to > from && from > 0 {
			parts = append(parts, fmt.Sprintf("%.0f → %.0f %s", from, to, stat.short))
		}
	}
	return strings.Join(parts, " · ")
}

func (q PrepQuote) label() string {
	if q.UpperBound {
		return "20% quality"
	}
	if q.Sockets > 0 {
		return fmt.Sprintf("%d new %s + %d × %s", q.Sockets, pluralSocket(q.Sockets), q.Count, q.Material)
	}
	return fmt.Sprintf("%d × %s", q.Count, q.Material)
}

func pluralSocket(n int) string {
	if n == 1 {
		return "socket"
	}
	return "sockets"
}

// The simulator takes single steps. The advisor also shows how to fill all
// usable sockets in one pass, without assuming any occupied socket is empty.
func prepOptions(it *parser.Item, mine *price.ItemSummary) []PrepQuote {
	if it == nil || mine == nil || it.Rarity != parser.RarityRare {
		return nil
	}
	c := price.Capacity(mine)
	if !canPrepare(it, c) {
		return nil
	}
	var out []PrepQuote
	for _, p := range basicPreparations(it, c) {
		out = append(out, PrepQuote{Preparation: p, Change: statChange(it, p.Item)})
	}
	fill := c.SocketRoom
	if c.EmptyKnown {
		fill += c.EmptySockets
	}
	for _, grade := range ironRunes {
		if p, ok := ironPreparation(it, c, c.SocketRoom, fill, grade); ok {
			if change := statChange(it, p.Item); change != "" {
				q := PrepQuote{Preparation: p, Sockets: c.SocketRoom, Change: change}
				q.Action = q.label()
				out = append(out, q)
			}
		}
	}
	return out
}

// Prefer a readily usable greater rune for the illustration. This is a
// stat preview, never a claim that one grade is the most profitable.
func examplePrep(options []PrepQuote, budget float64) *PrepQuote {
	var example *PrepQuote
	for i := range options {
		q := &options[i]
		if q.Change == "" || (budget > 0 && (!q.Known || q.Cost > budget)) {
			continue
		}
		example = q
		if q.Material == "Greater Iron Rune" {
			break
		}
	}
	return example
}

// PreparationHint is local. It never requests currency or trade prices.
func PreparationHint(it *parser.Item, mine *price.ItemSummary) string {
	if it == nil || it.Rarity != parser.RarityRare {
		return ""
	}
	c := price.Capacity(mine)
	if !canPrepare(it, c) {
		return ""
	}
	hint := ""
	if q := examplePrep(prepOptions(it, mine), 0); q != nil {
		hint = q.label() + " · " + q.Change
		if !q.UpperBound {
			return hint
		}
	}
	if c.Known && c.Prefixes+c.Suffixes > 0 {
		if hint != "" {
			hint += " · "
		}
		hint += openLabel(c.Prefixes, c.Suffixes)
	}
	return hint
}

func CheckPreparation(ctx context.Context, r *price.Result, deps price.Deps, cost func(context.Context, string) (float64, bool)) []PrepQuote {
	if r == nil {
		return nil
	}
	out := prepOptions(r.Item, r.Mine)
	if len(out) == 0 {
		return nil
	}
	base := price.Listing{Item: r.Mine}
	stages := r.Stages()
	start, _ := stages.Benchmark(ctx, base, r.Mine)
	var orb float64
	var orbKnown bool
	for i := range out {
		if ctx.Err() != nil {
			return out[:i]
		}
		q := &out[i]
		q.Current = start
		if cost != nil {
			unit, ok := cost(ctx, q.Material)
			q.Cost = unit * float64(q.Count)
			q.Known = ok && q.Cost > 0 && finite(q.Cost)
			q.MaterialKnown = q.Known
			if q.Material == socketOrb {
				orb, orbKnown = q.Cost, q.Known
			}
			if q.Sockets > 0 {
				q.SocketCost, q.SocketKnown = orb*float64(q.Sockets), orbKnown
				q.Known = q.Known && orbKnown
				q.Cost += q.SocketCost
			}
		}
		q.After, _ = stages.Benchmark(ctx, base, price.CandidateSummary(q.Item, deps))
	}
	return out
}

// AddPreparation is invoked only by the price-check advisor. A missing
// quote, timeout or rate limit still leaves the local stat projections.
func (a *Advice) AddPreparation(ctx context.Context, r *price.Result, deps price.Deps, cost func(context.Context, string) (float64, bool), market *price.Revaluer) {
	if r == nil || r.Item == nil || r.Item.Rarity != parser.RarityRare {
		return
	}
	c := price.Capacity(r.Mine)
	if !canPrepare(r.Item, c) {
		return
	}
	if c.Known {
		a.OpenPrefixes, a.OpenSuffixes = c.Prefixes, c.Suffixes
	}
	a.Preparation = CheckPreparation(ctx, r, deps, cost)
	q := examplePrep(a.Preparation, a.BudgetDivine)
	if market != nil && q != nil && !q.UpperBound && !q.Supported() && ctx.Err() == nil && a.profitablePrep() == nil {
		q.Preview, _ = market.PreviewPreparation(ctx, q.Item)
	}
}
