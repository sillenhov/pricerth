package ui

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"pricerth/internal/clipboard"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

// The overlay is rendered from a viewModel. Everything in the model files
// (model, answer, listings, asks, details, actions, compare) is pure: no
// GTK, so it can be unit-tested. The overlay formats; it does no pricing and
// no comparing of its own (overlay spec §9).

// viewState is which of the overlay's states (spec §8) is shown.
type viewState int

const (
	stateWaiting viewState = iota // no price yet
	statePartial                  // a price from an update; searches still running
	stateFinal                    // the final result, with a price
	stateNoPrice                  // the final result, without a price
	stateNoItem                   // ShowError: nothing was copied
	stateError                    // ShowError: anything else ("The price check failed")
)

// panelKind is the panel open below the actions; one at a time.
type panelKind int

const (
	panelNone panelKind = iota
	panelListings
	panelCrafts // the craft advisor (key S); opens only when offered
	panelDetails
	panelTargets
	panelFilters
)

// viewModel is everything the overlay shows.
type viewModel struct {
	refreshOffers                              func(context.Context, []price.FilterChoice) *price.Result
	offerCopy                                  bool
	offerGuide                                 *offerGuide
	openOffer                                  func(Check)
	browse                                     func(string)
	art                                        benchArt
	retireCompanion                            func()
	links                                      projectWindows
	home, practice                             bool
	live                                       *Options // the tray's price check window
	snapshot                                   bool
	priceKey                                   func() (string, bool)
	windows                                    func() []formRow
	recent                                     RecentQuote
	summarize                                  func(*parser.Item) *price.ItemSummary
	lookup                                     func(context.Context, []price.FilterChoice) *price.Result
	valuer                                     ValuerFunc
	desk                                       workspace
	redraw, openTargets, stopPlan, startAdvice func()
	post                                       func(func())
	workCtx                                    context.Context
	sessions                                   sessionState
	solve, refresh                             func()
	item                                       *parser.Item
	league                                     string // Options.League, until the result names one

	sources []price.SourceResult   // the latest answer of each source, canonical order
	meta    map[string]interimMeta // what each source's latest update says about its estimate
	res     *price.Result          // the final result, in its original units

	Done    bool     // the final result arrived (or the check failed)
	Error   string   // ShowError's message: the cause, shown in Details
	errKind failKind // what kind of failure Error is
	errCode int      // the HTTP status of a failHTTP
	noItem  bool     // ShowError: nothing was copied
	ended   bool     // the check ended without a result (final nil)

	// Unit is the display unit: the headline's, or the player's pick
	// (chosen: E, C, D or a click) once it can be shown. The pick holds for
	// the overlay's life. Rates are the final result's.
	Unit   price.Unit
	chosen price.Unit
	Rates  price.Rates

	pinned         bool
	reprice        bool
	filters        filterState
	requestFilters func(bool)
	targets        bool
	target         targetState
	Panel          panelKind
	crafts         bool        // a craft advisor exists (Options.Crafts)
	craft          craftState  // its run, for the Crafts panel
	runs           int         // advisor runs started (numbers them)
	cmp            compareFunc // price.Compare, or the demo's stand-in
}

func (vm *viewModel) holdTimer() bool {
	return vm.pinned || vm.desk.pendingOpen || vm.Panel == panelCrafts || vm.Panel == panelTargets || vm.Panel == panelFilters || vm.filters.pending
}

// newViewModel returns the initial "checking prices" state for item.
func newViewModel(item *parser.Item, league string) *viewModel {
	return &viewModel{item: item, league: league}
}

// errorViewModel is the state for ShowError.
func errorViewModel(err error, league string) *viewModel {
	vm := &viewModel{Done: true, league: league}
	switch {
	case err == nil:
		vm.Error = "the price check failed for an unknown reason"
	case isNoItemError(err):
		vm.Error, vm.noItem = err.Error(), true
	case copyFailKind(err) != failOther:
		vm.Error, vm.errKind = err.Error(), copyFailKind(err)
	default:
		vm.Error = err.Error()
		vm.errKind, vm.errCode = classifyError(err)
	}
	return vm
}

// failKind is what made a price check fail (spec §8, Check failed).
type failKind int

