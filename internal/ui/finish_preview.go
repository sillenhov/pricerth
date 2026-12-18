package ui

import (
	"context"
	"pricerth/internal/parser"
	"strconv"
	"strings"
)

func (vm *viewModel) finishingRows(f simulationFrame) []formRow {
	s := &vm.desk.sim
	back := func() { s.finish = ""; vm.redraw() }
	rows := []formRow{buttons(button("Back to currency", back)), heading("Irreversible finishes")}
	if len(s.locks) > 0 {
		return append(rows, warning("These options risk your Keep locks. Change your locks in Plan and restart to explore them."))
	}
	switch s.finish {
	case "Vaal Orb":
		rows = append(rows, warning("Corruption can replace modifiers or change the item. Most crafting stops."), hint("Preview the unchanged-modifier branch only. No chance or resale value is assumed."), primary("Preview corrupted copy", func() { vm.previewFinish("Vaal Orb", false) }))
	case "Omen of Sanctification":
		rows = append(rows, warning("Spend a Divine Orb with the omen to scale eligible modifiers. Rolls can get worse and most crafting stops."), hint("This example samples 78–122% per modifier. The distribution is an estimate."), primary("Preview sanctification", func() { vm.previewFinish("Omen of Sanctification", false) }))
	default:
		rows = append(rows, hint("Select a material to review its risks. Finishes never run as part of a safe plan."))
		var tiles []benchTile
		for _, name := range []string{"Vaal Orb", "Omen of Sanctification"} {
			if name != "Vaal Orb" && f.state.Item.Rarity != parser.RarityRare {
				continue
			}
			tiles = append(tiles, benchTile{icon: name, title: name, tip: name, press: func() { s.finish = name; vm.redraw() }})
		}
		rows = append(rows, formRow{tiles: tiles})
	}
	return rows
}

func (vm *viewModel) previewFinish(name string, destroy bool) {
	s := &vm.desk.sim
	seed, err := strconv.ParseUint(strings.TrimSpace(s.seed), 10, 64)
	if err != nil {
		vm.desk.problem = "Enter a whole number for the seed."
		vm.redraw()
		return
	}
	parent := s.current
	f := s.frames[parent]
	p := s.frames[0].planner
	locks := s.locks
	vm.runJob("Previewing this finish…", func(ctx context.Context) (func(), error) {
		change, err := p.PreviewFinish(ctx, f.state, locks, name, destroy, seed)
		if err != nil {
			return nil, err
		}
		next := simulationFrame{state: change.State, action: name, parent: parent, depth: f.depth + 1, paid: f.paid, unknown: f.unknown, destroyed: change.Destroyed}
		if change.Known {
			next.paid += change.Cost
		} else {
			next.unknown++
		}
		if name == "Omen of Sanctification" {
			next.action += " + Divine Orb"
		}
		return func() { s.add(next); s.seed = strconv.FormatUint(seed+1, 10) }, nil
	})
}
