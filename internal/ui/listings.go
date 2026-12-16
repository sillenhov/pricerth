package ui

import (
	"math"
	"slices"
	"sort"
	"time"

	"pricerth/internal/price"
)

// The Listings panel (overlay spec §7.1). Pure; no GTK.

// Listing groups, in this order.
const (
	groupSame    = "Similar strength"
	groupBetter  = "Stronger"
	groupClose   = "Slightly weaker"
	groupWorse   = "Weaker"
	groupLeftOut = "Left out"
)

// The closest strength comes first. The summary and the expanded panel
// must use the same groups so a player can follow an ask to its listing.
var strengthOrder = []string{groupSame, groupBetter, groupClose, groupWorse}

func strengthGroup(s price.Standing) string {
	switch s {
	case price.StandingSame:
		return groupSame
	case price.StandingBetter:
		return groupBetter
	case price.StandingClose:
		return groupClose
	case price.StandingWorse:
		return groupWorse
	}
	return ""
}

// maxVisibleLines is how many lines (rows and group headings, 26 px each)
// the panel shows before it scrolls.
const (
	maxVisibleLines = 12
	listingLinePx   = 26
)

// listingRowView is one listing row.
type listingRowView struct {
	Entry   int    // index into the panel's listings (vm.panelListings)
	Price   string // "7", "0.65", "–"
	Unit    string // "div", "per ex"
	Gap     string // the largest difference from yours, a left-out reason, or "stock 1,200"
	Match   string // "61%"
	Age     string // "14 h"
	Sets    bool   // the price to beat: a Brass bar at the left edge
	Stuck   bool   // age in Bone, "unsold" after it
	LeftOut bool   // Ash throughout
	HasItem bool   // hovering shows the comparison tooltip
}

// listingLine is a group heading (Heading set) or a row.
type listingLine struct {
	Heading string
	Count   int
	Row     listingRowView
}

// panelListings are the listings the panel shows: the result's compared
// listings, else the headline source's entries (trade, then the bulk
// exchange), also while the check runs. bulk is set for exchange offers.
func (vm *viewModel) panelListings() (entries []price.Listing, bulk bool) {
	entries, bulk = vm.marketListings()
	if vm.res != nil && vm.res.OwnListing != nil {
		entries = append(slices.Clip(entries), *vm.res.OwnListing)
	}
	return entries, bulk
}

func (vm *viewModel) marketListings() ([]price.Listing, bool) {
	if vm.res != nil && len(vm.res.Compared) > 0 {
		return vm.res.Compared, false
	}
	for _, name := range []string{price.SourceTrade, price.SourceExchange} {
		if s, ok := vm.source(name); ok && len(s.Entries) > 0 {
			return s.Entries, name == price.SourceExchange
		}
	}
	return nil, false
}

// grouped reports whether any listing carries a standing (else the panel
// shows plain rows).
func grouped(entries []price.Listing) bool {
	for _, l := range entries {
		if l.Standing != price.StandingNone {
			return true
		}
	}
	return false
}

// listingCount is the number shown on the Listings action: the listings in
// the panel that are not left out (all of them when every one is).
func (vm *viewModel) listingCount() int {
	entries, _ := vm.panelListings()
	g := grouped(entries)
	n := 0
	for _, l := range entries {
		if out, _ := vm.isLeftOut(l, g); !out {
			n++
		}
	}
	if n == 0 {
		return len(entries)
	}
	return n
}

// comparison is a listing's comparison with yours: the estimator's, else one
// made now (today's results), else none.
func (vm *viewModel) comparison(l price.Listing) (price.Comparison, bool) {
	if l.Cmp != nil {
		return *l.Cmp, true
	}
	if vm.res == nil || vm.res.Mine == nil || l.Item == nil {
		return price.Comparison{}, false
	}
	cmp := vm.cmp
	if cmp == nil {
		cmp = price.Compare
	}
	return cmp(vm.res.Mine, l.Item), true
}

// isLeftOut is leftOut, also catching listings without the estimator's
// comparison that turn out not to be comparable when compared now (in a
// grouped result too).
func (vm *viewModel) isLeftOut(l price.Listing, grouped bool) (bool, string) {
	if out, why := leftOut(l, grouped); out {
		return out, why
	}
	if l.Cmp == nil {
		if c, ok := vm.comparison(l); ok && c.Incomparable {
			return true, reasonIncomparable
		}
	}
	return false, ""
}

