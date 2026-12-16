package main

import (
	"context"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

// Exercise the actual modifier pool and solver offline. All prices are
// illustrative. Use a magic item so both rarity upgrades and adds are visible.
func targetExample(opts *ui.Options, goals, query string) scenario {
	it, err := parser.Parse(`Item Class: Helmets
Rarity: Magic
Unassailable Ancestral Tiara of the Lightning
--------
Item Level: 82
--------
{ Prefix Modifier "Unassailable" (Tier: 1) }
96(92-100)% increased Energy Shield
{ Suffix Modifier "of the Lightning" (Tier: 2) }
+37(36-40)% to Lightning Resistance
`)
	if err != nil {
		panic(err)
	}
	opts.StartTargets = true
	opts.DemoGoals = strings.Split(goals, ";")
	opts.DemoQuery = query
	opts.Targets = func(ctx context.Context, _ *price.Result) (ui.TargetBackend, error) {
		engine, err := htc.New()
		if err != nil {
			return nil, err
		}
		return craft.NewTargetPlanner(ctx, craft.Inputs{Item: it, Engine: engine, CurrencyCost: func(_ context.Context, name string) (float64, bool) {
			var exalted float64
			switch name {
			case "Regal Orb":
				exalted = .71
			case "Greater Regal Orb":
				exalted = 2.18
			case "Perfect Regal Orb":
				exalted = 28.5
			case "Exalted Orb", "Perfect Essence of Thawing":
				exalted = 1
			case "Greater Exalted Orb":
				exalted = 1.5
			case "Perfect Exalted Orb":
				exalted = 278
			case "Omen of Sinistral Exaltation":
				exalted = 18
			case "Omen of Dextral Crystallisation":
				exalted = 62
			case "Omen of Dextral Annulment":
				exalted = 566
			case "Omen of Dextral Erasure", "Omen of Whittling":
				exalted = 450
			case "Greater Essence of the Body":
				exalted = .815
			case "Lesser Essence of the Body":
				exalted = 1.16
			case "Essence of the Body":
				exalted = 7.23
			default:
				exalted = 2
			}
			return exalted / demoRates.ExaltedPerDivine, true
		}})
	}
	return scenario{
		item:    it,
		finalAt: 180 * time.Millisecond,
		result:  &price.Result{Headline: price.Amount{Value: 1, Unit: price.UnitExalted}, Basis: price.BasisBelow, Rates: demoRates},
		crafts: cannedCrafts(func() []ui.CraftLine {
			return []ui.CraftLine{note("Use Plan to compare modifiers on this example item. Prices are illustrative.")}
		}),
	}
}
