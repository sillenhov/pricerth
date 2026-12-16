package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
)

// ---- --dry-run: the searches a check would run -------------------------------

// printDryRunPlan prints the plan plan() builds for item, or for an item
// that is never searched (a quest item) that it is not, without building a
// plan.
func printDryRunPlan(w io.Writer, item *parser.Item, plan func() *trade.Plan) {
	if price.IsQuestItem(item) {
		fmt.Fprintln(w, "\n=== plan ===")
		fmt.Fprintln(w, "not searched: quest item")
		return
	}
	printPlan(w, plan())
}

// printPlan prints the plan's searches, one line each: the exact search, the
// ladder stats in priority order with their value units and the ladder's
// near, top-2, all and loose searches.
func printPlan(w io.Writer, p *trade.Plan) {
	fmt.Fprintln(w, "\n=== plan ===")
	switch {
	case p == nil:
		fmt.Fprintln(w, "no plan")
		return
	case p.Exchange != nil:
		b, _ := json.Marshal(p.Exchange)
		fmt.Fprintf(w, "exchange: %s\n", b)
		return
	case p.Search == nil:
		fmt.Fprintln(w, "no search")
		return
	}
	fmt.Fprintf(w, "exact: %s\n", describeQuery(p.Search.Query))
	for _, s := range p.Mods.Skipped {
		fmt.Fprintf(w, "not searched: %s\n", s)
	}
	for _, s := range p.Warnings {
		fmt.Fprintf(w, "warning: %s\n", s)
	}
	if fs := p.HigherLevel; fs != nil { // a corrupted gem's, sent when the exact search finds none
		fmt.Fprintf(w, "at a higher level (when none is listed at its level): %s\n", describeQuery(fs.Search.Query))
	}
	if fs := p.FewerSockets; fs != nil { // a unique's or a corrupted gem's, sent when the searches above find none
		when := "when none is listed"
		if p.HigherLevel != nil {
			when = "when neither finds one" // a gem's, after the higher-level search
		}
		fmt.Fprintf(w, "with one socket fewer (%s): %s\n", when, describeQuery(fs.Search.Query))
	}
	l := p.Ladder
	if l == nil {
		fmt.Fprintln(w, "ladder: none")
		return
	}
	stats := l.Stats()
	fmt.Fprintln(w, "ladder stats (priority order):")
	for i, s := range stats {
		fmt.Fprintln(w, ladderStatLine(i+1, s))
	}
	// The ladder's searches in the order a check may send them, each as it is sent (its
	// fractured_item included): near at 90 % only when near prices with more listings than it
	// read, loose only when the core does not price, tightening only when it does. A search that
	// repeats an earlier one says so.
	fmt.Fprintln(w, "ladder searches (in climbing order):")
	for _, s := range price.PlannedLadder(l) {
		same := ""
		if s.Repeats != "" {
			same = "; same search as " + s.Repeats
		}
		fmt.Fprintf(w, "%s (%s; tried as %q%s): %s\n", s.Step, s.Search.Kind, s.What, same, describeQuery(s.Search.Search.Query))
	}
}

// ladderStatLine is "  <i>. <label> (tier <n>[, valuable|, minor], <u> units)";
// "tier ?" when the tier is unknown.
func ladderStatLine(i int, s trade.LadderStat) string {
	tier := "tier ?"
	if s.Tier > 0 {
		tier = fmt.Sprintf("tier %d", s.Tier)
	}
	switch {
	case s.Valuable:
		tier += ", valuable"
	case s.Minor:
		tier += ", minor"
	}
	return fmt.Sprintf("  %d. %s (%s, %.2f units)", i, s.Label, tier, s.Units)
}