// cheaper orders divine values cheapest first, a missing one (0) last.
func cheaper(a, b float64) bool {
	if (a == 0) != (b == 0) {
		return b == 0
	}
	return a < b
}

// sortListings sorts cheapest first by divine value; listings without one
// last; stable.
func sortListings(l []price.Listing) {
	sort.SliceStable(l, func(i, j int) bool { return cheaper(l[i].Divine, l[j].Divine) })
}

// listingLines are the panel's lines in display order.
func (vm *viewModel) listingLines(now time.Time) []listingLine {
	entries, bulk := vm.panelListings()
	if len(entries) == 0 {
		return nil
	}
	g := grouped(entries)
	type item struct {
		idx int
		l   price.Listing
		why string
	}
	var tablets askTable
	if g && vm.res.Mine != nil && vm.res.Mine.Uses > 0 {
		tablets = vm.askTable(vm.comparedListings())
	}
	buckets := map[string][]item{}
	for i, l := range entries {
		out, why := vm.isLeftOut(l, g)
		key := ""
		switch {
		case out:
			key = groupLeftOut
		case !g:
			key = ""
		case tablets.byUses != nil && l.Item != nil && tablets.byUses[l.Item.Uses] != "":
			key = tablets.byUses[l.Item.Uses]
		default:
			key = strengthGroup(l.Standing)
		}
		buckets[key] = append(buckets[key], item{i, l, why})
	}
	var order []string
	if tablets.byUses != nil {
		for _, row := range tablets.Rows {
			order = append(order, row.Label)
		}
	}
	order = append(order, strengthOrder...)
	order = append(order, groupLeftOut)
	if !g {
		order = []string{"", groupLeftOut}
	}
	var lines []listingLine
	for _, key := range order {
		items := buckets[key]
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool { return cheaper(items[i].l.Divine, items[j].l.Divine) })
		if g || key == groupLeftOut {
			lines = append(lines, listingLine{Heading: key, Count: len(items)})
		}
		for _, it := range items {
			lines = append(lines, listingLine{Row: vm.listingRow(it.idx, it.l, it.why, bulk, now)})
		}
	}
	return lines
}

func (vm *viewModel) listingRow(idx int, l price.Listing, why string, bulk bool, now time.Time) listingRowView {
	r := listingRowView{Entry: idx, Price: "–", Sets: l.Sets, Stuck: l.Stuck, LeftOut: why != "", HasItem: l.Item != nil}
	if m, ok := vm.listingMoney(l); ok {
		r.Price, r.Unit = m.Num, m.unitShort()
	} else if l.Status == price.ListingOwn {
		r.Price, r.Unit = fmtNum(l.Amount, sigQuoted), l.Currency
	}
	if bulk {
		switch {
		case why != "": // a left-out offer says why, not its stock
			r.Gap = why
		case l.Stock > 0:
			r.Gap = "stock " + count(l.Stock)
		}
		return r
	}
	r.Gap = l.Gap
	if why != "" {
		r.Gap = why
	}
	if c, ok := vm.comparison(l); ok && why != reasonIncomparable && l.Status != price.ListingOwn {
		// A listing that cannot be compared has no match.
		r.Match = percentNarrow(c.Match)
	}
	if !l.Indexed.IsZero() {
		r.Age = ageShort(now.Sub(l.Indexed))
	}
	if r.LeftOut {
		r.Stuck, r.Sets = l.Status == price.ListingOwn && l.Stuck, false
	}
	return r
}

// moreBelow counts listing rows below the visible lines, skipping group headings.
func moreBelow(lines []listingLine, first, visible int) int {
	first = max(first, 0)
	if first+visible >= len(lines) {
		return 0
	}
	n := 0
	for i := first + visible; i < len(lines); i++ {
		if lines[i].Heading == "" {
			n++
		}
	}
	return n
}

// topLine is the first line at the top of the scrolled list, from the
// scroll position in px.
func topLine(px float64) int { return int(math.Round(px / listingLinePx)) }

// moreBelowText is "{n} more below", "" for none.
func moreBelowText(n int) string {
	if n <= 0 {
		return ""
	}
	return count(n) + " more below"
}

// rowByNumber is the n-th listing row (1-based) in panel order.
func rowByNumber(lines []listingLine, n int) (listingRowView, bool) {
	k := 0
	for _, l := range lines {
		if l.Heading != "" {
			continue
		}
		if k++; k == n {
			return l.Row, true
		}
	}
	return listingRowView{}, false
}
