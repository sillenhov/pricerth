package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// The overlay is rendered from a viewModel. Everything in this file is pure (no
// GTK) so it can be unit-tested.

// rowStatus is the state of one source row.
type rowStatus int

const (
	rowOK     rowStatus = iota // estimate available
	rowEmpty                   // source answered but had no price
	rowFailed                  // source returned an error
)

// sourceRow is one per-source line in the overlay.
type sourceRow struct {
	Source     string // price.Source* constant (or whatever the backend sent)
	Label      string // display name
	Status     rowStatus
	Price      string // "1.50 divine", "—"
	Detail     string // "14/63 listings", "no price", or a short error ("rate limited, retry in 40s")
	Note       string // the source's note, shown in full on its own wrapped line under the row
	Confidence price.Confidence
	Tooltip    string // range or full error text
}

// viewModel is everything the overlay shows.
type viewModel struct {
	// Header
	Title    string // item name, or "pricerth" for errors
	Subtitle string // base type / class line
	Rarity   parser.Rarity
	Flags    []string // "Corrupted", "Mirrored", ...

	// Progress
	Rows  []sourceRow
	Done  bool // final result arrived (or the check failed)
	Error string

	// Final result
	Headline   price.Amount
	PerUnit    string // "≈ 228 per exalted" for very cheap items, else ""
	Summary    string // "0.80–2.10 divine · 14 listings" or "via poe.ninja"
	Confidence price.Confidence
	Warnings   []string
	TradeURL   string

	// Units: Unit is the display unit (set with the final result); Rates convert
	// between units (zero = no switching).
	Unit  price.Unit
	Rates price.Rates

	// Listings behind the estimate (primary source), shown on demand.
	ListingsOpen bool
	entries      []price.Listing
	mine         *price.ItemSummary // the user's item, for the listing tooltips

	// Footer
	League string

	item *parser.Item  // for the subtitle once the headline is known
	res  *price.Result // the final result, in its original units
}

// newViewModel returns the initial "checking…" state for item.
func newViewModel(item *parser.Item, league string) *viewModel {
	vm := &viewModel{League: league}
	if item == nil {
		vm.Title = "pricerth"
		return vm
	}
	vm.item = item
	vm.Title = item.DisplayName()
	if vm.Title == "" {
		vm.Title = "Unknown item"
	}
	vm.Rarity = item.Rarity
	vm.Subtitle = itemSubtitle(item, price.Amount{})
	vm.Flags = itemFlags(item)
	return vm
}

// errorViewModel is the state for ShowError.
func errorViewModel(err error, league string) *viewModel {
	vm := &viewModel{Title: "pricerth", Done: true, League: league}
	if err == nil {
		vm.Error = "unknown error"
	} else {
		vm.Error = err.Error()
	}
	return vm
}

// applyUpdate adds or replaces the row for u's source.
func (vm *viewModel) applyUpdate(u price.Update) {
	vm.Rows = upsertRow(vm.Rows, rowFor(u.Source))
}

// applyFinal records the combined result. res == nil means the price check
// ended without a result.
func (vm *viewModel) applyFinal(res *price.Result) {
	vm.Done = true
	if res == nil {
		vm.Error = "price check ended without a result"
		return
	}
	for _, s := range res.Sources {
		vm.Rows = upsertRow(vm.Rows, rowFor(s))
	}
	vm.res = res
	vm.Rates = res.Rates
	vm.Unit = res.Headline.Unit
	vm.entries = primaryEntries(res.Sources)
	vm.mine = res.Mine
	vm.Confidence = res.Confidence
	vm.refresh()
	vm.Warnings = append([]string(nil), res.Warnings...)
	vm.TradeURL = res.TradeURL
	if vm.TradeURL == "" {
		// Fall back to a trade source's own search page.
		for _, s := range res.Sources {
			if (s.Source == price.SourceTrade || s.Source == price.SourceExchange) &&
				strings.HasPrefix(s.URL, "https://www.pathofexile.com/trade2/") {
				vm.TradeURL = s.URL
				break
			}
		}
	}
}

