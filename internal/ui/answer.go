package ui

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

// The answer block (overlay spec §6.2–6.4 and §8). Pure; no GTK.

// answerKind is what the answer block shows.
type answerKind int

const (
	answerChecking answerKind = iota // "Checking prices…" under the progress line
	answerPrice                      // headline, meaning, asking prices, trust, cautions
	answerMessage                    // a small headline and a sentence (no price, errors)
)

// Keep the level and the evidence behind it separate for scanning.
type trustView struct {
	Show         bool
	Text, Reason string
}

// answerView is everything the answer block shows.
type answerView struct {
	Kind answerKind

	// answerPrice
	Qualifier string // "about", "under", "over" or ""
	Numeral   string // "7", "228"
	UnitWord  string // "divine", "per exalted"
	Others    []unitLink
	Meaning   string
	// MeaningNext is the line under the meaning, as ordinary text: in the
	// floor state, it gives the basis for the listing advice.
	MeaningNext string
	OwnListing  string   // the excluded ask in its original currency
	Evidence    []string // at most two lines
	Asks        askTable
	Defences    [][3]string // name, this item, listing behind the estimate
	Trust       trustView
	Cautions    []string // at most two lines
	// Bound is a caution drawn directly under the meaning line: what kind
	// of number an "over" or "under" from the trade site is (a floor, a
	// ceiling). Never folded; not repeated in Cautions.
	Bound string

	// answerMessage (and answerChecking's Sentence)
	Title    string // "No price found", "No item copied", "The price check failed"
	Sentence string
	Hint     string // a second, quieter line; beside a partial price, the trade search's progress
}

// Strings of the states (spec §8).
const (
	textChecking       = "Checking prices…"
	textLooking        = "Looking for closer matches…"
	textNoPrice        = "No price found"
	textNothingFound   = "No instant-buyout listing matches this item, even with fewer stats."
	textNoAnswer       = "The trade site did not answer. Try again in a moment."
	textEnded          = "The price check ended without an answer. Try again in a moment."
	textNoItem         = "No item copied"
	textNoItemDo       = "Hover an item in the game and press the hotkey again."
	textCheckFailed    = "The price check failed"
	textNoConnection   = "No connection to the trade site. Check the network and press the hotkey again."
	textHTTPError      = "The trade site answered with an error (%d). Try again in a minute."
	textSourceError    = "A price source answered with an error. Try again in a minute."
	textFailedOther    = "Try again. The cause is in Details."
	textCopyFailed     = "Could not copy the item"
	textNoClipboard    = "Could not read the clipboard"
	textCauseInDetails = "The cause is in Details."
	textMaintenance    = "The trade site is down for maintenance."
	textMaintenanceDo  = "Try again in a few minutes."
	textNotWorth       = "Not worth listing."
	textReviewFloor    = "Too uncertain for a listing decision."
	textUnidentified   = "This item is unidentified. Identify it and check again."
	textUntradeable    = "Cannot be traded"
	textQuest          = "Quest items cannot be traded."
)

// maxEvidence and maxCautions bound the lines of the answer block.
const (
	maxEvidence = 2
	maxCautions = 2
)

func (vm *viewModel) answer() answerView {
	a := vm.baseAnswer()
	if vm.desk.pendingOpen {
		next := "Workspace opens after pricing. F3 cancels."
		if f := vm.desk.find; f.active {
			next = "Find opens after pricing. Type to search, Esc to cancel."
			if f.query != "" {
				next = "Find after pricing · " + f.query + "▏"
				if f.submitted {
					next = "Opening after pricing · " + f.query
				}
			}
		}
		if a.Hint != "" {
			next = a.Hint + "\n" + next
		}
		a.Hint = next
	}
	return a
}

