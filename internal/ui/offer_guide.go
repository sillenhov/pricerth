package ui

import (
	"math"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/profit"
)

// A recommendation follows the active simulation branch. A different craft,
// manual edit or changed price ends the suggestion without limiting practice.
type offerGuide struct {
	expires time.Time
	steps   []profit.Step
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

func (g *offerGuide) selectNext(s *sandboxView) {
	if s.custom || len(s.frames) == 0 || len(g.steps) == 0 {
		return
	}
	var prev []int
	for index := s.current; index > 0; index = s.frames[index].parent {
		if index >= len(s.frames) || len(prev) >= len(g.steps) {
			return
		}
		prev = append(prev, index)
	}
	at := 0
	for i := len(prev) - 1; i >= 0; i-- {
		next, ok := g.advance(at, s.frames[prev[i]].uses)
		if !ok {
			return
		}
		at = next
	}
	if at >= len(g.steps) {
		s.caution = "End of the suggested steps. Check the actual rolls and comparable offers again."
		return
	}
	if !time.Now().Before(g.expires) {
		s.caution = "Prices have expired. Refresh Profit Maker before following this suggestion."
		return
	}
	for i := range s.actions {
		a := &s.actions[i]
		if !a.Known || a.Evidence != "Verified" && a.Evidence != "Preparation" {
			continue
		}
		if _, ok := g.advance(at, a.Uses); !ok {
			continue
		}
		s.selected, s.recommended = a, a
		s.group, s.omen = benchGroup(*a), a.Step.OmenName
		s.caution = ""
		return
	}
	s.caution = "The recommended craft or its cost has changed. Check Profit Maker again."
}