const (
	failOther        failKind = iota // anything else: the cause is in Details
	failNoConnection                 // DNS, dial, timeout
	failHTTP                         // the trade site answered with an HTTP error
	failSourceHTTP                   // a third-party price source (poe.ninja, poe2scout) did
	failMaintenance                  // the trade site is down for maintenance
	failCopy                         // Ctrl+C could not be sent (ydotool)
	failClipboard                    // wl-paste or wl-copy is missing or failed
)

// copyFailKind tells the copy step's own failures apart, by the clipboard
// package's error types: failOther for any other error.
func copyFailKind(err error) failKind {
	var ce *clipboard.CopyError
	var re *clipboard.ReadError
	switch {
	case errors.As(err, &ce):
		return failCopy
	case errors.As(err, &re):
		return failClipboard
	}
	return failOther
}

// textDown is what the backend's error text or note says when the trade site
// is down for maintenance (matched case-insensitively).
const textDown = "down for maintenance"

// isMaintenance reports whether an error text or note says that the trade
// site is down for maintenance.
func isMaintenance(text string) bool { return strings.Contains(strings.ToLower(text), textDown) }

// classifyError tells a connection problem from an HTTP error from anything
// else, by the error types (wrapped errors included). A certificate or TLS
// failure and an unsupported URL scheme are not connection problems: checking
// the network would not help.
func classifyError(err error) (failKind, int) {
	if err != nil && isMaintenance(err.Error()) {
		return failMaintenance, 0
	}
	var api *trade.APIError
	if errors.As(err, &api) && api.Status > 0 {
		return failHTTP, api.Status
	}
	var he *sources.HTTPError
	if errors.As(err, &he) && he.Status > 0 {
		return failSourceHTTP, he.Status
	}
	if isTLSError(err) || isSchemeError(err) {
		return failOther, 0
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) {
		return failNoConnection, 0
	}
	return failOther, 0
}

// isTLSError reports whether err is a certificate or TLS failure.
func isTLSError(err error) bool {
	var (
		verify    *tls.CertificateVerificationError
		record    tls.RecordHeaderError
		alert     tls.AlertError
		authority x509.UnknownAuthorityError
		invalid   x509.CertificateInvalidError
		host      x509.HostnameError
	)
	return errors.As(err, &verify) || errors.As(err, &record) || errors.As(err, &alert) ||
		errors.As(err, &authority) || errors.As(err, &invalid) || errors.As(err, &host)
}

// isSchemeError reports whether err is net/http refusing a URL's scheme.
func isSchemeError(err error) bool {
	var ue *url.Error
	return errors.As(err, &ue) && ue.Err != nil && strings.Contains(ue.Err.Error(), "unsupported protocol scheme")
}

// isNoItemError reports whether err says that no item was copied: no item
// text arrived after Ctrl+C (clipboard.ErrNoText), or main.go could not read
// an item from the text that did (its parse error, matched by its text).
func isNoItemError(err error) bool {
	return errors.Is(err, clipboard.ErrNoText) || strings.Contains(strings.ToLower(err.Error()), "could not read item data")
}

// interimMeta is what an update says about its source's estimate (the trade
// source's pool estimate): what the number means, the listings like yours
// and why it is a bound. Empty without one. The update's ConfidenceReason is
// not kept: the partial state's trust line reads "checking…" (spec §8).
type interimMeta struct {
	Basis       price.Basis
	Like        int
	BoundKind   price.BoundKind
	BoundReason string
}

// applyUpdate records a source's answer. A trade price once shown stays
// until the final result: a later update that could not be shown itself (low
// confidence, no estimate, an error) only brings its progress, so the overlay
// does not go back to waiting or close a panel.
func (vm *viewModel) applyUpdate(u price.Update) {
	s := u.Source
	meta := interimMeta{Basis: u.Basis, Like: u.Like, BoundKind: u.BoundKind, BoundReason: u.BoundReason}
	if old, ok := vm.source(s.Source); ok && !vm.Done && showable(old) && !showable(s) {
		old.Note, old.Tried, old.Pending, old.Elapsed = s.Note, s.Tried, s.Pending, s.Elapsed
		s, meta = old, vm.meta[s.Source]
	}
	vm.sources = upsertSource(vm.sources, s)
	if vm.meta == nil {
		vm.meta = map[string]interimMeta{}
	}
	vm.meta[s.Source] = meta
	vm.settle()
}