func (vm *viewModel) baseAnswer() answerView {
	if vm.waitingForItem() {
		return answerView{Kind: answerMessage, Title: "Ready for your first item", Sentence: "Hover an item in game and press your price shortcut. Each check replaces the last one here.", Hint: "Close this window to go back to popups."}
	}
	if vm.quest() {
		// Known from the item: whatever the price check says.
		return answerView{Kind: answerMessage, Title: textUntradeable, Sentence: textQuest}
	}
	switch vm.state() {
	case stateWaiting:
		if vm.provisional() {
			return answerView{Kind: answerChecking, Sentence: textLooking, Hint: vm.tradeProgress()}
		}
		v := answerView{Kind: answerChecking, Sentence: vm.waitingSentence()}
		if q := vm.recent; !q.At.IsZero() && !q.Amount.IsZero() {
			v.Sentence = "Last check · " + toMoney(q.Amount, 3, price.Rates{}).String() + " at " + q.At.Local().Format("15:04:05")
			v.Hint = vm.waitingSentence()
		}
		return v
	case stateNoItem:
		return answerView{Kind: answerMessage, Title: textNoItem, Sentence: textNoItemDo, Hint: textNoItemHint}
	case stateError:
		switch vm.errKind {
		case failMaintenance:
			return answerView{Kind: answerMessage, Title: textMaintenance, Sentence: textMaintenanceDo}
		case failCopy:
			return answerView{Kind: answerMessage, Title: textCopyFailed, Sentence: textCopyFailedDo, Hint: textCopyFailedFix}
		case failClipboard:
			return answerView{Kind: answerMessage, Title: textNoClipboard, Sentence: textCauseInDetails}
		}
		return answerView{Kind: answerMessage, Title: textCheckFailed, Sentence: vm.failSentence()}
	case stateNoPrice:
		if vm.tradeDown() {
			return answerView{Kind: answerMessage, Title: textMaintenance, Sentence: textMaintenanceDo, Cautions: vm.cautions()}
		}
		if vm.filters.active() {
			return answerView{Kind: answerMessage, Title: "No price with these filters", Sentence: "Open Filters to loosen a requirement or restore the standard search.", OwnListing: vm.ownListingLine(), Cautions: vm.cautions()}
		}
		return answerView{Kind: answerMessage, Title: textNoPrice, Sentence: vm.noPriceSentence(), OwnListing: vm.ownListingLine(), Cautions: vm.cautions()}
	}

	a, basis, source, listings, _ := vm.headline()
	raw, _ := vm.rawHeadline()
	sig := shownSig(headlineSig(basis), a.Unit != raw.Unit)
	v := answerView{Kind: answerPrice, Qualifier: qualifier(basis)}
	m := toMoney(a, sig, vm.rates())
	v.Numeral, v.UnitWord = m.Num, m.word()
	v.Meaning = meaningLine(basis, source, listings, vm.like())
	// Why the headline is a bound, from its own field (never from the
	// cautions): a clearly better listing's or an aggregator's sentence is
	// the meaning line; a search's goes directly under it.
	switch kind, reason := vm.bound(); {
	case reason == "":
	case kind == price.BoundBetter || kind == price.BoundAggregator:
		v.Meaning = reason
	case kind == price.BoundSearch:
		v.Bound = reason
	}
	if it := vm.item; it != nil && it.StackSize > 1 {
		total := price.Amount{Value: a.Value * float64(it.StackSize), Unit: a.Unit}
		v.Meaning = fmt.Sprintf("Stack of %s: %s. %s", count(it.StackSize), toMoney(total, sig, vm.rates()), v.Meaning)
	}
	// The other units: of the unit the numeral is shown in (a value under
	// 0.01 may have moved to a smaller unit); none for "per" headlines.
	if !m.Per {
		if c, ok := vm.rates().Convert(a, m.Unit); ok {
			v.Others = otherUnits(c, sig, vm.rates())
		}
	}
	floor := vm.belowFloor(source, basis)
	if floor {
		// In exalted whatever the unit (rows still follow it),
		// without the other units; the meaning moves down a line.
		f := toMoney(price.Amount{Value: floorExalted, Unit: price.UnitExalted}, sigEstimate, vm.rates())
		v.Qualifier, v.Numeral, v.UnitWord, v.Others = qualifier(price.BasisBelow), f.Num, f.word(), nil
		v.Meaning, v.MeaningNext = textReviewFloor, v.Meaning
		if r := vm.res; r != nil && (r.Confidence == price.ConfidenceMedium || r.Confidence == price.ConfidenceHigh) &&
			len(r.Cautions) == 0 && r.Revision == nil && r.FilterError == "" {
			v.Meaning = textNotWorth
		}
		// No price to bound: a search's line goes too; every caution stays.
		v.Bound = ""
	}

	if vm.state() == statePartial {
		progress := vm.tradeProgress()
		if progress == "" {
			progress = textLooking
		}
		v.Hint = "Provisional price · " + progress
		if s, ok := vm.interim(); ok && s.Source == price.SourceTrade && s.Confidence == price.ConfidenceLow {
			v.Hint = "Provisional · " + plural(s.Listings, "listing", "listings") + " · " + progress
		}
		return v
	}

	compared := vm.comparedListings()
	if basis == price.BasisMarket {
		v.Evidence = vm.marketEvidence(a)
	} else {
		v.Asks = vm.askTable(compared)
		if basis == price.BasisSimilar && vm.res.BoundKind == price.BoundNone {
			v.Defences = vm.defenceRows(compared)
		}
	}
	if len(v.Evidence) > maxEvidence {
		v.Evidence = v.Evidence[:maxEvidence]
	}
	v.OwnListing = vm.ownListingLine()
	v.Trust = trustLine(vm.res.Confidence, vm.trustReason(basis))
	if basis == price.BasisSimilar && len(v.Asks.Rows) > 0 && v.Trust.Show &&
		vm.res.BoundKind == price.BoundNone && (vm.item == nil || vm.item.StackSize <= 1) {
		// The match count belongs with confidence. Keep the floor message.
		if floor {
			v.MeaningNext = ""
		} else {
			v.Meaning = ""
		}
		if v.Trust.Reason == "" {
			v.Trust.Reason = closeMatches(vm.like())
			if vm.like() == 0 && v.Asks.byUses == nil {
				v.Trust.Reason = "No close stat matches"
			}
		}
	}
	if !floor && v.Trust.Show && vm.res.WideEquipmentRange() {
		lo, lok := vm.rates().Convert(vm.res.Low, a.Unit)
		hi, hok := vm.rates().Convert(vm.res.High, a.Unit)
		if lok && hok {
			band := askRange{first: toMoney(lo, sigEstimate, vm.rates()), last: toMoney(hi, sigEstimate, vm.rates())}
			v.Trust.Reason = "Wide estimate · " + band.prices()
		}
	}
	v.Cautions = foldCautions(vm.allCautions())
	return v
}

