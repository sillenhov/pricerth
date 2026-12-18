package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/numfmt"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

// stderr is where the crafter reports an internal error (a recovered panic); tests swap it.
var stderr io.Writer = os.Stderr

// crafter runs the craft advisor for a checked item (craft spec §10): the S
// action of the overlay and --debug --crafts.
type crafter struct {
	budget    float64
	market    bool
	opts      price.Options
	deps      func() price.Deps                                                  // ready once the check has run
	engine    func() (*htc.Engine, error)                                        // built once (sync.Once) on first use
	newValuer func(ctx context.Context, res *price.Result) (craft.Valuer, error) // the price adapter; tests swap it
}

// newCrafter is a crafter for the check's opts and deps. build makes the
// engine (htc.New); it runs on the first advice, never before: loading the
// engine is slow, and a check without S must not pay for it.
func newCrafter(opts price.Options, deps func() price.Deps, build func() (*htc.Engine, error)) *crafter {
	c := &crafter{opts: opts, deps: deps, engine: sync.OnceValues(build)}
	c.newValuer = c.revaluer
	return c
}

// revaluer is the default newValuer: the check's listings through
// price.Revaluer. With none to value with (the No price state) it is nil,
// which the advisor reads as V14, not an error.
func (c *crafter) revaluer(ctx context.Context, res *price.Result) (craft.Valuer, error) {
	rv, err := price.NewRevaluer(ctx, res, c.opts, c.deps())
	if err != nil {
		return nil, nil
	}
	return priceValuer{rv}, nil
}

// advise works out the advice for res's item; report, when set, gets the
// advisor's status lines and its first pass. The error is the context's.
func (c *crafter) advise(ctx context.Context, res *price.Result, report func(string, *craft.Advice)) (*craft.Advice, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Pressing S may widen a thin pool (spec Revision 7), with at most price.MaxWidenSearches
	// (2) trade searches, price's own bound; the targeted searches of §6.2 stay off
	// (TargetedSearches 0), so the first pass is the advice. The advisor is told what the
	// headline above it is (a ceiling or a floor) and whether the currency price source is
	// switched off in the config (C2).
	in := craft.Inputs{Plan: true, CheckMarket: c.market, BudgetDivine: c.budget, Report: report, Widen: true, CostSourceOff: c.opts.DisableNinja}
	if res != nil {
		in.Item = res.Item
		in.HeadlineDivine, _ = res.Rates.ToDivine(res.Headline)
		in.PriceBound = priceBound(res.Basis)
	}
	if c.deps != nil {
		deps := c.deps()
		in.Rules = deps.Mods
		opts := c.opts
		if opts.League == "" && res != nil {
			opts.League = res.League
		}
		in.CurrencyCost = func(ctx context.Context, name string) (float64, bool) {
			return price.CheckedCost(ctx, deps, opts, res, name)
		}
	}
	if !craft.NeedsEngine(in.Item) {
		return craft.Advise(ctx, in)
	}
	v, err := c.newValuer(ctx, res)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		v = nil // nothing to value with: V14
	}
	in.Value = v
	if e, err := c.engine(); err != nil {
		in.EngineErr = err
	} else if e != nil {
		in.Engine = e
	} else {
		in.EngineErr = errors.New("no crafting engine")
	}
	return craft.Advise(ctx, in)
}

// priceBound is what a check's headline is for the advisor: "under X" (BasisBelow) a ceiling, "over
// X" (BasisAbove) a floor, anything else the item's price.
func priceBound(b price.Basis) craft.PriceBound {
	switch b {
	case price.BasisBelow:
		return craft.BoundCeiling
	case price.BasisAbove:
		return craft.BoundFloor
	}
	return craft.BoundNone
}

// run is the overlay's ui.CraftsFunc. A run its context cancelled returns
// Retry and no lines. Advice that says to press S again (the engine ran out
// of time) also asks for a retry, so the next S runs again.
func (c *crafter) run(ctx context.Context, res *price.Result, report func(ui.CraftStatus)) (out ui.CraftAdvice) {
	// A panic anywhere under the advisor (craft, the engine, the valuer, a build that panics
	// again on every S) must not take the overlay down: one line, and the next S runs again.
	defer func() {
		if p := recover(); p != nil {
			fmt.Fprintf(stderr, "pricerth: craft advisor: %v\n%s", p, debug.Stack())
			out = ui.CraftAdvice{Lines: []ui.CraftLine{{Kind: ui.CraftDetail, Text: internalError}}, Retry: true}
		}
	}()
	forward := func(status string, sofar *craft.Advice) {
		if report == nil {
			return
		}
		s := ui.CraftStatus{Text: status}
		if sofar != nil {
			a := renderAdvice(sofar, res)
			s.Advice = &a
		}
		report(s)
	}
	a, err := c.advise(ctx, res, forward)
	if err != nil || a == nil {
		return ui.CraftAdvice{Retry: true}
	}
	retry := a.Verdict.ID == craft.VNoAdvice && a.Verdict.Reason == craft.EngineTimeout
	if c.deps != nil && !retry && res != nil && res.Item != nil && res.Item.Rarity == parser.RarityRare {
		deps := c.deps()
		opts := c.opts
		if opts.League == "" {
			opts.League = res.League
		}
		a.Preparation = craft.CheckPreparation(ctx, res, deps, func(ctx context.Context, name string) (float64, bool) {
			return price.CheckedCost(ctx, deps, opts, res, name)
		})
	}
	out = renderAdvice(a, res)
	out.Retry = retry
	return out
}