// describeQuery is a search on one line: name, base type, category, the stat
// filters ("id ≥ min") and the other filters ("es ≥ 314", "corrupted=false").
func describeQuery(q trade.Query) string {
	var parts []string
	if q.Name != "" {
		parts = append(parts, fmt.Sprintf("name %q", q.Name))
	}
	if q.Type != "" {
		parts = append(parts, fmt.Sprintf("type %q", q.Type))
	}
	if g := q.Filters[trade.GroupType]; g != nil && g.Filters["category"].Option != "" {
		parts = append(parts, "category "+g.Filters["category"].Option)
	}
	for _, g := range q.Stats {
		prefix := ""
		if g.Type != "and" {
			prefix = g.Type + ": "
		}
		for _, f := range g.Filters {
			s := prefix + f.ID
			if v := f.Value; v != nil {
				s += bounds(v.Min, v.Max)
				if v.Option != 0 {
					s += "=" + strconv.Itoa(v.Option)
				}
			}
			parts = append(parts, s)
		}
	}
	groups := make([]string, 0, len(q.Filters))
	for id := range q.Filters {
		groups = append(groups, id)
	}
	sort.Strings(groups)
	for _, gid := range groups {
		g := q.Filters[gid]
		ids := make([]string, 0, len(g.Filters))
		for id := range g.Filters {
			if gid == trade.GroupType && id == "category" {
				continue
			}
			ids = append(ids, id)
		}
		sort.Strings(ids)
		if i := slices.Index(ids, "aps"); i >= 0 && gid == trade.GroupEquipment {
			// After the DPS bounds it goes with (spec 7.2b).
			ids = append(slices.Delete(ids, i, i+1), "aps")
		}
		for _, id := range ids {
			f := g.Filters[id]
			s := id + bounds(f.Min, f.Max)
			if f.Option != "" {
				s += "=" + f.Option
			}
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

// bounds is " ≥ min" and/or " ≤ max"; " = n" when both are n (a corrupted gem's level, a
// waystone's tier).
func bounds(lo, hi *float64) string {
	if lo != nil && hi != nil && *lo == *hi {
		return " = " + strconv.FormatFloat(*lo, 'f', -1, 64)
	}
	s := ""
	if lo != nil {
		s += " ≥ " + strconv.FormatFloat(*lo, 'f', -1, 64)
	}
	if hi != nil {
		s += " ≤ " + strconv.FormatFloat(*hi, 'f', -1, 64)
	}
	return s
}

// ---- --json: the result for scripts ------------------------------------------

type jsonAmount struct {
	Amount float64 `json:"amount"`
	Unit   string  `json:"unit"`
}

type jsonItem struct {
	Name   string `json:"name"`
	Base   string `json:"base"`
	Class  string `json:"class"`
	Rarity string `json:"rarity"`
}

type jsonRates struct {
	ExaltedPerDivine float64 `json:"exaltedPerDivine"`
	ChaosPerDivine   float64 `json:"chaosPerDivine"`
}

type jsonOwnListing struct {
	Inferred bool    `json:"inferred,omitempty"`
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Divine   float64 `json:"divine"`
	Indexed  string  `json:"indexed,omitempty"`
	Stuck    bool    `json:"stuck"`
}

type jsonEntry struct {
	ID     string  `json:"id"`     // trade item id
	Divine float64 `json:"divine"` // price in divines (0 = unknown)
	Status string  `json:"status"` // price.ListingStatus
}

type jsonSource struct {
	Source     string      `json:"source"`
	Estimate   jsonAmount  `json:"estimate"`
	Low        jsonAmount  `json:"low"`
	High       jsonAmount  `json:"high"`
	Listings   int         `json:"listings"`
	Total      int         `json:"total"`
	Confidence string      `json:"confidence"`
	URL        string      `json:"url"`
	Note       string      `json:"note"`
	Error      string      `json:"error"`
	Tried      []string    `json:"tried"`
	Entries    []jsonEntry `json:"entries"`
}

type jsonDriver struct {
	Label  string  `json:"label"`
	Amount string  `json:"amount"`
	Units  float64 `json:"units"`
	Role   string  `json:"role"`
}

// jsonCompared is a listing compared with the user's item.
type jsonCompared struct {
	ID       string  `json:"id"`
	Divine   float64 `json:"divine"`
	Status   string  `json:"status"`
	Standing string  `json:"standing"` // price.Standing
	Gap      string  `json:"gap"`
	Match    float64 `json:"match"`   // 0..1
	Deficit  float64 `json:"deficit"` // value units it has less than the user's item
	Surplus  float64 `json:"surplus"` // value units it has more
	// Extra is the part of Surplus from stats only the listing has, before
	// the estimator's surplus weight; Units is the listing's value units in
	// all.
	Extra   float64 `json:"extra"`
	Units   float64 `json:"units"`
	Sets    bool    `json:"sets"`
	Stuck   bool    `json:"stuck"`
	Indexed string  `json:"indexed"` // RFC 3339; "" if unknown
}

// jsonOutput is what `pricerth check --json` prints. Every field is always
// present; empty lists are [].
type jsonOutput struct {
	Suggestions      *price.ListingPrices `json:"listingPrices,omitempty"`
	History          *price.PriceHistory  `json:"history,omitempty"`
	Item             jsonItem             `json:"item"`
	Headline         jsonAmount           `json:"headline"`
	Low              jsonAmount           `json:"low"`
	High             jsonAmount           `json:"high"`
	Divine           float64              `json:"divine"` // the headline in divines; 0 when it cannot be converted
	Confidence       string               `json:"confidence"`
	Listings         int                  `json:"listings"`
	HeadlineSource   string               `json:"headlineSource"`
	Rates            jsonRates            `json:"rates"`
	Warnings         []string             `json:"warnings"` // cautions, then diagnostics
	Sources          []jsonSource         `json:"sources"`
	Basis            string               `json:"basis"` // price.Basis
	ConfidenceReason string               `json:"confidenceReason"`
	Like             int                  `json:"like"`
	League           string               `json:"league"`
	Cautions         []string             `json:"cautions"`
	BetterBound      bool                 `json:"betterBound"` // a clearly better listing bounds the headline
	// BoundKind and BoundReason: why the headline is a bound and not the item's own price
	// (price.BoundKind; its sentence, never in cautions); omitted when it is.
	BoundKind   string          `json:"boundKind,omitempty"`
	BoundReason string          `json:"boundReason,omitempty"`
	Diagnostics []string        `json:"diagnostics"`
	Drivers     []jsonDriver    `json:"drivers"`
	OwnListing  *jsonOwnListing `json:"ownListing,omitempty"`
	Compared    []jsonCompared  `json:"compared"`
	Slope       float64         `json:"slope"` // the trade pool's fitted log₁₀ divine per unit; 0 without a pool
	Params      jsonParams      `json:"params"`
	Untradeable bool            `json:"untradeable,omitempty"` // a quest item: nothing was searched
}

// jsonParams are the estimator's constants the result was computed with
// (price.Estimator); freshAge is in seconds.
type jsonParams struct {
	MaxCorrection float64 `json:"maxCorrection"`
	SlopeFloor    float64 `json:"slopeFloor"`
	SurplusWeight float64 `json:"surplusWeight"`
	FreshAge      float64 `json:"freshAge"`
	FreshFactor   float64 `json:"freshFactor"`
	// SlopeThin is the slope a pool too thin to fit is given. The other four
	// are the craft advisor's: the weight of that prior when the fitted slope
	// is shrunk towards it, the factor of the low and high value of a changed
	// item, and the bounds of the slope a changed item is valued with.
	SlopeThin        float64 `json:"slopeThin"`
	SlopePriorWeight float64 `json:"slopePriorWeight"`
	HypSlopeSpread   float64 `json:"hypSlopeSpread"`
	HypSlopeMin      float64 `json:"hypSlopeMin"`
	HypSlopeMax      float64 `json:"hypSlopeMax"`
}

func jsonAmountOf(a price.Amount) jsonAmount {
	return jsonAmount{Amount: a.Value, Unit: string(a.Unit)}
}

// jsonResult is res in the --json shape.
func jsonResult(res *price.Result) jsonOutput {
	out := jsonOutput{
		Suggestions: res.Suggestions, History: res.History,
		Headline: jsonAmountOf(res.Headline), Low: jsonAmountOf(res.Low), High: jsonAmountOf(res.High),
		Confidence: string(res.Confidence), Listings: res.Listings, HeadlineSource: res.HeadlineSource,
		Rates:    jsonRates{ExaltedPerDivine: res.Rates.ExaltedPerDivine, ChaosPerDivine: res.Rates.ChaosPerDivine},
		Warnings: append([]string{}, res.Warnings...),
		Sources:  []jsonSource{},
		Basis:    string(res.Basis), ConfidenceReason: res.ConfidenceReason, Like: res.Like, League: res.League,
		Untradeable: res.Untradeable,
		Cautions:    append([]string{}, res.Cautions...),
		BetterBound: res.BetterBound,
		BoundKind:   string(res.BoundKind), BoundReason: res.BoundReason,
		Diagnostics: append([]string{}, res.Diagnostics...),
		Drivers:     []jsonDriver{},
		Compared:    []jsonCompared{},
	}
	if l := res.OwnListing; l != nil {
		out.OwnListing = &jsonOwnListing{Inferred: l.Inferred, Amount: l.Amount, Currency: l.Currency, Divine: l.Divine, Stuck: l.Stuck}
		if !l.Indexed.IsZero() {
			out.OwnListing.Indexed = l.Indexed.UTC().Format(time.RFC3339)
		}
	}
	for _, d := range res.Drivers {
		out.Drivers = append(out.Drivers, jsonDriver{Label: d.Label, Amount: d.Amount, Units: d.Units, Role: d.Role})
	}
	for _, l := range res.Compared {
		c := jsonCompared{ID: l.ID, Divine: l.Divine, Status: string(l.Status), Standing: string(l.Standing), Gap: l.Gap,
			Sets: l.Sets, Stuck: l.Stuck}
		if l.Cmp != nil {
			c.Match, c.Deficit, c.Surplus = l.Cmp.Match, l.Cmp.Deficit, l.Cmp.Surplus
			c.Extra, c.Units = l.Cmp.ListingOnly, l.Cmp.Units
		}
		if !l.Indexed.IsZero() {
			c.Indexed = l.Indexed.UTC().Format(time.RFC3339)
		}
		out.Compared = append(out.Compared, c)
	}
	_, out.Slope = price.PoolFit(res)
	e := price.Estimator()
	out.Params = jsonParams{MaxCorrection: e.MaxCorrection, SlopeFloor: e.SlopeFloor, SurplusWeight: e.SurplusWeight,
		FreshAge: e.FreshAge.Seconds(), FreshFactor: e.FreshFactor,
		SlopeThin: e.SlopeThin, SlopePriorWeight: e.SlopePriorWeight, HypSlopeSpread: e.HypSlopeSpread,
		HypSlopeMin: e.HypSlopeMin, HypSlopeMax: e.HypSlopeMax}
	if it := res.Item; it != nil {
		out.Item = jsonItem{Name: it.Name, Base: it.BaseType, Class: it.Class, Rarity: string(it.Rarity)}
	}
	if !res.Headline.IsZero() {
		if d, ok := res.Rates.ToDivine(res.Headline); ok {
			out.Divine = d
		}
	}
	for _, s := range res.Sources {
		js := jsonSource{
			Source: s.Source, Estimate: jsonAmountOf(s.Estimate), Low: jsonAmountOf(s.Low), High: jsonAmountOf(s.High),
			Listings: s.Listings, Total: s.Total, Confidence: string(s.Confidence), URL: s.URL, Note: s.Note,
			Tried: append([]string{}, s.Tried...), Entries: []jsonEntry{},
		}
		if s.Err != nil {
			js.Error = s.Err.Error()
		}
		for _, e := range s.Entries {
			js.Entries = append(js.Entries, jsonEntry{ID: e.ID, Divine: e.Divine, Status: string(e.Status)})
		}
		out.Sources = append(out.Sources, js)
	}
	return out
}

// ---- --debug: what the price rests on ----------------------------------------

// printOutcome prints, after the sources, what res's price rests on: the
// basis (with the pool's like count, support and slope when it was
// compared), the bound, the cautions, the compared listings
// (`{price} {standing} {match}% {age} {gap}`, with the one that sets the
// price, stuck and incomparable ones marked) and what buyers pay for.
func printOutcome(w io.Writer, res *price.Result, support, slope float64, now time.Time) {
	if !res.EstimatedAt.IsZero() {
		now = res.EstimatedAt
	}
	basis := string(res.Basis)
	if basis == "" {
		basis = "none"
	}
	switch res.Basis {
	case price.BasisSimilar, price.BasisBelow, price.BasisAbove:
		basis += fmt.Sprintf(" (%d like yours, support %s, slope %s)", res.Like, shortNumber(support, 1), shortNumber(slope, 2))
	}
	fmt.Fprintf(w, "\nbasis: %s\n", basis)
	if p := res.Suggestions; p != nil {
		fmt.Fprintf(w, "suggested asks (divine): quick %.3g, fair %.3g, patient %.3g (%d sellers)\n", p.Quick, p.Fair, p.Patient, p.Sellers)
	}
	if h := res.History; h != nil {
		fmt.Fprintf(w, "local estimates (divine): previous %.3g at %s, range %.3g–%.3g from %d prior checks\n", h.Previous, h.At.UTC().Format(time.RFC3339), h.Min, h.Max, h.Count)
	}
	if l := res.OwnListing; l != nil {
		label := "this item"
		if l.Inferred {
			label = "exact copy"
		}
		fmt.Fprintf(w, "%s (excluded): %g %s, age %s, stuck=%t\n", label, l.Amount, l.Currency, listedAge(l.Indexed, now), l.Stuck)
	}
	if res.BoundKind != price.BoundNone {
		fmt.Fprintf(w, "bound: %s: %s\n", res.BoundKind, res.BoundReason)
	}
	for _, c := range res.Cautions {
		fmt.Fprintf(w, "caution: %s\n", c)
	}
	if len(res.Compared) > 0 {
		fmt.Fprintf(w, "\n=== compared (%d) ===\n", len(res.Compared))
	}
	for _, l := range res.Compared {
		match := 0.0
		if l.Cmp != nil {
			match = l.Cmp.Match
		}
		var marks []string
		if l.Sets {
			marks = append(marks, "sets the price")
		}
		if l.Stuck {
			marks = append(marks, "stuck")
		}
		if l.Status != price.ListingUsed {
			marks = append(marks, string(l.Status))
		}
		line := fmt.Sprintf("  %s %s  %s  %.0f%%  %s  %s", shortNumber(l.Amount, 4), l.Currency, l.Standing, match*100, listedAge(l.Indexed, now), l.Gap)
		if len(marks) > 0 {
			line += "  [" + strings.Join(marks, ", ") + "]"
		}
		fmt.Fprintln(w, line)
	}
	if len(res.Drivers) > 0 {
		fmt.Fprintf(w, "\nwhat buyers pay for:\n")
	}
	for _, d := range res.Drivers {
		fmt.Fprintln(w, strings.TrimRight(fmt.Sprintf("  %.2f  %s  %s  %s", d.Units, d.Label, d.Amount, d.Role), " "))
	}
}

// shortNumber is v rounded to at most decimals places, without trailing zeros.
func shortNumber(v float64, decimals int) string {
	p := math.Pow(10, float64(decimals))
	return strconv.FormatFloat(math.Round(v*p)/p, 'f', -1, 64)
}

// listedAge is how long ago a listing was indexed: "40 min", "26 h", "3 d";
// "?" if unknown.
func listedAge(indexed, now time.Time) string {
	if indexed.IsZero() {
		return "?"
	}
	switch age := now.Sub(indexed); {
	case age < time.Hour:
		return fmt.Sprintf("%d min", int(age.Minutes()))
	case age < 48*time.Hour:
		return fmt.Sprintf("%d h", int(age.Hours()))
	default:
		return fmt.Sprintf("%d d", int(age.Hours()/24))
	}
}

// shortItemID is the first 8 characters of a trade item id: enough to tell
// the listings of a --debug dump apart, which name no seller.
func shortItemID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