// settle brings the derived state up to date after a change: the display
// unit, and a panel whose action has gone is closed (spec §7).
func (vm *viewModel) settle() {
	vm.Unit = vm.displayUnit()
	if vm.Panel != panelNone && !vm.panelAvailable(vm.Panel) {
		vm.Panel = panelNone
	}
}

// applyFinal records the combined result. res == nil means the price check
// ended without a result.
func (vm *viewModel) applyFinal(res *price.Result) {
	vm.Done = true
	if res != nil {
		if vm.reprice && vm.filters.original == nil && len(res.Filters) != 0 {
			vm.filters.init(res)
			vm.restoreWatchFilters()
		}
		for _, s := range res.Sources {
			vm.sources = upsertSource(vm.sources, s)
		}
		first := vm.res == nil
		vm.res = res
		vm.Rates = res.Rates
		if first && vm.item != nil && !vm.snapshot {
			vm.recordOffers(res, "", nil, 0)
			if vm.desk.items.preview {
				vm.readDraft()
			}
		}
	} else {
		vm.ended = true
	}
	vm.settle()
	vm.finishNavigation()
}

// chooseUnit records the player's unit, which holds for the overlay's life,
// and shows it at once when it can be (in the partial state too). It reports
// whether the display changed.
func (vm *viewModel) chooseUnit(u price.Unit) bool {
	if vm.Error != "" || u == "" {
		return false
	}
	vm.chosen = u
	was := vm.Unit
	vm.Unit = vm.displayUnit()
	return vm.Unit != was
}

// setUnit is chooseUnit.
func (vm *viewModel) setUnit(u price.Unit) bool { return vm.chooseUnit(u) }

// rawHeadline is the price shown big, in the unit it came in: the final
// result's, or in the partial state the interim source's.
func (vm *viewModel) rawHeadline() (price.Amount, bool) {
	switch vm.state() {
	case stateFinal:
		return vm.res.Headline, true
	case statePartial:
		s, _ := vm.interim()
		return s.Estimate, true
	}
	return price.Amount{}, false
}

// displayUnit is the unit amounts are shown in: the unit the headline is
// printed in, in the player's pick when it can be converted (a value under
// 0.01 of a unit is printed in a smaller one, spec §5), else in its own. Rows
// and tooltips follow it, so they never use a third unit.
func (vm *viewModel) displayUnit() price.Unit {
	raw, ok := vm.rawHeadline()
	if !ok {
		return ""
	}
	if vm.chosen != "" {
		if m, ok := vm.printedIn(vm.chosen); ok {
			return m.Unit
		}
	}
	if m, ok := vm.printedIn(raw.Unit); ok && m.Unit != "" {
		return m.Unit
	}
	return raw.Unit
}

// printedIn is the headline as it prints when shown in unit u: converted,
// then the 0.01 rule. ok is false without a headline or a rate to u.
func (vm *viewModel) printedIn(u price.Unit) (money, bool) {
	raw, ok := vm.rawHeadline()
	if !ok {
		return money{}, false
	}
	a := raw
	if u != "" && u != raw.Unit {
		c, ok := vm.rates().Convert(raw, u)
		if !ok || !finite(c.Value) {
			return money{}, false
		}
		a = c
	}
	return toMoney(a, shownSig(headlineSig(vm.headlineBasis()), a.Unit != raw.Unit), vm.rates()), true
}

// rates are the exchange rates amounts are converted with: the final
// result's; before it, those implied by listings that carry both their price
// and its divine value (so E, C and D work in the partial state when any
// source sent listings).
func (vm *viewModel) rates() price.Rates {
	if vm.Rates.ExaltedPerDivine > 0 || vm.Rates.ChaosPerDivine > 0 {
		return vm.Rates
	}
	var r price.Rates
	for _, s := range vm.sources {
		for _, l := range s.Entries {
			if l.Divine <= 0 || l.Amount <= 0 {
				continue
			}
			switch price.Unit(l.Currency) {
			case price.UnitExalted:
				if r.ExaltedPerDivine == 0 {
					r.ExaltedPerDivine = l.Amount / l.Divine
				}
			case price.UnitChaos:
				if r.ChaosPerDivine == 0 {
					r.ChaosPerDivine = l.Amount / l.Divine
				}
			}
		}
	}
	return r
}

