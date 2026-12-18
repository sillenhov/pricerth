package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"pricerth/internal/price"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

// The Details panel (overlay spec §7.4): what the price rests on, then
// everything that was diagnostics. Pure; no GTK.

// detailLine is one line of a section; Sources lines have three cells
// (source, price or status, listings), the others one.
type detailLine struct{ Cells []string }

// detailSection is a heading and its lines; the "What buyers pay for"
// section has Drivers instead.
type detailSection struct {
	Heading string
	Lines   []detailLine
	Drivers []driverLine
	Note    string // a quiet last line (Ash 12), "" for none
}

// driverLine is one thing buyers pay for: label, amount and a bar whose
// length is the weight the estimate gives the stat.
type driverLine struct {
	Label   string
	Amount  string
	BarPx   float64 // 0: no bar
	Key     bool    // "key" after the label, in Brass
	Ignored bool    // 0 units: no bar, "ignored"
}

// Driver bars: 2.0 units are 80 px; longer bars are cut at 80 px.
const (
	driverPxPerUnit = 40
	driverMaxPx     = 80
)

// Section headings.
const (
	headingGuide   = "Suggested asking prices"
	headingHistory = "Local price history"
	headingDrivers = "What buyers pay for"
	headingSources = "Sources"
	headingCause   = "Cause"
)

// textQualityDetails ends "What buyers pay for" when it lists a property
// compared as at 20 % quality and the item is below it (spec §7.4).
const textQualityDetails = "Defences and physical DPS are shown as at 20% quality, the way buyers compare them."

// atQuality20 are the driver labels of the properties the price compares
// as at 20 % quality (price.QualityNote).
var atQuality20 = map[string]bool{"Armour": true, "Evasion Rating": true, "Energy Shield": true,
	price.PropPhysicalDPS: true, price.PropTotalDPS: true}

// qualityNote is textQualityDetails when the user's item is below 20 %
// quality and one of lines is such a property; "" otherwise, and for a
// corrupted item, which the price compares as it is.
func (vm *viewModel) qualityNote(lines []driverLine) string {
	if vm.res == nil || vm.res.Mine == nil || vm.res.Mine.Quality >= 20 || vm.res.Mine.Corrupted {
		return ""
	}
	for _, l := range lines {
		if !l.Ignored && atQuality20[l.Label] {
			return textQualityDetails
		}
	}
	return ""
}

// driverLines are the result's drivers, in its order.
func (vm *viewModel) driverLines() []driverLine {
	if vm.res == nil {
		return nil
	}
	var out []driverLine
	for _, d := range vm.res.Drivers {
		l := driverLine{Label: d.Label, Amount: d.Amount, Key: d.Role == "key"}
		switch {
		case !finite(d.Units) || d.Units <= 0:
			l.Ignored = true
		default:
			l.BarPx = math.Min(d.Units*driverPxPerUnit, driverMaxPx)
		}
		out = append(out, l)
	}
	return out
}

func line(cells ...string) detailLine { return detailLine{Cells: cells} }

func (vm *viewModel) details() []detailSection {
	var secs []detailSection
	add := func(heading string, lines []detailLine) {
		if len(lines) > 0 {
			secs = append(secs, detailSection{Heading: heading, Lines: lines})
		}
	}
	// All of them, when the answer folded some ("2 more in Details.").
	if all := vm.allCautions(); len(all) > maxCautions {
		var lines []detailLine
		for _, c := range all {
			lines = append(lines, line(c))
		}
		add("Cautions", lines)
	}
	secs = append(secs, vm.priceDetails()...)
	if d := vm.driverLines(); len(d) > 0 {
		secs = append(secs, detailSection{Heading: headingDrivers, Drivers: d, Note: vm.qualityNote(d)})
	}
	if vm.state() == stateError {
		add(headingCause, []detailLine{line(sentence(vm.Error))})
	}
	add(headingSources, vm.sourceLines())
	add("Searches", vm.searchLines())
	if r := ratesLine(vm.Rates); r != "" {
		add("Rates", []detailLine{line(r)})
	}
	if l := vm.leagueName(); l != "" {
		add("League", []detailLine{line(l)})
	}
	add("Notes", vm.noteLines())
	add("Keys", vm.keyLines())
	return secs
}

func (vm *viewModel) estimateText(divine float64) string {
	rates := vm.rates()
	a, ok := rates.FromDivine(divine, vm.Unit)
	if !ok {
		a = price.Amount{Value: divine, Unit: price.UnitDivine}
	}
	// These figures are estimates. Fair market must read exactly like
	// the headline, including when the player switches currency.
	return toMoney(a, headlineSig(vm.headlineBasis()), rates).String()
}