// ownListingLine keeps the original ask recognizable after a unit switch.
func (vm *viewModel) ownListingLine() string {
	if vm.res == nil || vm.res.OwnListing == nil {
		return ""
	}
	l := vm.res.OwnListing
	ask := fmtNum(l.Amount, sigQuoted) + " " + l.Currency
	if l.Inferred {
		return "Exact copy at " + ask + ". Excluded from estimate."
	}
	if l.Indexed.IsZero() || vm.res.EstimatedAt.Before(l.Indexed) {
		return "Listed at " + ask + ". Excluded from estimate."
	}
	age := vm.res.EstimatedAt.Sub(l.Indexed)
	when := ageShort(age) + " ago"
	switch {
	case age < time.Minute:
		when = "just now"
	case age >= 48*time.Hour:
		when = fmt.Sprintf("%d days ago", int(age.Hours()/24))
	}
	return "Listed " + when + " at " + ask + ". Excluded from estimate."
}

// bound is why the headline is a bound and not the item's own price: the
// final result's BoundKind and BoundReason, or in the partial state those of
// the update shown. Empty for the item's own price.
func (vm *viewModel) bound() (price.BoundKind, string) {
	switch vm.state() {
	case stateFinal:
		return vm.res.BoundKind, strings.TrimSpace(vm.res.BoundReason)
	case statePartial:
		s, _ := vm.interim()
		m := vm.meta[s.Source]
		return m.BoundKind, strings.TrimSpace(m.BoundReason)
	}
	return price.BoundNone, ""
}