// refresh recomputes every displayed amount from the final result in the
// display unit.
func (vm *viewModel) refresh() {
	res := vm.res
	if res == nil {
		return
	}
	conv := func(a price.Amount) price.Amount {
		if vm.Unit == "" {
			return a
		}
		out, _ := vm.Rates.Convert(a, vm.Unit)
		return out
	}
	shown := *res
	shown.Headline, shown.Low, shown.High = conv(res.Headline), conv(res.Low), conv(res.High)
	vm.Headline = shown.Headline
	vm.PerUnit = perUnitText(shown.Headline)
	vm.Summary = summaryLine(&shown)
	if vm.item != nil {
		vm.Subtitle = itemSubtitle(vm.item, shown.Headline)
	}
	for _, s := range res.Sources {
		s.Estimate, s.Low, s.High = conv(s.Estimate), conv(s.Low), conv(s.High)
		vm.Rows = upsertRow(vm.Rows, rowFor(s))
	}
}

// setUnit switches the display unit. It returns false (changing nothing) when
// there is no final result, no rates, the unit is already shown, or the
// headline cannot be converted.
func (vm *viewModel) setUnit(u price.Unit) bool {
	if vm.res == nil || vm.Error != "" || u == "" || u == vm.Unit || vm.res.Headline.IsZero() {
		return false
	}
	if _, ok := vm.Rates.Convert(vm.res.Headline, u); !ok || vm.Rates == (price.Rates{}) {
		return false
	}
	vm.Unit = u
	vm.refresh()
	return true
}

// equivalents is a in the other two units, in the order exalted, chaos, divine.
// Units without a rate are left out; nil when nothing converts.
func equivalents(a price.Amount, r price.Rates) []price.Amount {
	var out []price.Amount
	for _, u := range []price.Unit{price.UnitExalted, price.UnitChaos, price.UnitDivine} {
		if u == a.Unit {
			continue
		}
		if c, ok := r.Convert(a, u); ok {
			out = append(out, c)
		}
	}
	return out
}

// ---- listings ----

// maxListingRows bounds the listings shown.
const maxListingRows = 20

// listingRow is one line of the listings view.
type listingRow struct {
	Value      string
	Match      string // "92%"; "" without a comparison
	MatchClass string // "high" (>= 80), "mid" (50-79), "low"; "" without a comparison
	Arrow      string // "▲" better than yours, "▼" worse, "=" about even
	ArrowClass string // "better", "worse" or ""
	Age        string
	Stock      string // bulk exchange offers: "1,200 in stock"
	Tag        string
	Dim        bool
	Strike     bool
}

// listingHeader is the dim header above the listing rows.
func listingHeader() []string { return []string{"price", "match", "age"} }

// listingHeaderFor is the header for these entries: bulk-exchange offers
// (they carry a stock) show "stock" in place of "match".
func listingHeaderFor(entries []price.Listing) []string {
	for _, e := range entries {
		if e.Stock > 0 {
			return []string{"price", "stock", "age"}
		}
	}
	return listingHeader()
}

// verdictCounts is how the used listings with an item compare with mine.
type verdictCounts struct {
	better, worse, even int
	first, last         *price.Listing // cheapest and dearest counted (entries are cheapest first)
}

func (c verdictCounts) total() int { return c.better + c.worse + c.even }

// lean is +1 when at least 75 % are better, -1 when at least 75 % are worse,
// else 0 (also with fewer than 3 listings counted).
func (c verdictCounts) lean() int {
	n := c.total()
	switch {
	case n < 3:
		return 0
	case c.better*4 >= n*3:
		return 1
	case c.worse*4 >= n*3:
		return -1
	}
	return 0
}

// countVerdict counts the ListingUsed entries that have an item (bait, dup and
// above rows are excluded). Zero counts without mine.
func countVerdict(entries []price.Listing, mine *price.ItemSummary, cmp compareFunc) verdictCounts {
	var c verdictCounts
	if mine == nil {
		return c
	}
	if cmp == nil {
		cmp = price.Compare
	}
	for i := range entries {
		e := &entries[i]
		if e.Status != price.ListingUsed || e.Item == nil {
			continue
		}
		cc := cmp(mine, e.Item)
		if cc.Incomparable {
			continue
		}
		switch cc.Direction() {
		case 1:
			c.better++
		case -1:
			c.worse++
		default:
			c.even++
		}
		if c.first == nil {
			c.first = e
		}
		c.last = e
	}
	return c
}