// canSwitchUnit reports whether E, C or D can change anything: the headline
// as printed would change in another unit (a cheap item's "228 per exalted"
// reads the same in all three).
func (vm *viewModel) canSwitchUnit() bool {
	cur, ok := vm.printedIn(vm.Unit)
	if !ok {
		return false
	}
	for _, u := range unitOrder {
		if m, ok := vm.printedIn(u); ok && m != cur {
			return true
		}
	}
	return false
}

// state is the overlay's current state (spec §8).
func (vm *viewModel) state() viewState {
	switch {
	case vm.noItem:
		return stateNoItem
	case vm.Error != "":
		return stateError
	case vm.Done && vm.res != nil && !vm.res.Headline.IsZero():
		return stateFinal
	case vm.Done:
		return stateNoPrice
	}
	if _, ok := vm.interim(); ok {
		return statePartial
	}
	return stateWaiting
}

// interimOrder is which source's estimate a partial state shows: the trade
// search first, then the bulk exchange, then the aggregators.
var interimOrder = []string{price.SourceTrade, price.SourceExchange, price.SourceNinja, price.SourceScout}

// interim is the source whose estimate a partial state shows: a market
// source's price, or the trade search's when it has medium or high
// confidence. A low-confidence trade price is not shown (spec §8: a
// provisional number that then moves several-fold misleads); an interim
// without a confidence counts as low.
func (vm *viewModel) interim() (price.SourceResult, bool) {
	for _, name := range interimOrder {
		if s, ok := vm.source(name); ok && showable(s) {
			return s, true
		}
	}
	return price.SourceResult{}, false
}

// showable reports whether a source's answer can be shown before the check
// is done: an estimate without an error, from a market source or with
// medium or high confidence.
func showable(s price.SourceResult) bool {
	if s.Err != nil || s.Estimate.IsZero() {
		return false
	}
	return s.Source != price.SourceTrade || confident(s.Confidence)
}

// confident reports whether a confidence is enough to show a price before
// the check is done.
func confident(c price.Confidence) bool {
	return c == price.ConfidenceMedium || c == price.ConfidenceHigh
}

// provisional reports whether the trade search has a price so far that is
// not shown because its confidence is low (the waiting state stays).
func (vm *viewModel) provisional() bool {
	if vm.Done {
		return false
	}
	s, ok := vm.source(price.SourceTrade)
	return ok && s.Err == nil && !s.Estimate.IsZero() && !confident(s.Confidence)
}

// source is the latest answer of the named source.
func (vm *viewModel) source(name string) (price.SourceResult, bool) {
	for _, s := range vm.sources {
		if s.Source == name {
			return s, true
		}
	}
	return price.SourceResult{}, false
}

// headline is the price shown big, in the display unit, with its basis and
// the number of listings behind it. ok is false without a price.
func (vm *viewModel) headline() (a price.Amount, basis price.Basis, source string, listings int, ok bool) {
	raw, ok := vm.rawHeadline()
	if !ok {
		return price.Amount{}, "", "", 0, false
	}
	a = raw
	if vm.Unit != "" && vm.Unit != raw.Unit {
		if c, ok := vm.rates().Convert(raw, vm.Unit); ok {
			a = c
		}
	}
	if vm.state() == stateFinal {
		return a, resultBasis(vm.res), vm.res.HeadlineSource, vm.res.Listings, true
	}
	s, _ := vm.interim()
	return a, vm.interimBasis(s), s.Source, s.Listings, true
}

// headlineBasis is what the headline means; "" without one.
func (vm *viewModel) headlineBasis() price.Basis {
	switch vm.state() {
	case stateFinal:
		return resultBasis(vm.res)
	case statePartial:
		s, _ := vm.interim()
		return vm.interimBasis(s)
	}
	return price.BasisNone
}

// interimBasis is what a partial price means: what its update said (the
// trade source's pool estimate, read like a final result), else the asks
// of the trade search or a market price.
func (vm *viewModel) interimBasis(s price.SourceResult) price.Basis {
	if b := vm.meta[s.Source].Basis; b != price.BasisNone {
		return b
	}
	if s.Source == price.SourceTrade {
		return price.BasisAsks
	}
	return price.BasisMarket
}