// floorExalted is a display threshold. Giving listing advice also
// requires a completed estimate with reliable evidence.
const floorExalted = 1.0

// belowFloor reports whether the headline, from source with basis, reads
// "under 1 exalted": a trade price of an item that is not currency, with
// rates known, that printed in exalted as the headline would print it reads
// below floorExalted ("0.99", or "per exalted"). Not for "above": an item
// better than every listing found is not "not worth listing".
func (vm *viewModel) belowFloor(source string, basis price.Basis) bool {
	if source != price.SourceTrade || basis == price.BasisAbove || vm.item == nil || vm.item.IsCurrency() {
		return false
	}
	r := vm.rates()
	raw, ok := vm.rawHeadline()
	if !ok || r.ExaltedPerDivine <= 0 {
		return false
	}
	e, ok := r.Convert(raw, price.UnitExalted)
	if !ok || !finite(e.Value) {
		return false
	}
	m := toMoney(e, shownSig(headlineSig(basis), raw.Unit != price.UnitExalted), r)
	if m.Per {
		return true // under 0.01 exalted
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m.Num, ",", ""), 64)
	return err == nil && v < floorExalted
}

// qualifier is the word in front of the numeral.
func qualifier(b price.Basis) string {
	switch b {
	case price.BasisBelow:
		return "under"
	case price.BasisAbove:
		return "over"
	case price.BasisMarket:
		return ""
	}
	return "about"
}

// meaningLine says what the number is. n is the listings behind the
// headline (Result.Listings), like the compared listings close to yours
// (Result.Like).
func meaningLine(b price.Basis, source string, n, like int) string {
	switch b {
	case price.BasisSimilar:
		if like > 0 || n == 0 {
			return closeMatches(like)
		}
		return "No close matches. Using the nearest " + plural(n, "listing", "listings") + "."
	case price.BasisBelow:
		return "The closest items are stronger than yours."
	case price.BasisAbove:
		return "The closest items are weaker than yours."
	case price.BasisMarket:
		if source == price.SourceExchange {
			return "Bulk exchange rate."
		}
		return sourceLabel(source) + " price."
	}
	switch {
	case n == 1:
		return "Cheapest asking price of 1 listing."
	case n > 1:
		return fmt.Sprintf("Cheapest asking prices of %s listings.", count(n))
	}
	return "Cheapest asking prices of matching listings."
}

// ---- compared listings ----

// reasonIncomparable is the Left out reason of a listing that lacks a key
// mod of yours.
const reasonIncomparable = "no key mod"

// leftOut reports whether a listing is set aside (spec §7.1: the same
// seller's dearer copies, unknown currencies, listings that cannot be
// compared; also bait) and why. grouped says the listings carry a standing:
// one without is then "not compared".
func leftOut(l price.Listing, grouped bool) (bool, string) {
	switch {
	case l.Status == price.ListingOwn && l.Inferred:
		return true, "exact copy"
	case l.Status == price.ListingOwn:
		return true, "this item"
	case l.Status == price.ListingDuplicate:
		return true, "same seller"
	case l.Status == price.ListingUnpriced:
		return true, "unknown currency"
	case l.Status == price.ListingIncomparable || (l.Cmp != nil && l.Cmp.Incomparable):
		return true, reasonIncomparable
	case l.Status == price.ListingBait:
		return true, "too cheap"
	case grouped && l.Standing == price.StandingNone:
		return true, "not compared"
	}
	return false, ""
}