// listingVerdict summarises the used listings that have an item against
// mine: "vs yours: 7 ▲ better · 0 ▼ worse · 0 = even", plus " — yours likely
// under <cheapest>" / "over <dearest>" when at least 75 % are better / worse.
// "" without mine or with fewer than 3 such listings.
func listingVerdict(entries []price.Listing, mine *price.ItemSummary, cmp compareFunc, unit price.Unit, rates price.Rates) string {
	c := countVerdict(entries, mine, cmp)
	if c.total() < 3 {
		return ""
	}
	out := fmt.Sprintf("vs yours: %d ▲ better · %d ▼ worse · %d = even", c.better, c.worse, c.even)
	switch c.lean() {
	case 1:
		out += " — yours likely under " + listingValue(*c.first, unit, rates)
	case -1:
		out += " — yours likely over " + listingValue(*c.last, unit, rates)
	}
	return out
}

// verdictSummary is the one-line verdict shown under the headline, only when
// the listings lean 75 % one way: "most listings beat yours — likely under
// 2.00 divine" / "yours beats most listings — likely over 10.0 divine".
func verdictSummary(entries []price.Listing, mine *price.ItemSummary, cmp compareFunc, unit price.Unit, rates price.Rates) string {
	c := countVerdict(entries, mine, cmp)
	switch c.lean() {
	case 1:
		return "most listings beat yours — likely under " + listingValue(*c.first, unit, rates)
	case -1:
		return "yours beats most listings — likely over " + listingValue(*c.last, unit, rates)
	}
	return ""
}

// Approximate pixel heights of the listing grid, to tell how many rows fit in
// listingsMaxHeight without measuring.
const (
	listingRowPx  = 20
	listingHeadPx = 14
)

// hiddenRows is how many of n listing rows are below the fold of the
// scrolled list.
func hiddenRows(n int) int {
	fit := (listingsMaxHeight - listingHeadPx) / listingRowPx
	if n <= fit {
		return 0
	}
	return n - fit
}

func hiddenRowsText(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("scroll for %d more", n)
}

// matchClass is the colour class of a match fraction.
func matchClass(m float64) string {
	switch p := math.Round(m * 100); {
	case p >= 80:
		return "high"
	case p >= 50:
		return "mid"
	}
	return "low"
}

// primaryEntries are the listings of the primary source: trade, else exchange.
func primaryEntries(sources []price.SourceResult) []price.Listing {
	for _, name := range []string{price.SourceTrade, price.SourceExchange} {
		for _, s := range sources {
			if s.Source == name && len(s.Entries) > 0 {
				return s.Entries
			}
		}
	}
	return nil
}

func (vm *viewModel) hasListings() bool { return vm.Done && vm.Error == "" && len(vm.entries) > 0 }

// toggleListings flips the listings view; false when there is nothing to show.
func (vm *viewModel) toggleListings() bool {
	if !vm.hasListings() {
		return false
	}
	vm.ListingsOpen = !vm.ListingsOpen
	return true
}

func listingsToggleText(n int, open bool) string {
	if open {
		return fmt.Sprintf("Listings (%d) ▾", n)
	}
	return fmt.Sprintf("Listings (%d) ▸", n)
}

