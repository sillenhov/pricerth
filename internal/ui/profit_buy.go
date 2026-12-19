package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/price"
	"pricerth/internal/profit"
	"pricerth/internal/travel"
)

func travelHelper() travel.Helper { return travel.Helper(filepath.Dir(config.Path())) }

func (vm *viewModel) travelSettings() []formRow {
	h := travelHelper()
	out := []formRow{heading("Profit Maker · travel to hideout")}
	if !h.Ready() {
		return append(out, hint("Optional Chrome helper. Press Travel to Hideout on an item to use the official trade button once. You still buy in game."),
			buttons(button("Prepare Chrome helper", func() {
				if err := h.Prepare(); err != nil {
					vm.desk.problem = err.Error()
				}
				vm.redraw()
			})))
	}
	return append(out, hint("In Chrome, open chrome://extensions and enable Developer mode. Choose Load unpacked and select this folder."),
		hint(h.Folder()), hint("Sign in to the English trade site in your default Chrome profile. After updating the files, reload Pricerth Travel in Chrome."),
		buttons(button("Update helper files", func() {
			if err := h.Prepare(); err != nil {
				vm.desk.problem = err.Error()
			} else {
				vm.desk.settings.notice = "Reload Pricerth Travel in Chrome."
			}
			vm.redraw()
		}), button("Turn off one-click travel", func() {
			if err := h.Disable(); err != nil {
				vm.desk.problem = err.Error()
			} else {
				vm.desk.settings.notice = "One-click travel off. You can remove Pricerth Travel in Chrome."
			}
			vm.redraw()
		})))
}

func originalAsk(l price.Listing, money profitMoney) string {
	if l.Amount > 0 && slices.Contains(unitOrder, price.Unit(l.Currency)) {
		return amountText(l.Amount, price.Unit(l.Currency))
	}
	return money.amount(l.Divine)
}

// Capture the report and listing when painting the button. An expired
// price, changed spend limit or replaced report must never trigger travel.
func (vm *viewModel) buyButton(r *profit.Report, l price.Listing, label string) formButton {
	helper := travelHelper()
	direct := helper.Ready() && !vm.practice
	action := "Open on trade"
	if direct {
		action = "Travel to Hideout"
	}
	if label != "" {
		action += " · " + label
	}
	return button(action+" ↗", func() {
		s := &vm.desk.finder
		if s.report != r || expired(r) || vm.desk.job != "" || vm.practice || s.league != r.League {
			vm.desk.problem = "Check this listing again before travelling."
			vm.redraw()
			return
		}
		if s.quick.scanned {
			b, err := s.quick.amount()
			if err != nil || b.Value != s.applied.Budget || b.Unit != s.applied.Units.Default || s.quick.category != s.applied.Category {
				vm.desk.problem = "Scan again with the new budget or category."
				vm.redraw()
				return
			}
		}
		page := profit.BuyURL(r.League, l)
		if direct {
			now := time.Now()
			until := r.At.Add(price.ResultTTL)
			if !r.Expires.IsZero() && r.Expires.Before(until) {
				until = r.Expires
			}
			if link := helper.Link(page, l.ID, now, until); link != "" {
				page = link
			}
		}
		vm.browseProfit(page)
	})
}

func travelHint() formRow {
	if travelHelper().Ready() {
		return hint("Keep Chrome active and look for the highlighted offer. Verify the price and gold fee in game.")
	}
	return hint("Match the item and price, then choose Travel to Hideout on trade. One-click travel is in Settings → Pricing & crafts.")
}

func listingDetails(l price.Listing) string {
	x := l.Item
	var parts []string
	if x.ItemLevel > 0 {
		parts = append(parts, "Item level "+count(x.ItemLevel))
	}
	if x.Quality > 0 {
		parts = append(parts, count(x.Quality)+"% quality")
	}
	if x.Sockets > 0 {
		parts = append(parts, plural(x.Sockets, "socket", "sockets"))
	}
	if x.Corrupted {
		parts = append(parts, "Corrupted")
	}
	if len(x.Mods) > 0 {
		parts = append(parts, x.Mods[0].Text)
	}
	return strings.Join(parts, " · ")
}

// Keep immediately purchasable items together. The ranked order within
// each list is preserved even if an exchange estimate has a larger margin.
func (vm *viewModel) profitRanking(all []quickDeal, money profitMoney) ([]formRow, []quickDeal) {
	q := &vm.desk.finder.quick
	var items, other []quickDeal
	for _, o := range all {
		if len(o.Buy) > 0 {
			items = append(items, o)
		} else {
			other = append(other, o)
		}
	}
	var rows []formRow
	showOther := len(items) == 0 || q.other && len(other) > 0
	options := items
	if showOther {
		options = other
	}
	if q.index < 0 || q.index >= len(options) {
		q.index = 0
	}
	if len(items) > 0 && len(other) > 0 {
		tab := func(text string, other bool) formButton {
			return formButton{text, func() {
				if showOther != other {
					q.other, q.index = other, 0
					vm.redraw()
				}
			}, showOther == other}
		}
		rows = append(rows, buttons(tab("Items to buy · "+count(len(items)), false), tab("Other deals · "+count(len(other)), true)))
	} else if showOther {
		rows = append(rows, hint("No qualifying instant buyouts. Check these alternatives separately."), heading("Other deals · highest profit first"))
	} else {
		rows = append(rows, heading("Items to buy · highest profit first"))
	}
	const page = 3
	start := q.index / page * page
	end := min(start+page, len(options))
	for i := start; i < end; i++ {
		o := options[i]
		selectDeal := func() { q.index = i; vm.redraw() }
		if len(o.Buy) == 0 {
			name := fmt.Sprintf("%d. %s · Spend %s · %s", i+1, o.Name, money.amount(o.Spend), money.gain(o.Gain))
			rows = append(rows, buttons(formButton{name, selectDeal, i == q.index}))
			continue
		}
		l := o.Buy[0].listing()
		ask := originalAsk(l, money)
		name := o.Name
		if len(o.Buy) > 1 {
			ask = money.amount(o.Spend) + " for all"
		} else if l.Item.ItemLevel > 0 {
			name += " · Item level " + count(l.Item.ItemLevel)
		}
		row := summaryTile(l.Item, "Buy "+ask+"     ·     Est. profit "+money.gain(o.Gain))
		t := &row.tiles[0]
		t.title = fmt.Sprintf("#%d   %s", i+1, name)
		t.active, t.press = i == q.index, selectDeal
		rows = append(rows, row)
	}
	if len(options) > page {
		var nav []formButton
		if start > 0 {
			nav = append(nav, button("‹ Previous", func() { q.index = start - page; vm.redraw() }))
		}
		if end < len(options) {
			nav = append(nav, button("Next "+count(min(page, len(options)-end))+" ›", func() { q.index = end; vm.redraw() }))
		}
		rows = append(rows, buttons(nav...))
	}
	return rows, options
}