// like is the number of listings like yours behind the headline: the final
// result's, or the partial price's update's.
func (vm *viewModel) like() int {
	switch vm.state() {
	case stateFinal:
		return vm.res.Like
	case statePartial:
		s, _ := vm.interim()
		return vm.meta[s.Source].Like
	}
	return 0
}

// headlineSig is the precision of the headline (spec §5): an estimate has
// two significant digits, a market price three.
func headlineSig(b price.Basis) int {
	if b == price.BasisMarket {
		return sigQuoted
	}
	return sigEstimate
}

// resultBasis is res.Basis; an empty basis with a headline is asks, or market
// when the headline does not come from the trade search (spec §9).
func resultBasis(res *price.Result) price.Basis {
	if res.Basis != price.BasisNone || res.Headline.IsZero() {
		return res.Basis
	}
	if res.HeadlineSource == "" || res.HeadlineSource == price.SourceTrade {
		return price.BasisAsks
	}
	return price.BasisMarket
}

// rarityQuest is the rarity of quest items ("Rarity: Quest"); the parser
// has no constant for it.
const rarityQuest parser.Rarity = "Quest"

// quest reports whether the item is a quest item, which cannot be traded
// (decided from its rarity, before and whatever the price check says).
func (vm *viewModel) quest() bool { return vm.item != nil && vm.item.Rarity == rarityQuest }

// tradeURL is the trade site search to open: Result.TradeURL, else a trade
// source's own search page (also while the check is still running); none
// for a quest item.
func (vm *viewModel) tradeURL() string {
	if vm.Error != "" || vm.quest() {
		return ""
	}
	if vm.res != nil && vm.res.TradeURL != "" {
		return vm.res.TradeURL
	}
	for _, s := range vm.sources {
		if (s.Source == price.SourceTrade || s.Source == price.SourceExchange) &&
			strings.HasPrefix(s.URL, "https://www.pathofexile.com/trade2/") {
			return s.URL
		}
	}
	return ""
}

// mine is the user's item as compared with listings; nil before the result.
func (vm *viewModel) mine() *price.ItemSummary {
	if vm.res == nil {
		return nil
	}
	return vm.res.Mine
}

// leagueName is the league the prices are for.
func (vm *viewModel) leagueName() string {
	if vm.res != nil && vm.res.League != "" {
		return vm.res.League
	}
	return vm.league
}

// newMode reports whether the result comes from a build that fills the
// overlay's content model: it has a Basis, or no price (spec §9: only an
// empty Basis with a headline is an older result; price.BasisNone also means
// "no price"). Such a result shows only Cautions as cautions and only
// Diagnostics in Details; an older one's Warnings stand in for cautions.
func (vm *viewModel) newMode() bool {
	return vm.res != nil && (vm.res.Basis != price.BasisNone || vm.res.Headline.IsZero())
}

// ---- band ----

// bandView is the header band (spec §6.1): the item's name in its rarity
// colour and, at the right, what a trader needs to identify it.
type bandView struct {
	Title     string
	Rarity    string   // CSS class: rare, unique, magic, normal, currency, gem
	Base      string   // base type when Title is a name of its own; ellipsized first
	Facts     []string // "level 75", "20% quality", "stack of 8", ...
	Corrupted string   // "corrupted" / "twice corrupted", in Rust
	Plain     bool     // no item: the band reads "pricerth" in Ash
}

// text is the right half as one comma list.
func (b bandView) text() string {
	var parts []string
	if b.Base != "" {
		parts = append(parts, b.Base)
	}
	parts = append(parts, b.Facts...)
	if b.Corrupted != "" {
		parts = append(parts, b.Corrupted)
	}
	return strings.Join(parts, ", ")
}

