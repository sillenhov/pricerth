package ui

import (
	"encoding/json"
	"os"
	"slices"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/profit"
)

// Store the ranked deals once. Re-ranking after discarding listing IDs
// would merge distinct offers and lose the individual recipe purchases.
type quickScan struct {
	At        time.Time
	League    string
	Budget    price.Amount
	Category  profit.Category
	Rates     price.Rates
	Partial   bool
	Deals     []quickDeal
	ForgeNote string `json:",omitempty"`
}

type quickDeal struct {
	Name        string
	Spend, Gain float64
	Market      *profit.MarketLead `json:",omitempty"`
	Buy         []quickAsk         `json:",omitempty"`
	Listing     *quickCraft        `json:",omitempty"`
	// Live actions require the original, in-memory report.
	live *profit.Opportunity
}

// Explicit allowlist. No seller, trade ID, search URL or raw item copy.
type quickAsk struct {
	Item           *price.ItemSummary
	Amount, Divine float64
	Currency       string
	Stack          int
}

func scanAsk(l price.Listing) quickAsk {
	return quickAsk{l.Item, l.Amount, l.Divine, l.Currency, l.Stack}
}

func (a quickAsk) listing() price.Listing {
	return price.Listing{Item: a.Item, Amount: a.Amount, Divine: a.Divine, Currency: a.Currency, Stack: a.Stack}
}

type quickCraft struct {
	Ask                 quickAsk
	Steps               []profit.Step
	Quote               profit.Quote
	Conditional, Random bool
}

func summarizeScan(r *profit.Report, b price.Amount, cat profit.Category) *quickScan {
	scan := &quickScan{At: r.At, League: r.League, Budget: b, Category: cat, Rates: r.Rates, Partial: r.Partial || r.Coverage.Incomplete()}
	for _, o := range r.Ranked(b) {
		d := quickDeal{Name: o.Name, Spend: o.Spend, Gain: o.Gain, Market: o.Market, live: &o}
		for _, l := range o.Buy {
			d.Buy = append(d.Buy, scanAsk(l))
		}
		if c := o.Listing; c != nil {
			d.Listing = &quickCraft{scanAsk(c.Offer.Listing), c.Steps, c.Quote, c.Conditional(), c.Paths() > 1}
		}
		scan.Deals = append(scan.Deals, d)
	}
	for _, lead := range r.Markets.Leads {
		if lead.Forge != nil && lead.CheckedAsks && !slices.ContainsFunc(scan.Deals, func(d quickDeal) bool {
			return d.Market != nil && d.Market.Forge != nil && d.Name == lead.Buy
		}) {
			scan.ForgeNote = lead.Buy + " skipped. No base passed the roll, item level and resale checks."
			break
		}
	}
	return scan
}

func (vm *viewModel) cacheProfit() bool {
	return vm.sessions.store.Dir != "" && !vm.practice && !vm.offerCopy && !vm.desk.noHistory
}

func (vm *viewModel) loadProfitScan() *quickScan {
	if !vm.cacheProfit() {
		return nil
	}
	b, err := os.ReadFile(vm.sessions.store.ProfitScanPath())
	var saved quickScan
	if err != nil || json.Unmarshal(b, &saved) != nil || saved.At.IsZero() || saved.League == "" ||
		!saved.Category.Valid() || saved.Budget.Value <= 0 || !slices.Contains(unitOrder, saved.Budget.Unit) {
		return nil
	}
	if league := vm.desk.finder.league; league != "" && league != saved.League {
		return nil
	}
	for _, d := range saved.Deals {
		if (d.Listing == nil) == (d.Market == nil) || d.Listing != nil && d.Listing.Ask.Item == nil ||
			slices.ContainsFunc(d.Buy, func(a quickAsk) bool { return a.Item == nil }) {
			return nil
		}
	}
	// Older scans copied a recipe-wide margin to every cheap base. Keep
	// unrelated results, but never offer those purchases after restart.
	before := len(saved.Deals)
	saved.Deals = slices.DeleteFunc(saved.Deals, func(d quickDeal) bool {
		if d.Market == nil || d.Market.Forge == nil {
			return false
		}
		e := d.Market.Forge.Evidence
		return len(d.Buy) != 1 || !d.Market.CheckedAsks || !e.Supported()
	})
	if len(saved.Deals) < before {
		saved.ForgeNote = "Older Runeforging estimates hidden. Scan again to compare rolls."
	}
	return &saved
}

func (vm *viewModel) saveProfitScan() {
	if !vm.cacheProfit() {
		return
	}
	if err := vm.sessions.store.SaveProfitScan(vm.desk.finder.quick.last); err != nil {
		vm.desk.problem = "Could not save this scan. Results are available in this window."
		return
	}
	for other := range vm.links {
		if other != vm && other.sessions.store.Dir == vm.sessions.store.Dir && other.desk.finder.initialized && other.cacheProfit() {
			if scan := other.loadProfitScan(); scan != nil {
				other.replaceSavedScan(scan)
			}
		}
	}
}

func (vm *viewModel) replaceSavedScan(scan *quickScan) {
	s := &vm.desk.finder
	if s.quick.scanned {
		s.clearResults()
	}
	s.quick.last, s.quick.index, s.quick.other = scan, 0, false
	vm.redraw()
}

func (vm *viewModel) clearProfitScan() error {
	store := vm.sessions.store
	if store.Dir != "" {
		if err := os.Remove(store.ProfitScanPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	vm.replaceSavedScan(nil)
	for other := range vm.links {
		if other != vm && store.Dir != "" && other.sessions.store.Dir == store.Dir {
			other.replaceSavedScan(nil)
		}
	}
	return nil
}

// A successful search with zero opportunities is a result. A failed
// request without usable quotes must leave the last result intact.
func (vm *viewModel) finishQuickScan(r profit.Report, f profit.Filters) bool {
	s := &vm.desk.finder
	s.preview = nil
	scan := summarizeScan(&r, price.Amount{Value: f.Budget, Unit: f.Units.Default}, f.Category)
	if len(scan.Deals) == 0 {
		reason := r.Coverage.Problem
		if reason == "" {
			reason = r.Markets.Problem
		}
		if reason != "" {
			if s.quick.last != nil {
				reason = "Previous scan kept. " + reason
			}
			vm.desk.problem = reason
			return false
		}
	}
	s.selected, s.applied, s.league = nil, f, r.League
	vm.showOffers(r)
	s.quick.index, s.quick.other, s.quick.scanned, s.quick.last = 0, false, true, scan
	vm.saveProfitScan()
	return true
}