func (vm *viewModel) priceDetails() []detailSection {
	if vm.res == nil {
		return nil
	}
	var secs []detailSection
	amount := vm.estimateText
	if p := vm.res.Suggestions; p != nil {
		q, f, h := amount(p.Quick), amount(p.Fair), amount(p.Patient)
		rows := []detailLine{line("Quick sale", q), line("Fair market", f), line("Patient sale", h)}
		switch {
		case q == h:
			rows = []detailLine{line("All three prices", f)}
		case q == f:
			rows = []detailLine{line("Quick sale or fair market", f), rows[2]}
		case f == h:
			rows = []detailLine{rows[0], line("Fair market or patient sale", f)}
		}
		note := fmt.Sprintf("Based on asking prices from %d sellers. Sale times are uncertain.", p.Sellers)
		secs = append(secs, detailSection{Heading: headingGuide, Lines: rows, Note: note})
	}
	if h := vm.res.History; h != nil && !vm.desk.hideHistory {
		rows := []detailLine{line(h.At.Local().Format("2 Jan 2006 · 15:04"), amount(h.Previous))}
		if h.Count > 1 {
			label := fmt.Sprintf("Range · %d prior checks", h.Count)
			val := amount(h.Min)
			if hi := amount(h.Max); hi != val {
				val += " – " + hi
			}
			rows = append(rows, line(label, val))
		}
		secs = append(secs, detailSection{Heading: headingHistory, Lines: rows, Note: "Your estimates for this item in the last 30 days, at current exchange rates."})
	}
	return secs
}

// keyWords are the Keys legend's words for the actions.
var keyWords = map[keyCommand]string{keyListings: "listings", keyCrafts: "crafts", keyTargets: "plan", keyFilters: "filters", keyTradeSite: "trade site", keyDetails: "details"}

// keyLines is the Keys legend: only keys whose action exists now.
func (vm *viewModel) keyLines() []detailLine {
	var acts []string
	for _, a := range vm.actions() {
		word := keyWords[a.Cmd]
		if a.Cmd == keyListings && strings.HasPrefix(a.Label, "Offers") {
			word = "offers"
		}
		acts = append(acts, a.Key+" "+word)
	}
	var out []detailLine
	if len(acts) > 0 {
		out = append(out, line(strings.Join(acts, " · ")))
	}
	closeKeys := "Esc, Q or right click close"
	if vm.pinned {
		closeKeys = "F2 unpins · Esc or Q close"
	}
	if vm.live != nil {
		closeKeys = "Esc or Q returns to popups"
		if vm.res != nil {
			closeKeys = "F2 pins a copy · " + closeKeys
		}
	}
	if vm.canSwitchUnit() {
		closeKeys = "E, C, D switch unit · " + closeKeys
	}
	return append(out, line(closeKeys))
}

// sourceLines: each source with its price in the display unit, or what went
// wrong.
func (vm *viewModel) sourceLines() []detailLine {
	var out []detailLine
	for _, s := range vm.sources {
		label := sourceLabel(s.Source)
		switch {
		case s.Err != nil:
			out = append(out, line(label, sourceProblem(s.Err, s.Source)))
		case s.Estimate.IsZero() && isMaintenance(s.Note):
			out = append(out, line(label, textDown))
		case s.Estimate.IsZero() && s.Pending:
			out = append(out, line(label, "searching…"))
		case s.Estimate.IsZero():
			what := "no price for this item"
			if n := strings.TrimSpace(strings.SplitN(s.Note, ";", 2)[0]); n != "" {
				what = n
			}
			out = append(out, line(label, what))
		default:
			a := s.Estimate
			if vm.Unit != "" {
				if c, ok := vm.rates().Convert(a, vm.Unit); ok {
					a = c
				}
			}
			// The trade search's price is an estimate; the others quote one,
			// an estimate of it once converted.
			sig := shownSig(sigQuoted, a.Unit != s.Estimate.Unit)
			if s.Source == price.SourceTrade {
				sig = sigEstimate
			}
			one, many := "listing", "listings"
			if s.Source == price.SourceExchange {
				one, many = "offer", "offers"
			}
			detail := ""
			switch {
			case s.Pending:
				detail = "searching…"
			case s.Listings > 0 && s.Total > s.Listings:
				detail = fmt.Sprintf("%s of %s %s", count(s.Listings), count(s.Total), many)
			case s.Listings > 0:
				detail = plural(s.Listings, one, many)
			}
			out = append(out, line(label, toMoney(a, sig, vm.rates()).String(), detail))
		}
	}
	return out
}

// searchLines are the trade searches that ran.
func (vm *viewModel) searchLines() []detailLine {
	s, ok := vm.source(price.SourceTrade)
	if !ok {
		return nil
	}
	var out []detailLine
	for _, t := range s.Tried {
		if l := searchLine(t, vm.rates()); l != "" {
			out = append(out, line(l))
		}
	}
	return out
}

var (
	reTried       = regexp.MustCompile(`^(.*): (\d+) listings?(?: \((\d+) excluded\))?(?:, ~([0-9.,]+) (\S+))?( \(used\))?$`)
	reTriedFailed = regexp.MustCompile(`^(.*?): failed: (.*)$`)
)