// comparedListings are the result's compared listings that are not left
// out and have a standing, cheapest first.
func (vm *viewModel) comparedListings() []price.Listing {
	if vm.res == nil {
		return nil
	}
	var out []price.Listing
	for _, l := range vm.res.Compared {
		if out, _ := leftOut(l, true); out {
			continue
		}
		out = append(out, l)
	}
	sortListings(out)
	return out
}

// amountIn is a listing's price in unit u: converted from its divine value,
// or as listed when it is listed in u or cannot be converted. ok is false
// without a usable price.
func amountIn(l price.Listing, u price.Unit, r price.Rates) (price.Amount, bool) {
	if l.Status == price.ListingUnpriced {
		return price.Amount{}, false
	}
	listed := price.Unit(l.Currency)
	if listed == u && l.Amount > 0 {
		return price.Amount{Value: l.Amount, Unit: u}, true
	}
	if l.Divine > 0 {
		if u == "" {
			u = price.UnitDivine
		}
		if a, ok := r.FromDivine(l.Divine, u); ok {
			return a, true
		}
	}
	switch listed {
	case price.UnitDivine, price.UnitExalted, price.UnitChaos:
		if l.Amount > 0 {
			return price.Amount{Value: l.Amount, Unit: listed}, true
		}
	}
	return price.Amount{}, false
}

// listingMoney is a listing's ask in the display unit, as printed (a quoted
// price: three significant digits; in full when whole and in the currency it
// was listed in).
func (vm *viewModel) listingMoney(l price.Listing) (money, bool) {
	a, ok := amountIn(l, vm.Unit, vm.rates())
	if !ok {
		return money{}, false
	}
	return toMoney(a, shownSig(sigQuoted, !asListed(l, a)), vm.rates()), true
}

// asListed says whether a, from amountIn, is l's price as listed rather than
// converted from it.
func asListed(l price.Listing, a price.Amount) bool { return a.Unit == price.Unit(l.Currency) }

// bulkFactor is how far above the market price a bulk rate must be to be
// worth a line ("Bulk sellers ask about 228× more.").
const bulkFactor = 2

// marketEvidence: the second opinion, and a bulk rate far above what the
// currency trades for.
func (vm *viewModel) marketEvidence(headline price.Amount) []string {
	conv := func(a price.Amount) (price.Amount, bool) {
		if a.IsZero() {
			return a, false
		}
		if a.Unit == headline.Unit {
			return a, true
		}
		return vm.rates().Convert(a, headline.Unit)
	}
	// quoted is orig, converted to a, as printed.
	quoted := func(orig, a price.Amount) money {
		return toMoney(a, shownSig(sigQuoted, a.Unit != orig.Unit), vm.rates())
	}
	priced := func(name string) (price.SourceResult, bool) {
		s, ok := vm.source(name)
		return s, ok && s.Err == nil && !s.Estimate.IsZero()
	}
	var out []string
	switch vm.res.HeadlineSource {
	case price.SourceExchange:
		for _, name := range []string{price.SourceNinja, price.SourceScout} {
			if s, ok := priced(name); ok {
				if a, ok := conv(s.Estimate); ok {
					out = append(out, fmt.Sprintf("%s says %s.", sourceLabel(name), quoted(s.Estimate, a)))
					break
				}
			}
		}
	default:
		if s, ok := priced(price.SourceTrade); ok {
			from := s.Low
			if from.IsZero() {
				from = s.Estimate
			}
			if a, ok := conv(from); ok {
				out = append(out, fmt.Sprintf("Trade listings start at %s.", quoted(from, a)))
			}
		}
		if s, ok := priced(price.SourceExchange); ok && headline.Value > 0 {
			if a, ok := conv(s.Estimate); ok {
				if k := a.Value / headline.Value; k >= bulkFactor && finite(k) {
					out = append(out, fmt.Sprintf("Bulk sellers ask about %s× more.", fmtNum(k, sigEstimate)))
				}
			}
		}
	}
	return out
}