// Render every available currency from the same result. Switching the
// display unit never runs the engine or looks up an exchange rate again.
func renderAdvice(a *craft.Advice, res *price.Result) ui.CraftAdvice {
	out := ui.CraftAdvice{Lines: uiLines(craft.Render(a, moneyFor(res)))}
	if a != nil {
		out.UpgradeOnly = a.Verdict.ID == craft.VBase && a.PriceBound != craft.BoundCeiling
		for _, f := range a.Finishes {
			q := ui.FinishPrice{Name: f.Name, Summary: f.Summary, Cost: f.Cost, Known: f.Known}
			q.Limit = a.BudgetDivine
			if u := f.FollowUp; u != nil {
				q.Second, q.SecondCost, q.SecondKnown = u.Name, u.Each, u.Known
			}
			for _, u := range f.Uses {
				if q.Materials != "" {
					q.Materials += " + "
				}
				q.Materials += u.Name
			}
			if f.Sanctify != nil && f.Sanctify.Samples > 0 {
				q.Samples, q.Values = f.Sanctify.Samples, f.Sanctify.Values
				q.Low, q.High = f.Sanctify.Low, f.Sanctify.High
			}
			out.Finishes = append(out.Finishes, q)
		}
	}
	if res == nil || res.Headline.IsZero() {
		return out
	}
	for _, u := range []price.Unit{price.UnitDivine, price.UnitExalted, price.UnitChaos} {
		if u == res.Headline.Unit {
			continue
		}
		if _, ok := res.Rates.FromDivine(1, u); !ok {
			continue
		}
		if out.ByUnit == nil {
			out.ByUnit = map[price.Unit][]ui.CraftLine{}
		}
		out.ByUnit[u] = uiLines(craft.Render(a, craftMoney(res.Rates, u)))
	}
	return out
}

// internalError is the panel's one line after a recovered panic.
const internalError = "The craft advisor stopped with an internal error."

// craftsFor is the overlay's Crafts action for item: nil unless the item is
// of a kind that gets S (craft.Offered). It builds nothing: the engine is
// made on the first S.
func craftsFor(item *parser.Item, c *crafter) ui.CraftsFunc {
	if item == nil || c == nil || !craft.Offered(item) {
		return nil
	}
	return c.run
}

// uiKinds maps the advisor's line kinds to the panel's.
var uiKinds = map[craft.LineKind]ui.CraftLineKind{
	craft.LineVerdict: ui.CraftVerdict,
	craft.LineFact:    ui.CraftFact,
	craft.LineDetail:  ui.CraftDetail,
	craft.LineHeading: ui.CraftHeading,
	craft.LineStep:    ui.CraftStep,
	craft.LineNote:    ui.CraftNote,
}

// uiLines converts the advisor's lines to the Crafts panel's: the kind by
// name, Right as the right column (Cost); text, indent, gain and details as
// they are. A kind the panel does not know is shown as a detail.
func uiLines(lines []craft.Line) []ui.CraftLine {
	out := make([]ui.CraftLine, 0, len(lines))
	for _, l := range lines {
		k, ok := uiKinds[l.Kind]
		if !ok {
			k = ui.CraftDetail
		}
		out = append(out, ui.CraftLine{Page: l.Page, Hint: l.Hint, Kind: k, Summary: l.SummaryFact(), Text: l.Text, Indent: l.Indent, Cost: l.Right, Gain: l.Gain, Details: l.Details})
	}
	return out
}

// moneyFor formats the advisor's divine amounts in the unit of the check's
// headline (divine without one), with the overlay's money rules: under 0.01
// of that unit an amount moves to a smaller unit or reads the other way
// round.
func moneyFor(res *price.Result) craft.Money {
	unit := price.UnitDivine
	var r price.Rates
	if res != nil {
		r = res.Rates
		if !res.Headline.IsZero() && res.Headline.Unit != "" {
			unit = res.Headline.Unit
		}
	}
	return craftMoney(r, unit)
}

func craftMoney(r price.Rates, unit price.Unit) craft.Money {
	conv := converter(r)
	return func(divine float64, sig int) string {
		v, u := divine, price.UnitDivine
		if a, ok := r.FromDivine(divine, unit); ok {
			v, u = a.Value, unit
		}
		return numfmt.ToMoney(v, numfmt.Unit(u), sig, conv).String()
	}
}

