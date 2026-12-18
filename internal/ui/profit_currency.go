package ui

import (
	"fmt"
	"math"
	"strings"

	"pricerth/internal/price"
	"pricerth/internal/profit"
)

func (s finderDraft) readLimits(f *profit.Filters) error {
	for _, a := range []struct {
		name, text string
		value      *float64
		unit       *price.Unit
	}{
		{"Budget", s.budget, &f.Budget, &f.Units.Budget},
		{"Maximum buy", s.buy, &f.MaxBuy, &f.Units.MaxBuy},
		{"Maximum materials", s.craft, &f.MaxCraft, &f.Units.MaxCraft},
		{"Minimum profit", s.minimum, &f.MinProfit, &f.Units.MinProfit},
	} {
		n, u, err := readCurrency(a.text)
		if err != nil {
			return fmt.Errorf("%s · %w", a.name, err)
		}
		if n == 0 && a.value != &f.MinProfit && strings.TrimSpace(a.text) != "" {
			return fmt.Errorf("%s must be positive. Leave it blank for no limit.", a.name)
		}
		*a.value, *a.unit = n, u
	}
	return nil
}

func (s *finderView) targetText() string {
	value, unit, err := readCurrency(s.minimum)
	if err != nil {
		return "Check minimum profit"
	}
	if value == 0 {
		return "No flat minimum · " + s.roi + "%"
	}
	return amountText(value, s.filters.Units.Unit(unit)) + " · " + s.roi + "%"
}

func (s *finderView) budgetRows(redraw func()) []formRow {
	selected := s.filters.Units.Unit("")
	var bs []formButton
	for i, unit := range unitOrder {
		bs = append(bs, formButton{[]string{"Divine", "Exalted", "Chaos"}[i], func() {
			s.filters.Units.Default = unit
			if unit == price.UnitDivine {
				s.filters.Units.Default = ""
			}
			redraw()
		}, selected == unit})
	}
	return []formRow{
		buttons(bs...),
		field("Budget per deal · buy + craft ("+shortUnit(selected)+")", &s.budget, "No limit"),
		buttons(
			formButton{"Standard", func() { s.minimum, s.roi, s.order = "1", "25", "Profit"; redraw() }, s.minimum == "1" && s.roi == "25"},
			formButton{"High return", func() { s.minimum, s.roi, s.order = "0", "100", "ROI"; redraw() }, s.minimum == "0" && s.roi == "100"},
		),
		fact("Profit targets", s.targetText()),
	}
}

// Use the report's exchange snapshot even if a different league or currency
// is being edited in the next search.
type profitMoney struct {
	unit price.Unit
	rate float64
}

func (s *finderView) money() profitMoney {
	return reportMoney(s.report, s.applied.Units.Unit(""))
}
func reportMoney(r *profit.Report, unit price.Unit) profitMoney {
	if r != nil {
		if a, ok := r.Rates.FromDivine(1, unit); ok && finite(a.Value) && a.Value > 0 {
			return profitMoney{unit, a.Value}
		}
	}
	return profitMoney{price.UnitDivine, 1}
}

func (m profitMoney) amount(v float64) string {
	return fmtNum(v*m.rate, 4) + " " + shortUnit(m.unit)
}

func (m profitMoney) gain(v float64) string {
	if v < 0 {
		return "−" + m.amount(-v)
	}
	return "+" + m.amount(v)
}

func (m profitMoney) ceiling(v float64) string {
	if v <= 0 {
		return "No room to buy"
	}
	// Round down after conversion so the displayed price still fits.
	n := v * m.rate
	scale := math.Pow10(3 - int(math.Floor(math.Log10(n))))
	limited := math.Floor(n*scale) / scale
	if limited/m.rate > v {
		limited -= 1 / scale
	}
	return fmtNum(limited, 4) + " " + shortUnit(m.unit)
}

func (s *finderView) appliedLimits() profit.Filters {
	f, _ := s.applied.Divines(s.report.Rates) // validated before the first offer was read
	return f
}

func (vm *viewModel) openBudgetSearch(f profit.Filters) {
	s := &vm.desk.finder
	url, err := (profit.Probe{Criteria: f.Criteria, Band: s.band}).PurchaseURL(s.league, f, vm.costRates(s.league))
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	vm.browseProfit(url)
}

// Preserve the entered denominations when saving a deal. A tighter limit
// supplied by another preset stays explicit in divine.
func (s *finderView) forEditing(st profit.Strategy) profit.Strategy {
	applied, limits, f := s.applied, s.appliedLimits(), &st.Filters
	f.Units.Default = applied.Units.Default
	restore := func(value *float64, unit *price.Unit, converted, original float64, originalUnit price.Unit) {
		if *value == converted {
			*value, *unit = original, originalUnit
		} else if *value > 0 && f.Units.Default != "" {
			*unit = price.UnitDivine
		}
	}
	restore(&f.Budget, &f.Units.Budget, limits.Budget, applied.Budget, applied.Units.Budget)
	restore(&f.MaxBuy, &f.Units.MaxBuy, limits.MaxBuy, applied.MaxBuy, applied.Units.MaxBuy)
	restore(&f.MaxCraft, &f.Units.MaxCraft, limits.MaxCraft, applied.MaxCraft, applied.Units.MaxCraft)
	restore(&f.MinProfit, &f.Units.MinProfit, limits.MinProfit, applied.MinProfit, applied.Units.MinProfit)
	return st
}