func closeMatches(n int) string {
	if n == 0 {
		return "No close matches"
	}
	return plural(n, "close match", "close matches")
}

// The estimator counts close matches in both directions. Keep that count
// independent of the groups of asking prices, which can include stronger items.
func (vm *viewModel) trustReason(basis price.Basis) string {
	reason := strings.TrimSpace(vm.res.ConfidenceReason)
	if (basis == price.BasisAbove || basis == price.BasisBelow) && vm.res.BoundKind == price.BoundNone {
		switch reason {
		case "nothing as good as yours is listed", "every listing found is better than yours",
			"few listings like yours", "no listing close to yours":
			return closeMatches(vm.like())
		}
	}
	if basis == price.BasisSimilar {
		like, n := vm.like(), vm.res.Listings
		switch reason {
		case "few listings as good as yours", "few listings like yours", "many listings like yours",
			"no listing close to yours", plural(like, "listing like yours", "listings like yours"),
			plural(n, "similar listing", "similar listings"), fmt.Sprintf("%d listings like yours", like):
			return ""
		}
	}
	return reason
}

func trustLine(c price.Confidence, reason string) trustView {
	switch c {
	case price.ConfidenceHigh, price.ConfidenceMedium, price.ConfidenceLow:
		return trustView{Show: true, Text: capitalise(string(c)) + " confidence", Reason: capitalise(strings.TrimSpace(reason))}
	}
	return trustView{}
}