// searchNames are the ladder's search names as the Details panel writes them.
// "totals" is the search "near" replaced; kept for older results.
var searchNames = map[string]string{"exact": "Exact stats", "near": "All stats at 80 % or better", "totals": "Totals"}

// searchLine rewrites a SourceResult.Tried line as a sentence:
// "exact: 0 listings" → "Exact stats: 0 found.",
// "without X: 11 listings, ~10.0 divine (used)" → "Without X: 11 found, about 10 div, used for the price."
// The estimate has two significant digits.
func searchLine(s string, r price.Rates) string {
	s = strings.TrimSpace(s)
	what := func(w string) string {
		if n, ok := searchNames[w]; ok {
			return n
		}
		return capitalise(w)
	}
	if m := reTriedFailed.FindStringSubmatch(s); m != nil {
		return what(m[1]) + ": failed (" + strings.TrimSuffix(m[2], ".") + ")."
	}
	m := reTried.FindStringSubmatch(s)
	if m == nil {
		return sentence(s)
	}
	out := what(m[1]) + ": " + countText(m[2]) + " found"
	if m[3] != "" {
		out += ", " + countText(m[3]) + " left out"
	}
	if m[4] != "" {
		v, err := strconv.ParseFloat(strings.ReplaceAll(m[4], ",", ""), 64)
		if err == nil {
			out += ", about " + toMoney(price.Amount{Value: v, Unit: price.Unit(m[5])}, sigEstimate, r).String()
		}
	}
	if m[6] != "" {
		out += ", used for the price"
	}
	return out + "."
}

// reStatus finds an HTTP status at the start of an error text ("503 Service
// Unavailable") or after "HTTP ".
var reStatus = regexp.MustCompile(`(?:^|HTTP )([1-5]\d\d)\b`)

// sourceProblem says in a few words why a source failed: "not reachable
// (503)", "timed out", "rate limited (40 s)", "refused the search (400)".
func sourceProblem(err error, source string) string {
	if err == nil {
		return ""
	}
	if isMaintenance(err.Error()) {
		return textDown
	}
	if secs, ok := rateLimitSeconds(err, ""); ok {
		if secs > 0 {
			return fmt.Sprintf("rate limited (%d s)", secs)
		}
		return "rate limited"
	}
	if errors.Is(err, context.DeadlineExceeded) || shortError(err, source) == "timed out" {
		return "timed out"
	}
	status := 0
	var he *sources.HTTPError
	var ae *trade.APIError
	switch {
	case errors.As(err, &he):
		status = he.Status
	case errors.As(err, &ae):
		status = ae.Status
	default:
		if m := reStatus.FindStringSubmatch(shortError(err, source)); m != nil {
			status, _ = strconv.Atoi(m[1])
		}
	}
	switch {
	case status == 429:
		return "rate limited"
	case status >= 500:
		return fmt.Sprintf("not reachable (%d)", status)
	case status >= 400:
		return fmt.Sprintf("refused the search (%d)", status)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return "not reachable"
	}
	return shortError(err, source)
}

// countText puts thousands separators into a count read from text.
func countText(digits string) string {
	if n, err := strconv.Atoi(digits); err == nil {
		return count(n)
	}
	return digits
}

// ratesLine is "1 divine = 196 exalted = 30.8 chaos (poe.ninja)" (rates are
// quoted: three significant digits); "" without rates.
func ratesLine(r price.Rates) string {
	var parts []string
	if r.ExaltedPerDivine > 0 && finite(r.ExaltedPerDivine) {
		parts = append(parts, fmtNum(r.ExaltedPerDivine, sigQuoted)+" exalted")
	}
	if r.ChaosPerDivine > 0 && finite(r.ChaosPerDivine) {
		parts = append(parts, fmtNum(r.ChaosPerDivine, sigQuoted)+" chaos")
	}
	if len(parts) == 0 {
		return ""
	}
	s := "1 divine = " + strings.Join(parts, " = ")
	if r.Source != "" {
		s += " (" + r.Source + ")"
	}
	return s
}

// noteLines: the diagnostics of a result with a Basis (spec §9: only those),
// or, for an older result, the sources' notes one fact per line, as they
// come.
func (vm *viewModel) noteLines() []detailLine {
	if vm.res == nil {
		return nil
	}
	var out []detailLine
	seen := map[string]bool{}
	addNote := func(s string) {
		if s = sentence(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, line(s))
		}
	}
	if vm.newMode() {
		for _, d := range vm.res.Diagnostics {
			if d == "league auto-detected: "+vm.leagueName() {
				continue
			}
			addNote(d)
		}
		return out
	}
	for _, w := range vm.allCautions() {
		seen[w] = true
	}
	for _, s := range vm.sources {
		if s.Note == "" || s.Err != nil || s.Estimate.IsZero() {
			continue
		}
		for _, part := range strings.Split(s.Note, ";") {
			if part = strings.TrimSpace(part); part != "" {
				addNote(sourceLabel(s.Source) + ": " + part)
			}
		}
	}
	return out
}
