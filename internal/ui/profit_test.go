package ui

import (
	"pricerth/internal/profit"
	"pricerth/internal/trade"
	"slices"
	"testing"
)

func TestProfitNavigation(t *testing.T) {
	for _, home := range []bool{false, true} {
		vm := newViewModel(nil, "League")
		vm.home = home
		vm.redraw = func() {}
		if !slices.Contains(vm.deskPages(), profitPage) {
			t.Fatal("missing Profit Maker")
		}
		vm.changePage(profitPage)
		left, right := vm.deskRows()
		if len(left) < 6 || len(right) == 0 {
			t.Fatal("missing search")
		}
		s := &vm.desk.finder
		s.target = "Assassin Garb"
		s.totals = "Elemental resistance=60, Energy shield=300"
		f, e := s.resolve()
		if e != nil || f.MinProfit != 1 || f.MinROI != .25 || f.Class != "Body Armours" || f.Base != s.target || f.Totals[trade.PseudoEleRes] != 60 || f.Totals["Energy Shield"] != 300 {
			t.Fatal(f, e)
		}
		s.preset(profit.Slam)
		s.target = "Helmets"
		s.roi = "50"
		s.minimum = ".1"
		s.prefix = "2"
		f, e = s.resolve()
		if e != nil || !f.Slams || f.Runes || f.Prefixes != 2 || f.MinProfit != .1 || f.MinROI != .5 || f.Base != "" {
			t.Fatal(f, e)
		}
		s.minimum = "NaN"
		if _, e = s.resolve(); e == nil {
			t.Fatal("bad threshold")
		}
	}
}