// ageText is a compact age: now, 12m, 3h, 2d.
func ageText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// plainNumber formats a listed amount without trailing zeros.
func plainNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// listingRows builds the listings view rows (at most maxListingRows) with
// values in unit. With mine and an entry Item, cmp (price.Compare when nil)
// gives the match % and the better/worse arrow.
func listingRows(entries []price.Listing, mine *price.ItemSummary, cmp compareFunc, unit price.Unit, rates price.Rates, now time.Time) []listingRow {
	if len(entries) > maxListingRows {
		entries = entries[:maxListingRows]
	}
	if cmp == nil {
		cmp = price.Compare
	}
	rows := make([]listingRow, 0, len(entries))
	for _, e := range entries {
		r := listingRow{Value: "—"}
		if e.Status != price.ListingUnpriced {
			r.Value = listingValue(e, unit, rates)
		}
		if !e.Indexed.IsZero() {
			r.Age = ageText(now.Sub(e.Indexed))
		}
		if e.Stock > 0 {
			r.Stock = thousands(int64(e.Stock)) + " in stock"
		}
		incomparable := e.Status == price.ListingIncomparable
		if mine != nil && e.Item != nil {
			c := cmp(mine, e.Item)
			incomparable = incomparable || c.Incomparable
			r.Match = fmt.Sprintf("%d%%", int(math.Round(c.Match*100)))
			r.MatchClass = matchClass(c.Match)
			switch c.Direction() {
			case 1:
				r.Arrow, r.ArrowClass = "▲", "better"
			case -1:
				r.Arrow, r.ArrowClass = "▼", "worse"
			default:
				r.Arrow = "="
			}
		}
		if incomparable {
			// Lacks a key mod of yours: not comparable, no direction.
			r.Match, r.MatchClass, r.Arrow, r.ArrowClass = "✗", "low", "", ""
			r.Dim, r.Tag = true, "no key mod"
		}
		switch e.Status {
		case price.ListingAbove:
			r.Dim = true
		case price.ListingBait:
			r.Dim, r.Strike, r.Tag = true, true, "bait"
		case price.ListingDuplicate:
			r.Dim, r.Tag = true, "dup"
		case price.ListingUnpriced:
			r.Dim, r.Tag = true, "?"
		}
		rows = append(rows, r)
	}
	return rows
}

// listingValue is the listing's price in unit; as listed when it cannot be
// converted (no rate), "—" when it has no usable price.
func listingValue(e price.Listing, unit price.Unit, rates price.Rates) string {
	if e.Divine > 0 {
		if unit == "" {
			unit = price.UnitDivine
		}
		if a, ok := rates.FromDivine(e.Divine, unit); ok {
			return a.String()
		}
	}
	switch u := price.Unit(e.Currency); u {
	case price.UnitDivine, price.UnitExalted, price.UnitChaos:
		return price.Amount{Value: e.Amount, Unit: u}.String()
	}
	return "—"
}

// hasPrice reports whether a headline price is available.
func (vm *viewModel) hasPrice() bool { return vm.Done && vm.Error == "" && !vm.Headline.IsZero() }

// ---- rows ----

// sourceOrder fixes the row order so rows do not jump around as updates arrive.
var sourceOrder = map[string]int{
	price.SourceTrade:    0,
	price.SourceExchange: 1,
	price.SourceNinja:    2,
	price.SourceScout:    3,
}

func orderOf(source string) int {
	if o, ok := sourceOrder[source]; ok {
		return o
	}
	return len(sourceOrder)
}

// upsertRow replaces the row with the same source or inserts r at its
// canonical position (unknown sources go last, in arrival order).
func upsertRow(rows []sourceRow, r sourceRow) []sourceRow {
	for i := range rows {
		if rows[i].Source == r.Source {
			rows[i] = r
			return rows
		}
	}
	pos := len(rows)
	for i := range rows {
		if orderOf(rows[i].Source) > orderOf(r.Source) {
			pos = i
			break
		}
	}
	rows = append(rows, sourceRow{})
	copy(rows[pos+1:], rows[pos:])
	rows[pos] = r
	return rows
}

// sourceLabel is the display name of a source.
func sourceLabel(source string) string {
	switch source {
	case price.SourceTrade:
		return "Trade"
	case price.SourceExchange:
		return "Exchange"
	case price.SourceNinja:
		return "poe.ninja"
	case price.SourceScout:
		return "poe2scout"
	case "":
		return "?"
	default:
		return source
	}
}

// rowFor converts a source result into a row.
func rowFor(s price.SourceResult) sourceRow {
	r := sourceRow{Source: s.Source, Label: sourceLabel(s.Source), Confidence: s.Confidence, Note: s.Note}
	switch {
	case s.Err != nil:
		r.Status = rowFailed
		r.Price = "—"
		r.Detail = shortError(s.Err, s.Source)
		r.Tooltip = s.Err.Error()
	case s.Estimate.IsZero():
		r.Status = rowEmpty
		r.Price = "—"
		r.Detail = "no price"
		if s.Total > 0 || s.Listings > 0 {
			r.Detail = listingsText(s.Listings, s.Total)
		}
	default:
		r.Status = rowOK
		r.Price = s.Estimate.String()
		if s.Listings > 0 || s.Total > 0 {
			r.Detail = compactListings(s.Listings, s.Total)
		}
		if rng := rangeText(s.Low, s.High); rng != "" {
			r.Tooltip = "range " + rng
		}
	}
	return r
}