func (vm *viewModel) band() bandView {
	if vm.waitingForItem() {
		return bandView{Title: "Price checks", Plain: true, Facts: []string{"Drag to move"}}
	}
	it := vm.item
	if s := &vm.desk.sim; vm.desk.open && vm.renderPage() == "Sandbox" && vm.desk.tree.route == nil && len(s.frames) > 0 {
		f := s.frames[s.current]
		if f.destroyed {
			return bandView{Title: "Item destroyed · example", Plain: true, Facts: []string{vm.itemContext()}}
		}
		it = f.state.Item
	} else if vm.home {
		return bandView{Title: "pricerth", Plain: true, Facts: []string{vm.itemContext()}}
	} else if vm.noItem {
		it = nil
	}
	if it == nil {
		return bandView{Title: "pricerth", Plain: true}
	}
	b := bandView{Title: it.DisplayName(), Rarity: rarityClass(it.Rarity)}
	if vm.practice && !vm.desk.open {
		b.Facts = append(b.Facts, "Practice · fictional prices")
	}
	if b.Title == "" {
		b.Title = "Unknown item"
	}
	if it.Name != "" && it.BaseType != "" && it.BaseType != it.Name {
		b.Base = it.BaseType
	}
	switch {
	case it.IsGem():
		if it.GemLevel > 0 {
			b.Facts = append(b.Facts, fmt.Sprintf("level %d", it.GemLevel))
		}
		if it.GemSockets > 0 { // support sockets, next to the level
			b.Facts = append(b.Facts, plural(it.GemSockets, "socket", "sockets"))
		}
	case it.IsCurrency():
	case it.IsWaystone() && it.WaystoneTier > 0 && !strings.Contains(it.BaseType, "(Tier "):
		b.Facts = append(b.Facts, fmt.Sprintf("tier %d", it.WaystoneTier))
	case it.ItemLevel > 0:
		b.Facts = append(b.Facts, fmt.Sprintf("level %d", it.ItemLevel))
	}
	if it.Quality > 0 && !it.IsCurrency() {
		b.Facts = append(b.Facts, fmt.Sprintf("%d%% quality", it.Quality))
	}
	// Sockets only above the class maximum (a Vaal Orb's or an exceptional
	// drop's): an ordinary count is no fact worth the room.
	if trade.ExtraSockets(it.Class, it.RuneSockets) > 0 {
		b.Facts = append(b.Facts, plural(it.RuneSockets, "socket", "sockets"))
	}
	if n := trade.TabletUses(it); n > 0 {
		b.Facts = append(b.Facts, plural(n, "use", "uses"))
	}
	if it.StackSize > 1 {
		b.Facts = append(b.Facts, fmt.Sprintf("stack of %d", it.StackSize))
	}
	if it.Exceptional {
		b.Facts = append(b.Facts, "exceptional")
	}
	if it.Unidentified {
		b.Facts = append(b.Facts, "unidentified")
	}
	if it.Mirrored {
		b.Facts = append(b.Facts, "mirrored")
	}
	if it.Sanctified {
		b.Facts = append(b.Facts, "sanctified")
	}
	switch {
	case it.TwiceCorrupted:
		b.Corrupted = "twice corrupted"
	case it.Corrupted:
		b.Corrupted = "corrupted"
	}
	if vm.live != nil && vm.res != nil {
		b.Facts = append(b.Facts, "Live checks")
	}
	if info := vm.itemContext(); info != "" {
		b.Facts = append(b.Facts, info)
	}
	return b
}

// rarityClass is the CSS class for an item's rarity. Cards and other
// stackables share the currency colour; anything unknown is normal.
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
	case parser.RarityCurrency, parser.RarityCard:
		return "currency"
	}
	return "normal"
}

// ---- sources ----

// sourceOrder fixes the order of the sources so lines do not jump around as
// updates arrive.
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

// upsertSource replaces the answer of the same source or inserts s at its
// canonical position (unknown sources go last, in arrival order).
func upsertSource(srcs []price.SourceResult, s price.SourceResult) []price.SourceResult {
	for i := range srcs {
		if srcs[i].Source == s.Source {
			srcs[i] = s
			return srcs
		}
	}
	pos := len(srcs)
	for i := range srcs {
		if orderOf(srcs[i].Source) > orderOf(s.Source) {
			pos = i
			break
		}
	}
	srcs = append(srcs, price.SourceResult{})
	copy(srcs[pos+1:], srcs[pos:])
	srcs[pos] = s
	return srcs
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
	}
	return source
}

// maxErrorChars bounds an error shown on one line.
const maxErrorChars = 42

// shortError returns the first line of err, without a redundant "source: "
// prefix, trimmed to fit a line.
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

func itoa(n int) string { return strconv.Itoa(n) }