// converter is r as a numfmt.Converter.
func converter(r price.Rates) numfmt.Converter {
	return func(v float64, from, to numfmt.Unit) (float64, bool) {
		c, ok := r.Convert(price.Amount{Value: v, Unit: price.Unit(from)}, price.Unit(to))
		return c.Value, ok
	}
}

// priceValuer adapts *price.Revaluer to craft.Valuer.
type priceValuer struct{ rv *price.Revaluer }

var _ craft.Valuer = priceValuer{}

func (p priceValuer) Value(it *parser.Item) craft.Valuation { return craftValuation(p.rv.Value(it)) }

func (p priceValuer) Widen(ctx context.Context, wait func(time.Duration)) (int, []string, error) {
	return p.rv.Widen(ctx, wait)
}

func (p priceValuer) OutcomeAsks(ctx context.Context, it *parser.Item, wait func(time.Duration)) ([]float64, error) {
	return p.rv.OutcomeAsks(ctx, it, wait)
}

func (p priceValuer) Search(ctx context.Context, it *parser.Item, wait func(time.Duration)) (int, error) {
	return p.rv.Search(ctx, it, wait)
}

func (p priceValuer) Cost(ctx context.Context, name string) (float64, bool) {
	return p.rv.Cost(ctx, name)
}

func (p priceValuer) Replaceable(it *parser.Item) []int { return p.rv.Replaceable(it) }

var (
	_ craft.Modeler      = priceValuer{}
	_ craft.WidenChecker = priceValuer{}
)

// CanWiden says whether the Revaluer's Widen would send a search, so the advisor shows its
// widening line only then.
func (p priceValuer) CanWiden() bool { return p.rv.CanWiden() }

// Model is the Revaluer's value model (spec Revision 5) for the --debug line.
func (p priceValuer) Model() craft.ValueModel {
	b, n, fitted, hasFit, v0 := p.rv.Model()
	return craft.ValueModel{Slope: b, Listings: n, Fitted: fitted, HasFit: hasFit, Now: v0}
}

// craftValuation is v as the advisor's Valuation: confidence and the reason
// it is not valued mapped by name. A valuation without a positive, finite
// value, or with a reason this adapter does not know (Revaluer.Value gives
// Unpriced "no support" when the check has no value to scale), is no value:
// the zero Valuation, which the advisor reads as an outcome it could not
// value ("no price for this item"), never as worth 0.
func craftValuation(v price.Valuation) craft.Valuation {
	out := craft.Valuation{Divine: v.Divine, Low: v.Low, High: v.High, Support: v.Support, Listings: v.Listings}
	switch v.Confidence {
	case price.ConfidenceHigh:
		out.Confidence = craft.High
	case price.ConfidenceMedium:
		out.Confidence = craft.Medium
	case price.ConfidenceLow:
		out.Confidence = craft.Low
	}
	switch v.Unpriced {
	case "":
		if !(v.Divine > 0) || math.IsInf(v.Divine, 0) {
			return craft.Valuation{}
		}
	case price.UnpricedDPS:
		out.Unpriced = craft.PricedByDPS
	case price.UnpricedDefences:
		out.Unpriced = craft.PricedByDefences
	case price.UnpricedNoStat:
		out.Unpriced = craft.NoTradeStat
	default:
		return craft.Valuation{}
	}
	return out
}

// flagError is the error of flags that do not go together.
func flagError(f checkFlags) error {
	if f.crafts && !f.debug {
		return errors.New("--crafts needs --debug")
	}
	return nil
}

// printCrafts writes the --debug --crafts output (craft spec §10): the panel
// as text, the advisor's tables and the engine's build.
func printCrafts(w io.Writer, ctx context.Context, c *crafter, res *price.Result) {
	fmt.Fprint(w, "\n=== crafts ===\n")
	if res == nil {
		fmt.Fprint(w, "crafts: no result to value with\n")
		return
	}
	defer func() {
		if p := recover(); p != nil {
			fmt.Fprintf(w, "crafts: internal error: %v\n", p)
			fmt.Fprintf(stderr, "%s", debug.Stack())
		}
	}()
	a, err := c.advise(ctx, res, nil)
	if err != nil {
		fmt.Fprintf(w, "crafts: %v\n", err)
		return
	}
	money := moneyFor(res)
	if err := craft.WriteText(w, craft.Render(a, money)); err != nil {
		return
	}
	if err := craft.Debug(w, a, money); err != nil {
		return
	}
	fmt.Fprint(w, "--- engine ---\n")
	if !craft.NeedsEngine(res.Item) {
		fmt.Fprintln(w, "No modifier roll table needed.")
		return
	}
	e, err := c.engine()
	if err != nil || e == nil {
		fmt.Fprintf(w, "not loaded: %v\n", err)
		return
	}
	u := e.Upstream()
	fmt.Fprintf(w, "POE2 How To Craft %s (%s), patch %s\n", u.Commit, u.CommitDate.UTC().Format("2006-01-02"), e.Patch())
}
