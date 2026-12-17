package ui

import (
	"fmt"
	"slices"
	"time"

	"pricerth/config"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

func (vm *viewModel) revalueInventory() {
	v := &vm.desk.inventory
	lib := vm.desk.projects.library
	cfg, err := config.Load()
	if err != nil || !config.Enabled(cfg.History) || vm.desk.noHistory {
		vm.desk.problem = "Enable history to use local estimates."
		vm.redraw()
		return
	}
	items := map[string]*parser.Item{}
	for _, h := range lib.Owned {
		if h.League == v.league && h.Item != nil {
			items[h.Key()] = h.Item
		}
	}
	now := time.Now()
	marks, err := price.LocalQuotes(config.CacheDir(), v.league, items, now)
	if err != nil {
		vm.inventoryCommit(lib, err, "")
		return
	}
	watches, err := vm.sessions.store.Watches()
	if err != nil {
		vm.inventoryCommit(lib, err, "")
		return
	}
	lib.Owned = slices.Clone(lib.Owned)
	n := 0
	for i := range lib.Owned {
		h := &lib.Owned[i]
		if h.League != v.league {
			continue
		}
		m := marks[h.Key()]
		if h.Item == nil {
			for _, w := range watches.Rules {
				if w.League != h.League || w.Name != h.Name || !w.UsesExchange() || len(w.Basket) != 0 || len(w.Recent) == 0 || w.Problem != "" {
					continue
				}
				p := w.Recent[0]
				if p.At.After(m.At) && !p.At.After(now) && now.Sub(p.At) <= time.Hour {
					m.At, m.Divine = p.At, p.Price/float64(w.Quantity)
				}
			}
		}
		if m.At.After(h.Quoted) && m.Divine > 0 {
			h.Unit, h.Quoted, h.Check = m.Divine, m.At.UTC(), nil
			n++
		}
	}
	if n == 0 {
		v.message = "No newer supported local prices. Check an item or refresh material watches first."
		vm.redraw()
		return
	}
	vm.inventoryCommit(lib, nil, "Updated "+plural(n, "holding", "holdings")+" from local prices.")
}

func (vm *viewModel) changeInValue(s project.CraftSession) []formRow {
	cfg, err := config.Load()
	if err != nil || !config.Enabled(cfg.History) || vm.desk.noHistory {
		return []formRow{hint("Local price history is disabled.")}
	}
	if vm.res == nil || s.Start == nil || len(s.History) == 0 {
		return nil
	}
	now := time.Now()
	first := &price.Result{Item: s.Start, League: s.League}
	from, err := first.Trends(config.CacheDir(), now, cfg.HistoryDays)
	if err != nil {
		return []formRow{warning(err.Error())}
	}
	to, err := vm.res.Trends(config.CacheDir(), now, cfg.HistoryDays)
	if err != nil {
		return []formRow{warning(err.Error())}
	}
	a, b, market, paired := from.CraftMovement(to, s.CreatedAt, s.History[0].At, s.History[len(s.History)-1].At)
	if a.At.IsZero() || b.At.IsZero() {
		return []formRow{hint("Need two standard price checks, one near project start and one for the resulting item. Missing or expired prices stay unknown.")}
	}
	rows := []formRow{fact("Start · "+a.At.Local().Format("2 Jan 15:04"), sessionAmount(a.Divine)), fact("Result · "+b.At.Local().Format("2 Jan 15:04"), sessionAmount(b.Divine))}
	change := b.Divine - a.Divine
	if paired {
		rows = append(rows, fact("Market movement · estimate", fmt.Sprintf("%+.4g div", market)), fact("Rolls and other differences", fmt.Sprintf("%+.4g div", change-market)), hint("Market movement applies the change in the same search’s median to the starting estimate. The remainder includes model and seller differences."))
	} else {
		rows = append(rows, hint("The market and roll effects cannot be separated from these checks."))
	}
	if paid, known := s.Spent(); known {
		rows = append(rows, fact("Confirmed costs", sessionAmount(paid)), fact("Estimated change after costs", fmt.Sprintf("%+.4g div", change-paid)), hint("This is an estimate based on asking prices. A sale has not been recorded."))
	} else {
		rows = append(rows, hint("Fill in missing step costs to calculate net change."))
	}
	return rows
}
