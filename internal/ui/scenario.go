package ui

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"pricerth/internal/character"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"strings"
)

type scenarioReport struct {
	key    [32]byte
	slot   string
	checks []shopResult
}

func (h *characterView) scenarioKey() [32]byte {
	return sha256.Sum256([]byte(h.imported + "\x00" + h.alternate))
}

func (vm *viewModel) alternateScenario() {
	d := vm.characterView()
	input := d.secondBuild
	vm.runJob("Reading alternate scenario…", func(ctx context.Context) (func(), error) {
		raw, e := localInput(input, character.MaxBuild)
		if e != nil {
			return nil, e
		}
		if _, err := character.Import(raw); err != nil {
			return nil, err
		}
		return func() { d.alternate = raw; d.secondBuild = ""; d.notice = "Sandbox will test both imported builds." }, ctx.Err()
	})
}

func (vm *viewModel) upgradeCandidates() []candidate {
	entries := vm.candidates()
	if c := vm.desk.deals.scenario; c != nil {
		entries = append([]candidate{*c}, entries...)
	}
	return entries
}

// Preview copies intentionally have no clipboard text. Reconstruct the
// properties from the original base and the simulated explicit modifiers.
func (vm *viewModel) scenarioCandidate(f simulationFrame) (candidate, error) {
	if f.state.Item == nil || f.depth < 1 || len(f.state.Pending) > 0 {
		return candidate{}, errors.New("resolve the craft before comparing equipment")
	}
	it := *f.state.Item
	if vm.item == nil || vm.item.Class != it.Class {
		return candidate{}, errors.New("restart the simulation on this item")
	}
	it.Raw = ""
	it.Note = nil
	if props, ok := price.ProjectProperties(vm.item, &it); ok {
		it.Properties = props
	} else if len(vm.item.Properties) > 0 {
		for _, key := range []string{"Armour", "Energy Shield", "Evasion Rating", "Attacks per Second"} {
			if vm.item.Properties[key] > 0 {
				return candidate{}, errors.New("cannot establish the base properties")
			}
		}
	}
	if it.Rarity == parser.RarityRare && it.Name == "" {
		it.Name = "Simulated Item"
	}
	if it.Rarity == parser.RarityMagic && vm.item.Rarity == parser.RarityMagic {
		it.BaseType = vm.item.MagicBaseType()
	}
	return candidate{item: &it, cost: f.paid, name: "Craft · " + it.DisplayName(), crafted: true}, nil
}

func (vm *viewModel) calculateScenario(c candidate, slot string) {
	s, h := &vm.desk.sim, vm.characterView()
	raw := swapText(c)
	if h.imported == "" || raw == "" || slot == "" {
		vm.desk.problem = "Import a build and choose a supported item with complete modifier text."
		vm.redraw()
		return
	}
	builds := []string{h.imported}
	if h.alternate != "" {
		builds = append(builds, h.alternate)
	}
	idx := s.current
	report := &scenarioReport{key: h.scenarioKey(), slot: slot}
	vm.runJob("Calculating simulated gear in PoB2…", func(ctx context.Context) (func(), error) {
		for i, b := range builds {
			p, e := character.CalculateSwap(ctx, b, slot, raw)
			if e != nil {
				return nil, e
			}
			name := "Imported build"
			if i > 0 {
				name = "Second scenario"
			}
			report.checks = append(report.checks, shopResult{name: name, perf: p, cost: c.cost})
		}
		return func() {
			if idx == s.current && idx < len(s.frames) && h.scenarioKey() == report.key {
				s.frames[idx].impact = report
			}
		}, ctx.Err()
	})
}

func (vm *viewModel) scenarioRows(f simulationFrame) []formRow {
	c, e := vm.scenarioCandidate(f)
	if e != nil {
		return []formRow{warning(e.Error())}
	}
	h := vm.characterView()
	slot := h.slot(c.item)
	if slot == "" {
		return nil
	}
	rows := []formRow{heading("Build impact · " + slot), hint("This is one possible roll on an owned base. Costs exclude retries. Verify final requirements in game.")}
	p := h.profile
	if len(p.Goals) > 0 {
		q := p.Swap(slot, character.Equipped(c.item))
		rows = append(rows, fact("Equipment goal change", fmt.Sprintf("%+.2f points", 100*(q.Score()-p.Score()))))
		for _, k := range character.Stats {
			if n := p.Goals[k]; n > 0 && p.Totals()[k] >= n && q.Totals()[k] < n {
				rows = append(rows, warning("Drops the "+k+" goal."))
			}
		}
	}
	if h.held[slot] {
		rows = append(rows, warning("This slot is protected in Gear upgrades."))
	}
	if f.unknown == 0 {
		rows = append(rows, buttons(button("Include in Build goals", func() { vm.desk.deals.scenario = &c; vm.invalidateCandidates(); vm.goPanel("Build goals") })))
		rows = append(rows, buttons(button("Compare with purchases", func() {
			d := &vm.desk.deals
			d.scenario = &c
			d.report = nil
			d.gear = true
			d.crafting = false
			d.pob = false
			d.road.open = false
			h.shopping = nil
			vm.changePage("Opportunities")
		})))
	} else {
		rows = append(rows, hint("A missing material price prevents budget ranking."))
	}
	if h.imported == "" || !character.EngineAvailable() {
		return append(rows, hint("Import a build in Character and set up local PoB2 to calculate combat stats."))
	}
	rows = append(rows, buttons(button("Test this craft in PoB2", func() { vm.calculateScenario(c, slot) })))
	if f.impact == nil || f.impact.slot != slot || f.impact.key != h.scenarioKey() {
		return rows
	}
	rows = append(rows, vm.limitRows(f.impact.checks)...)
	for _, x := range f.impact.checks {
		rows = append(rows, heading(x.name))
		r := scanReport{entries: []candidate{c}, setups: []character.Upgrade{{Swaps: []character.Swap{{Slot: slot}}}}, verified: map[int]character.Performance{0: x.perf}}
		if issues := r.issues(0, &h.limits); len(issues) > 0 {
			rows = append(rows, warning(strings.Join(issues, " · ")))
		}
		if x.perf.Partial {
			rows = append(rows, warning("PoB2 could not resolve every modifier. Treat these changes as incomplete."))
		}
		for _, change := range x.perf.Changes {
			text := fmt.Sprintf("%.5g → %.5g", change.Before, change.After)
			if f.unknown == 0 && f.paid > 0 && !x.perf.Partial {
				text += fmt.Sprintf(" · %+.3g / div", (change.After-change.Before)/f.paid)
			}
			rows = append(rows, fact(change.Label, text))
		}
		if len(x.perf.Changes) == 0 {
			rows = append(rows, hint("No changes to shared metrics."))
		}
	}
	return rows
}