// allCautions are the result's cautions; when it has neither cautions nor
// diagnostics (a result from before those fields), its warnings, as
// sentences.
func (vm *viewModel) allCautions() []string {
	if vm.res == nil {
		return nil
	}
	if vm.newMode() {
		return vm.res.Cautions
	}
	var out []string
	for _, w := range vm.res.Warnings {
		if s := sentence(w); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// cautions are the caution lines of an answer without a price: all of
// them, folded (foldCautions).
func (vm *viewModel) cautions() []string { return foldCautions(vm.allCautions()) }

// foldCautions: at most two lines; with more, the second says how many more
// are in Details.
func foldCautions(all []string) []string {
	if len(all) <= maxCautions {
		return all
	}
	return []string{all[0], fmt.Sprintf("%s more in Details.", count(len(all)-1))}
}

// rateWaitNote is the trade source's note while it waits for the rate limit:
// "waiting 5s …" (older builds) or "waiting 5 s …".
var rateWaitNote = regexp.MustCompile(`^waiting (\d+) ?s for the trade rate limit`)

// Show progress before the first estimate, including a wait for quota or
// a slow search that has found listings and is loading their prices.
func (vm *viewModel) waitingSentence() string {
	if s, ok := vm.source(price.SourceTrade); ok && s.Pending && s.Estimate.IsZero() {
		if m := rateWaitNote.FindStringSubmatch(lastStep(s.Note)); m != nil {
			return "Waiting " + m[1] + " s for the trade rate limit…"
		}
		if s.Total > 0 && len(s.Tried) == 0 {
			return plural(s.Total, "listing", "listings") + " found · Checking prices…"
		}
	}
	return textChecking
}

// lastStep is what a trade note says the search is doing now: the part after
// its last " — " (before it are the searches it ran), else the whole note.
func lastStep(note string) string {
	note = strings.TrimSpace(note)
	if i := strings.LastIndex(note, " — "); i >= 0 {
		note = strings.TrimSpace(note[i+len(" — "):])
	}
	return note
}

// secondsUnit is a number of seconds written without its space ("5s").
var secondsUnit = regexp.MustCompile(`\b(\d+)s\b`)

// tradeProgress is the trade search's progress text, shown under "Looking for
// closer matches…" (while a low-confidence price is held back, and beside a
// partial price): what it is doing now ("Waiting 5 s for the trade rate
// limit…"), sentence-cased, not the searches it already ran (those are in
// Details), and nothing for "refining…" and "searching…", which say what the
// line above says.
func (vm *viewModel) tradeProgress() string {
	s, ok := vm.source(price.SourceTrade)
	if !ok {
		return ""
	}
	note := lastStep(s.Note)
	switch note {
	case "refining…", "searching…":
		return ""
	}
	return capitalise(secondsUnit.ReplaceAllString(note, "$1 s"))
}

// failSentence says what to do after a failed check, by its cause.
func (vm *viewModel) failSentence() string {
	switch vm.errKind {
	case failNoConnection:
		return textNoConnection
	case failHTTP:
		return fmt.Sprintf(textHTTPError, vm.errCode)
	case failSourceHTTP:
		return textSourceError
	}
	return textFailedOther
}

// ---- no price ----

// tradeDown reports whether a trade site source (the trade search or the
// bulk exchange) says in its error text or note that the site is down for
// maintenance.
func (vm *viewModel) tradeDown() bool {
	for _, s := range vm.sources {
		if s.Source != price.SourceTrade && s.Source != price.SourceExchange {
			continue
		}
		if isMaintenance(s.Note) || (s.Err != nil && isMaintenance(s.Err.Error())) {
			return true
		}
	}
	return false
}

func (vm *viewModel) noPriceSentence() string {
	if vm.ended {
		return textEnded
	}
	if secs, ok := vm.rateLimitWait(); ok {
		if secs > 0 {
			return fmt.Sprintf("Trade rate limit reached. Try again in %d s.", secs)
		}
		return "Trade rate limit reached. Try again in a minute."
	}
	for _, s := range vm.sources {
		if s.Source != price.SourceTrade {
			continue
		}
		if m := reUnknownBase.FindStringSubmatch(s.Note); m != nil {
			if t, err := strconv.Unquote(m[1]); err == nil {
				return `The trade site does not know the base type "` + t + `".`
			}
		}
	}
	for _, s := range vm.sources {
		if (s.Source == price.SourceTrade || s.Source == price.SourceExchange) && s.Err != nil {
			return textNoAnswer
		}
	}
	if vm.item != nil && vm.item.Unidentified {
		return textUnidentified
	}
	if vm.res != nil && vm.res.OwnListing != nil {
		return "No other listing could price this item."
	}
	return textNothingFound
}

// reUnknownBase finds the trade source's note for a base type the trade
// site does not know: `the trade site does not know the base type "X"` (Go
// quoting).
var reUnknownBase = regexp.MustCompile(`the trade site does not know the base type ("(?:[^"\\]|\\.)*")`)

// retryIn finds "retry in 40s" (a Go duration) in a note or error text.
var retryIn = regexp.MustCompile(`retry in ([0-9hms.]+)`)

// rateLimitWait reports whether a trade source failed on the rate limit and
// how many seconds it has to wait (0 when unknown).
func (vm *viewModel) rateLimitWait() (int, bool) {
	for _, s := range vm.sources {
		if s.Source != price.SourceTrade && s.Source != price.SourceExchange {
			continue
		}
		if secs, ok := rateLimitSeconds(s.Err, s.Note); ok {
			return secs, true
		}
	}
	return 0, false
}

// rateLimitSeconds reads a rate limit from err (or the note that came with
// it): ok when it is one, secs the wait rounded up (0 when unknown).
func rateLimitSeconds(err error, note string) (int, bool) {
	if err == nil {
		return 0, false
	}
	var rl *trade.RateLimitError
	if errors.As(err, &rl) {
		return int(math.Ceil(rl.Wait.Seconds())), true
	}
	for _, text := range []string{err.Error(), note} {
		if !strings.Contains(strings.ToLower(text), "rate limit") {
			continue
		}
		if m := retryIn.FindStringSubmatch(text); m != nil {
			if d, perr := time.ParseDuration(m[1]); perr == nil {
				return int(math.Ceil(d.Seconds())), true
			}
		}
		return 0, true
	}
	return 0, false
}