// listingsText formats "12 listings" or "12 of 340 listings".
func listingsText(n, total int) string {
	noun := "listings"
	switch {
	case total > n && n > 0:
		return fmt.Sprintf("%d of %d %s", n, total, noun)
	case n == 0 && total > 0:
		if total == 1 {
			noun = "listing"
		}
		return fmt.Sprintf("%d %s", total, noun)
	}
	if n == 1 {
		noun = "listing"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// compactListings is the short form used in source rows: "14/63 listings".
func compactListings(n, total int) string {
	if total > n && n > 0 {
		return fmt.Sprintf("%d/%d listings", n, total)
	}
	return listingsText(n, total)
}

// maxErrorChars bounds the error text shown in a row.
const maxErrorChars = 42

// shortError returns the first line of err, without a redundant "source: "
// prefix, trimmed to fit a row.
func shortError(err error, source string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "Timeout exceeded") {
		return "timed out"
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		msg = ue.Err.Error() // drop `Get "https://…":`
	}
	s := firstLine(msg)
	if source != "" {
		for _, p := range []string{source + ": ", sourceLabel(source) + ": "} {
			if len(s) > len(p) && strings.EqualFold(s[:len(p)], p) {
				s = s[len(p):]
				break
			}
		}
	}
	if s == "" {
		s = "failed"
	}
	return truncate(s, maxErrorChars)
}

// truncate cuts s to at most n runes, ending in "…" when cut.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// ---- final result ----

// headlineParts splits an amount into the number and the unit for display,
// e.g. "1.50 divine" -> ("1.50", "divine"). The text is Amount.String().
func headlineParts(a price.Amount) (value, unit string) {
	s := a.String()
	if i := strings.IndexByte(s, ' '); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// rangeText formats a low–high range: "0.80–2.10 divine" for one unit,
// "50.0 exalted – 1.20 divine" across units, "" when unknown or degenerate.
func rangeText(low, high price.Amount) string {
	switch {
	case low.IsZero() && high.IsZero():
		return ""
	case low.IsZero():
		return "up to " + high.String()
	case high.IsZero():
		return "from " + low.String()
	}
	if low.Unit == high.Unit {
		lv, _ := headlineParts(low)
		hv, _ := headlineParts(high)
		if lv == hv {
			return ""
		}
		return lv + "–" + hv + " " + string(low.Unit)
	}
	return low.String() + " – " + high.String()
}

// summaryLine is the small line under the headline: the range, then the
// listings backing the headline (Result.Listings). Sources that have no
// listing count (poe.ninja, poe2scout) are named instead ("via poe.ninja");
// the count of another source is never borrowed.
func summaryLine(res *price.Result) string {
	if res == nil {
		return ""
	}
	var parts []string
	if r := rangeText(res.Low, res.High); r != "" {
		parts = append(parts, r)
	}
	switch {
	case res.Listings > 0:
		parts = append(parts, listingsText(res.Listings, 0))
	case res.HeadlineSource != "" && !res.Headline.IsZero():
		parts = append(parts, "via "+sourceLabel(res.HeadlineSource))
	}
	return strings.Join(parts, " · ")
}

// cheapThreshold is the exalted value below which the overlay also shows how
// many items one exalted buys.
const cheapThreshold = 0.1

// maxPerUnit bounds the "per exalted" count; anything cheaper is noise.
const maxPerUnit = 1e12

// perUnitText is "≈ 228 per exalted" for items worth less than 0.1 exalted
// (hard to read as 0.00438), else "".
func perUnitText(a price.Amount) string {
	v := a.Value
	if a.Unit != price.UnitExalted || math.IsNaN(v) || math.IsInf(v, 0) || !(v > 0 && v < cheapThreshold) {
		return ""
	}
	per := 1 / v
	if math.IsInf(per, 0) || per > maxPerUnit {
		return ""
	}
	return "≈ " + thousands(int64(math.Round(per))) + " per exalted"
}

// thousands formats n with "," separators: 1234567 -> "1,234,567". Safe for
// every int64, including math.MinInt64.
func thousands(n int64) string {
	sign, u := "", uint64(n)
	if n < 0 {
		sign, u = "-", uint64(-(n+1))+1 // |n| without overflowing for MinInt64
	}
	s := strconv.FormatUint(u, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// stackTotal is the price of the whole stack in the headline's unit, e.g.
// "≈ 0.035 exalted total" for 8 × 0.00438 exalted; "" when not applicable.
func stackTotal(stack int, headline price.Amount) string {
	if stack <= 1 || headline.IsZero() {
		return ""
	}
	total := price.Amount{Value: headline.Value * float64(stack), Unit: headline.Unit}
	return "≈ " + total.String() + " total"
}

// confidenceText is the label for a confidence level ("" for none).
func confidenceText(c price.Confidence) string {
	switch c {
	case price.ConfidenceHigh:
		return "high confidence"
	case price.ConfidenceMedium:
		return "medium confidence"
	case price.ConfidenceLow:
		return "low confidence"
	}
	return ""
}

// ---- header ----

// itemSubtitle is the small line under the item name: the base type when the
// name is a rare/unique name, plus class-specific facts. For a stack with a
// known headline (price per item) it adds the stack's total.
func itemSubtitle(item *parser.Item, headline price.Amount) string {
	var parts []string
	if item.Name != "" && item.BaseType != "" && item.BaseType != item.Name {
		parts = append(parts, item.BaseType)
	}
	switch {
	case item.IsWaystone() && item.WaystoneTier > 0 && !strings.Contains(item.BaseType, "(Tier "):
		parts = append(parts, fmt.Sprintf("tier %d", item.WaystoneTier))
	case item.IsGem() && item.GemLevel > 0:
		parts = append(parts, fmt.Sprintf("level %d", item.GemLevel))
	case item.StackSize > 1:
		parts = append(parts, fmt.Sprintf("stack of %d", item.StackSize))
		if t := stackTotal(item.StackSize, headline); t != "" {
			parts = append(parts, t)
		}
	}
	if item.ItemLevel > 0 && !item.IsCurrency() && !item.IsGem() {
		parts = append(parts, fmt.Sprintf("ilvl %d", item.ItemLevel))
	}
	if item.Quality > 0 && !item.IsCurrency() {
		parts = append(parts, fmt.Sprintf("%d%% quality", item.Quality))
	}
	return strings.Join(parts, " · ")
}

// itemFlags are the item states worth a badge.
func itemFlags(item *parser.Item) []string {
	var f []string
	switch {
	case item.TwiceCorrupted:
		f = append(f, "Twice Corrupted")
	case item.Corrupted:
		f = append(f, "Corrupted")
	}
	if item.Sanctified {
		f = append(f, "Sanctified")
	}
	if item.Mirrored {
		f = append(f, "Mirrored")
	}
	if item.FracturedItem {
		f = append(f, "Fractured")
	}
	if item.Unidentified {
		f = append(f, "Unidentified")
	}
	return f
}

// rarityClass is the CSS class for an item's rarity.
func rarityClass(r parser.Rarity) string {
	switch r {
	case parser.RarityUnique:
		return "unique"
	case parser.RarityRare:
		return "rare"
	case parser.RarityMagic:
		return "magic"
	case parser.RarityGem:
		return "gem"
	case parser.RarityCurrency:
		return "currency"
	case parser.RarityCard:
		return "card"
	case parser.RarityNormal:
		return "normal"
	}
	return "plain"
}

// confidenceClass is the CSS class for a confidence level.
func confidenceClass(c price.Confidence) string {
	switch c {
	case price.ConfidenceHigh:
		return "conf-high"
	case price.ConfidenceMedium:
		return "conf-medium"
	case price.ConfidenceLow:
		return "conf-low"
	}
	return "conf-none"
}

// footerHint tells the user how to close the overlay.
func footerHint(opts Options, hasURL bool) string {
	parts := []string{"e/c/d units", "L listings"}
	if hasURL {
		parts = append(parts, "O trade site")
	}
	parts = append(parts, "Esc / right-click to close")
	return strings.Join(parts, " · ")
}
