package ui

import (
	"fmt"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

func standoutRows(a price.Standouts) []formRow {
	if len(a.Rolls) == 0 && a.Pair[0] == "" {
		return nil
	}
	rows := []formRow{heading("What stands out on this base")}
	for _, x := range a.Rolls[:min(3, len(a.Rolls))] {
		rows = append(rows, fact(capitalise(x.Name)+" · "+formatNum(x.Amount), fmt.Sprintf("Higher than %d of %d", x.Below, x.WithStat)))
	}
	if a.Pair[0] != "" {
		rows = append(rows, callout(capitalise(a.Pair[0])+" + "+a.Pair[1]), hint(fmt.Sprintf("%d of %d sellers reach 90%% of both stats. Check these together before undercutting a cheaper listing.", a.Both, a.Sellers)))
	}
	return append(rows, hint("One offer per seller in this search. Uncommon stats alone don't establish a higher price."))
}

func accuracyRows(c project.Calibration) []formRow {
	if c.Tested == 0 {
		return nil
	}
	rows := []formRow{heading("Prediction check · " + plural(c.Tested, "sale", "sales")),
		fact("Market error", fmt.Sprintf("%.1f%%", 100*c.MarketError)),
		fact("Adjusted error", fmt.Sprintf("%.1f%%", 100*c.AdjustedError)),
		hint("Median distance from the amount received. Each prediction used only earlier sales. Lower is better.")}
	if c.Paused {
		rows = append(rows, warning("Personal pricing paused. Recent predictions did no better than the market estimate."))
	}
	return rows
}
