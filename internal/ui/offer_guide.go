package ui

import (
	"context"
	"math"
	"pricerth/internal/parser"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/profit"
)

// A recommendation follows the active simulation branch. A different craft,
// manual edit or changed price ends the suggestion without limiting practice.
type offerGuide struct {
	money   profitMoney
	expires time.Time
	steps   []profit.Step
	sale    float64
	after   func(context.Context, *parser.Item, float64) ([]profit.Step, float64)
}

func (g *offerGuide) advance(at int, uses []craft.Use) (int, bool) {
	if at >= len(g.steps) || len(uses) == 0 {
		return at, false
	}
	// The simulation bills an orb and its omen as one action. A quality
	// action bills several units of one material.
	n := 1
	if strings.HasPrefix(g.steps[at].Material, "Omen of ") {
		n = 2
	}
	if at+n > len(g.steps) {
		return at, false
	}
	count := 0
	for _, s := range g.steps[at : at+n] {
		if !s.Known || s.Count <= 0 {
			return at, false
		}
		matched := 0
		for _, u := range uses {
			if u.Name == s.Material {
				if !u.Known || !finite(u.Each) || math.Abs(u.Each*float64(s.Count)-s.Cost) > 1e-9 {
					return at, false
				}
				matched++
			}
		}
		if matched != s.Count {
			return at, false
		}
		count += matched
	}
	return at + n, count == len(uses)
}

// A frame owns its remaining instructions, so jumping between branches
// cannot apply the price or advice for a different roll.
func (g *offerGuide) follow(ctx context.Context, f simulationFrame) *offerGuide {
	if g == nil || f.unknown > 0 || !time.Now().Before(g.expires) {
		return nil
	}
	n, ok := g.advance(0, f.uses)
	if !ok {
		return nil
	}
	next := *g
	next.steps = g.steps[n:]
	if len(next.steps) == 0 && g.after != nil {
		next.steps, next.sale = g.after(ctx, f.state.Item, f.paid)
	}
	return &next
}

func (g *offerGuide) selectNext(s *sandboxView) {
	if s.custom || len(s.frames) == 0 {
		return
	}
	if s.current > 0 {
		g = s.frames[s.current].guide
		if g == nil {
			s.caution = "Off the suggested path. Undo or recheck this item before spending."
			return
		}
	}
	if !time.Now().Before(g.expires) {
		s.caution = "Prices have expired. Refresh Profit Maker before following this suggestion."
		return
	}
	if len(g.steps) == 0 {
		if g.sale > 0 {
			amount := profitDiv(g.sale)
			if g.money.rate > 0 {
				amount = g.money.amount(g.sale)
			}
			s.caution = "Sell now · comparable asks around " + amount + ". No further spend suggested."
		} else {
			s.caution = "Stop here. Recheck comparable offers for this roll before spending more."
		}
		return
	}
	for i := range s.actions {
		a := &s.actions[i]
		if !a.Known || a.Evidence != "Verified" && a.Evidence != "Preparation" {
			continue
		}
		if _, ok := g.advance(0, a.Uses); !ok {
			continue
		}
		s.selected, s.recommended = a, a
		s.group, s.omen = benchGroup(*a), a.Step.OmenName
		s.caution = ""
		return
	}
	s.caution = "The recommended craft or its cost has changed. Check Profit Maker again."
}
