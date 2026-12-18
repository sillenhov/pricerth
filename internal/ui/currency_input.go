package ui

import (
	"fmt"
	"strings"
	"time"

	"pricerth/internal/price"
)

// An explicit suffix overrides the form's unit for this field alone.
// Keep it separate until the selected league's rates are available.
func readCurrency(text string) (float64, price.Unit, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return 0, "", nil
	}
	withoutOrb := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(text, " orbs"), " orb"))
	hasOrb := text != withoutOrb
	text = withoutOrb
	raw := strings.TrimRight(text, "abcdefghijklmnopqrstuvwxyz")
	var unit price.Unit
	switch strings.TrimSpace(text[len(raw):]) {
	case "":
		if hasOrb {
			return 0, "", fmt.Errorf("Name the currency, for example 3 chaos orbs.")
		}
	case "ex", "exalt", "exalts", "exalted":
		unit = price.UnitExalted
	case "c", "chaos":
		unit = price.UnitChaos
	case "d", "div", "divine", "divines":
		unit = price.UnitDivine
	default:
		return 0, "", fmt.Errorf("Use div, ex or chaos after the amount.")
	}
	value, err := readAmount(raw)
	if err != nil {
		return 0, "", fmt.Errorf("Enter a nonnegative amount such as 0.5 div, 10 ex or 2 chaos.")
	}
	return value, unit, nil
}

func amountText(v float64, unit price.Unit) string {
	text := decimal(v)
	if unit != "" {
		text += " " + shortUnit(unit)
	}
	return text
}

// The active check and Profit Maker each own a league-specific snapshot.
// A saved project's recorded expenses stay fixed after entry.
func (vm *viewModel) costRates(league string) price.Rates {
	if report := vm.desk.finder.report; report != nil && report.League == league && !expired(report) &&
		(vm.res == nil || vm.res.League != league || vm.res.StaleRates || report.At.After(vm.res.EstimatedAt)) {
		return report.Rates
	}
	if r := vm.res; r != nil && r.League == league && !r.StaleRates && time.Since(r.EstimatedAt) < price.ResultTTL {
		return r.Rates
	}
	return price.Rates{}
}

func (vm *viewModel) readCost(raw string) (float64, error) {
	return vm.leagueCost(raw, vm.leagueName())
}

func (vm *viewModel) leagueCost(raw, league string) (float64, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, fmt.Errorf("Enter an amount, for example 1 div, 10 ex or 2 chaos.")
	}
	value, unit, err := readCurrency(raw)
	if err != nil || unit == "" || unit == price.UnitDivine || value == 0 {
		return value, err
	}
	n, ok := vm.costRates(league).ToDivine(price.Amount{Value: value, Unit: unit})
	if !ok || !finite(n) || n <= 0 {
		return 0, fmt.Errorf("No fresh %s rate for this league. Check an item, run Profit Maker or enter divines.", unit)
	}
	return n, nil
}
