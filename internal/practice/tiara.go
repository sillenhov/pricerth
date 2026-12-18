// Package practice supplies the same offline item and fictional currency
// costs to the app and UI demonstrations.
package practice

import (
	"context"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

var Rates = price.Rates{ExaltedPerDivine: 195.8, ChaosPerDivine: 30.8}

func Tiara() (*parser.Item, error) {
	return parser.Parse(`Item Class: Helmets
Rarity: Magic
Unassailable Ancestral Tiara of the Lightning
--------
Energy Shield: 214 (augmented)
--------
Item Level: 82
--------
{ Prefix Modifier "Unassailable" (Tier: 1) }
96(92-100)% increased Energy Shield
{ Suffix Modifier "of the Lightning" (Tier: 2) }
+37(36-40)% to Lightning Resistance
`)
}
func CurrencyCost(_ context.Context, name string) (float64, bool) {
	var exalted float64
	switch name {
	case "Divine Orb":
		return 1, true
	case "Chaos Orb":
		return 1 / Rates.ChaosPerDivine, true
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
		return 0, false
	}
	return exalted / Rates.ExaltedPerDivine, true
}
