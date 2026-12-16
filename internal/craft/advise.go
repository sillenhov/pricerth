package craft

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"pricerth/internal/htc"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
)

// Advise works out the advice for the checked item: the gates of spec §4.2, then every step the engine
// lists less the advisor's own rules (§5), each outcome valued as a hypothetical item (§6), the numbers
// and the verdict (§6.3–6.5). The error is ctx.Err() only: a cancelled advice returns nil.
func Advise(ctx context.Context, in Inputs) (*Advice, error) {
	a, err := standardAdvice(ctx, in)
	if err != nil || a == nil || in.Item == nil {
		return a, err
	}
	ad := &advisor{ctx: ctx, in: in, p: in.Item, costs: map[string]Use{}}
	if err := ad.finishing(a); err != nil {
		return nil, err
	}
	return a, nil
}

func standardAdvice(ctx context.Context, in Inputs) (*Advice, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := in.Item
	a := &Advice{Final: true, BudgetDivine: in.BudgetDivine, PriceBound: in.PriceBound, CostSourceOff: in.CostSourceOff}
	if p == nil {
		a.Verdict = Verdict{ID: VClass}
		return a, nil
	}
	a.Class = strings.ToLower(p.Class)
	if v, stop := itemGate(p); stop {
		a.Verdict = v
		return a, nil
	}
	if in.Engine == nil {
		a.Verdict = engineFailure(in.EngineErr)
		a.Reasons = []string{"the crafting engine was not built"}
		if in.EngineErr != nil {
			a.Reasons = []string{in.EngineErr.Error()}
		}
		return a, nil
	}
	a.Patch = in.Engine.Patch()
	report(ctx, in, statusStart, nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	it, err := in.Engine.Read(p)
	switch {
	case errors.Is(err, htc.ErrNotItem):
		a.Verdict, a.Reasons = Verdict{ID: VClass, Text: p.Class}, []string{err.Error()}
		return a, nil
	case err != nil:
		a.Verdict, a.Reasons = engineFailure(err), []string{err.Error()}
		return a, nil
	}
	if v, reasons, stop := readGate(p, it, classKnown(it)); stop {
		a.Verdict, a.Reasons = v, reasons
		return a, nil
	}
	a.Quality = p.Quality
	a.QualityNote = slices.Contains(qualityClasses, it.Category) && p.Quality < modvalue.FullQuality

	ad := &advisor{ctx: ctx, in: in, p: p, it: it, rules: in.Rules, base: *a,
		cache: rollCache{}, memo: map[string]Valuation{}, costs: map[string]Use{}, vals: map[*variant][]Valuation{}}
	if ad.rules == nil {
		ad.rules = modvalue.Default()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.Rarity == parser.RarityNormal || p.Rarity == parser.RarityMagic {
		return ad.baseOptions()
	}
	if stop, err := ad.catalogue(); err != nil {
		return nil, err
	} else if stop != nil {
		return stop, nil
	}
	if in.Value != nil {
		// A thin pool is widened once, before anything is valued (spec Revision 7).
		if err := ad.widen(); err != nil {
			return nil, err
		}
		// The item itself must have a value: every number of a step is against it. The valuation
		// is memoised for the pass.
		v0, err := ad.value(ad.p, memoKey(ad.p))
		if err != nil {
			return nil, err
		}
		if !nowValued(v0) {
			stop := ad.base
			stop.Verdict, stop.Blocked = Verdict{ID: VNoAdvice, Reason: NowNotValued}, nil // no rows
			stop.Reasons = append(slices.Clone(stop.Reasons), "the checked item has no value from the check's listings")
			return &stop, nil
		}
	}
	if in.Value == nil {
		if err := ad.pass(false); err != nil {
			return nil, err
		}
		return ad.build(Valuation{}, true), nil
	}
	if err := ad.pass(true); err != nil {
		return nil, err
	}
	if ad.searchLimit() == 0 {
		return ad.finish()
	}
	cands := ad.candidates()
	if len(cands) == 0 {
		return ad.finish()
	}
	sofar := ad.build(ad.v0, false)
	sofar.Final = false
	lines, added, err := ad.search(cands, sofar)
	if err != nil {
		return nil, err
	}
	if added > 0 {
		ad.memo = map[string]Valuation{}
		if err := ad.pass(true); err != nil {
			return nil, err
		}
	}
	final, err := ad.finish()
	if err != nil {
		return nil, err
	}
	final.Searches = append(final.Searches, lines...)
	return final, nil
}

// widen asks the Valuer to widen a thin pool (spec Revision 7) when Inputs.Widen is set. The
// progress line is shown only when the pool is thin and a search can be sent: a thin model (the
// Valuer's Model: no fitted slope or fewer than WidenBelow listings; a Valuer without a model
// counts as thin), the test Widen applies itself, and a Valuer that can widen (WidenChecker;
// without it, it counts as one that can). A pool that is not thin shows nothing and waits for
// nothing. What Widen sent, and its error, go to --debug (Advice.Searches); an error is not the
// advice's: it goes on with the pool it has. A cancelled context ends the advice with the
// context's error.
func (ad *advisor) widen() error {
	if !ad.in.Widen {
		return nil
	}
	if err := ad.ctx.Err(); err != nil {
		return err
	}
	thin := true
	if m, ok := ad.in.Value.(Modeler); ok {
		model := m.Model()
		thin = !model.HasFit || model.Listings < WidenBelow
	}
	if c, ok := ad.in.Value.(WidenChecker); ok && thin {
		thin = c.CanWiden()
	}
	if thin {
		report(ad.ctx, ad.in, statusWidening, nil)
	}
	_, tried, err := ad.in.Value.Widen(ad.ctx, ad.wait)
	if cerr := ad.ctx.Err(); cerr != nil {
		return cerr
	}
	ad.base.Searches = slices.Clone(tried)
	if err != nil {
		ad.base.Searches = append(ad.base.Searches, "widening stopped: "+err.Error())
	}
	return nil
}

// wait reports a rate-limit wait of d as a status line.
func (ad *advisor) wait(d time.Duration) {
	report(ad.ctx, ad.in, fmt.Sprintf(statusWaiting, int(math.Ceil(d.Seconds()))), nil)
}

// Status lines reported while the advisor works (spec §9.4).
const (
	statusWidening  = "Looking at more listings to learn what each modifier is worth…"
	statusStart     = "Working out the crafts…"
	statusValuing   = "Valuing outcomes (%d of %d)…"
	statusSearching = "Searching the trade site (%d of %d)…"
	statusWaiting   = "Waiting %d s for the trade site's rate limit…"
)

// report hands a status line (and the advice so far) to Inputs.Report; nothing once the context is
// cancelled, so a closed overlay hears nothing more.
func report(ctx context.Context, in Inputs, status string, sofar *Advice) {
	if in.Report == nil || ctx.Err() != nil {
		return
	}
	in.Report(status, sofar)
}

// advisor is one Advise run after the gates.
type advisor struct {
	ctx   context.Context
	in    Inputs
	p     *parser.Item
	it    *htc.Item
	rules *modvalue.Rules
	base  Advice // the fields every advice of this run shares

	groups []*group
	cache  rollCache
	memo   map[string]Valuation // values by memoKey
	costs  map[string]Use       // prices by name
	vals   map[*variant][]Valuation
	v0     Valuation
	count  int // valuations made
}

// catalogue lists the steps and what cannot be used. stop is the advice when the engine failed.
func (ad *advisor) catalogue() (stop *Advice, err error) {
	fail := func(err error) *Advice {
		a := ad.base
		a.Verdict, a.Reasons = engineFailure(err), []string{err.Error()}
		return &a
	}
	listed, err := ad.in.Engine.Steps(ad.it)
	if err != nil {
		return fail(err), nil
	}
	if err := ad.ctx.Err(); err != nil {
		return nil, err
	}
	withheld, err := ad.in.Engine.Withheld(ad.it)
	if err != nil {
		return fail(err), nil
	}
	groups, blocked, debug := catalogue(ad.it, listed, withheld)
	if v := divine(ad.p, ad.it); v != nil {
		groups = append(groups, &group{kind: KindDivine, vars: []*variant{v}})
	}
	switch {
	case ad.in.Value != nil:
		v, b, ok := reforge(ad.p, ad.it, ad.in.Value.Replaceable(ad.p))
		if ok {
			groups = append(groups, &group{kind: KindReforge, vars: []*variant{v}})
		} else if b.ID != 0 {
			blocked = append(blocked, b)
		}
	case factsOf(ad.it).fractured:
		blocked = append(blocked, Blocked{ID: ReforgeFractured})
	}
	sortBlocked(blocked)
	ad.groups, ad.base.Blocked, ad.base.Withheld = groups, blocked, debug
	for _, g := range ad.groups {
		for _, v := range g.vars {
			if v.kind == KindReforge {
				ad.priceReforge(v)
				continue
			}
			ad.price(v)
		}
	}
	return nil, nil
}

// priceReforge prices the materials, and the title material once per mark (§9.3).
func (ad *advisor) priceReforge(v *variant) {
	for i, m := range v.materials {
		u := ad.use(m.Name)
		v.materials[i].Each, v.materials[i].Known = u.Each, u.Known
	}
	u := ad.use(v.material)
	v.uses, v.cost, v.costKnown = nil, 0, u.Known
	for range v.marks {
		v.uses = append(v.uses, u)
		v.cost += u.Each
	}
}

// price fills what a variant buys: the currency, then the omen, by the game's names (§8).
func (ad *advisor) price(v *variant) {
	names := []string{v.step.Name}
	if v.step.OmenName != "" {
		names = append(names, v.step.OmenName)
	}
	v.uses, v.cost, v.costKnown = nil, 0, true
	for _, n := range names {
		u := ad.use(n)
		v.uses = append(v.uses, u)
		v.cost += u.Each
		v.costKnown = v.costKnown && u.Known
	}
}

// moved: some row, or a variant behind it, was moved to "Could not be valued" for a ceiling (C1).
func moved(rows []*Step) bool {
	for _, row := range rows {
		for _, s := range append([]*Step{row}, row.Variants...) {
			if s.Ceiling {
				return true
			}
		}
	}
	return false
}

// anyPriceKnown: some price the advisor looked up is known (the Divine Orb's fixed 1 divine is not
// looked up).
func (ad *advisor) anyPriceKnown() bool {
	for name, u := range ad.costs {
		if u.Known && name != "Divine Orb" {
			return true
		}
	}
	return false
}

// use is one unit of name at its price, memoised. The Divine Orb is 1 divine without a lookup.
func (ad *advisor) use(name string) Use {
	if u, ok := ad.costs[name]; ok {
		return u
	}
	u := Use{Name: name}
	switch {
	case name == "Divine Orb":
		u.Each, u.Known = 1, true
	case ad.in.Value != nil || ad.in.CurrencyCost != nil:
		// A price is known only when it is reported, finite and above 0.
		cost := ad.in.CurrencyCost
		if ad.in.Value != nil {
			cost = ad.in.Value.Cost
		}
		each, ok := cost(ad.ctx, name)
		if ok && each > 0 && finite(each) {
			u.Each, u.Known = each, true
		}
	}
	ad.costs[name] = u
	return u
}

// pass makes sure every evaluated variant's outcomes are fetched and turned into items, and, with
// value, values V0 and every outcome, reporting "Valuing outcomes (i of n)…" before each variant. A
// listed step whose table the engine then refuses is dropped to --debug; one that runs out of time
// becomes a row that took too long. The context is checked before each step's outcomes and every 64
// valuations.
func (ad *advisor) pass(value bool) error {
	if value {
		v0, err := ad.value(ad.p, memoKey(ad.p))
		if err != nil {
			return err
		}
		ad.v0 = v0
	}
	evaluated := func(v *variant) bool { return !v.timeout && v.kind != KindReforge }
	n := 0
	for _, g := range ad.groups {
		for _, v := range g.vars {
			if evaluated(v) {
				n++
			}
		}
	}
	i := 0
	for _, g := range ad.groups {
		var keep []*variant
		for _, v := range g.vars {
			if !evaluated(v) {
				keep = append(keep, v)
				continue
			}
			i++
			if value {
				report(ad.ctx, ad.in, fmt.Sprintf(statusValuing, i, n), nil)
			}
			if err := ad.ctx.Err(); err != nil {
				return err
			}
			if !ad.prepare(v) {
				continue
			}
			keep = append(keep, v)
			if value && !v.timeout {
				if err := ad.valueVariant(v); err != nil {
					return err
				}
			}
		}
		g.vars = keep
	}
	ad.groups = slices.DeleteFunc(ad.groups, func(g *group) bool { return len(g.vars) == 0 })
	return nil
}

// prepare fetches a variant's outcomes once. false: the engine refused the table (dropped to --debug).
func (ad *advisor) prepare(v *variant) bool {
	if v.prepared {
		return true
	}
	v.prepared = true
	switch v.kind {
	case KindDivine:
		prepareDivine(v, ad.p)
		return true
	case KindLight:
		prepare(v, nil, ad.p, ad.it, ad.rules, ad.cache)
		return true
	}
	d, err := ad.in.Engine.Outcomes(ad.it, v.step)
	switch {
	case errors.Is(err, htc.ErrTimeout):
		v.timeout = true
		return true
	case err != nil:
		ad.base.Withheld = append(ad.base.Withheld, err.Error())
		return false
	}
	prepare(v, d, ad.p, ad.it, ad.rules, ad.cache)
	return true
}

// value is the Valuer's estimate of h, memoised by key. Every 64 valuations the context is checked.
func (ad *advisor) value(h *parser.Item, key string) (Valuation, error) {
	if v, ok := ad.memo[key]; ok {
		return v, nil
	}
	v := ad.in.Value.Value(h)
	ad.memo[key] = v
	ad.count++
	if ad.count%64 == 0 {
		if err := ad.ctx.Err(); err != nil {
			return v, err
		}
	}
	return v, nil
}

func (ad *advisor) valueVariant(v *variant) error {
	vals := make([]Valuation, len(v.outs))
	for i, o := range v.outs {
		if o.hyp == nil {
			continue
		}
		var err error
		if vals[i], err = ad.value(o.hyp, o.key); err != nil {
			return err
		}
	}
	ad.vals[v] = vals
	return nil
}

// candidate is a hypothetical item a targeted search may help value (spec §6.2).
type candidate struct {
	hyp            *parser.Item
	added, removed string
	influence      float64 // Σ over steps of p × |v − V0|
	verdict        bool    // an outcome of a step that could be the verdict
}

// couldDecide: the variant could be the verdict (§6.5 conditions 1, 2 and 4), so what its outcomes are
// worth can change the advice.
func couldDecide(v *variant) bool {
	return v.odds == OddsExact && v.costKnown && !v.unconfirmed && !v.timeout && v.why == Valued
}

// candidates are the items valued with low confidence that move the advice most, at most
// searchLimit: first those of steps that could be the verdict, then the others, each group by
// influence. Items whose value does not differ from V0 have no influence and are not searched;
// nor is the checked item itself, whose search the check already ran.
func (ad *advisor) candidates() []*candidate {
	self := memoKey(ad.p)
	by := map[string]*candidate{}
	var order []*candidate
	for _, g := range ad.groups {
		for _, v := range g.vars {
			vals := ad.vals[v]
			for i, o := range v.outs {
				if o.hyp == nil || o.key == self || i >= len(vals) {
					continue
				}
				val := vals[i]
				if val.Unpriced != Valued || val.Confidence != Low {
					continue
				}
				c := by[o.key]
				if c == nil {
					c = &candidate{hyp: o.hyp, added: o.added, removed: o.removed}
					by[o.key] = c
					order = append(order, c)
				}
				c.influence += o.p * math.Abs(val.Divine-ad.v0.Divine)
				c.verdict = c.verdict || couldDecide(v)
			}
		}
	}
	order = slices.DeleteFunc(order, func(c *candidate) bool { return c.influence <= eps })
	slices.SortStableFunc(order, func(a, b *candidate) int {
		if a.verdict != b.verdict {
			if a.verdict {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.influence, a.influence)
	})
	return order[:min(ad.searchLimit(), len(order))]
}

// searchLimit is how many targeted searches this advice may run: Inputs.TargetedSearches, at most
// MaxTargetedSearches; 0 or less is none (spec Revision 5: pricerth passes 0).
func (ad *advisor) searchLimit() int {
	return min(max(ad.in.TargetedSearches, 0), MaxTargetedSearches)
}

// label names a searched item in --debug: what it adds, and what it removes (one line each; a
// modifier of several lines, or a Divine Orb's changed lines, joined with " / ").
func (c *candidate) label() string {
	one := func(s string) string { return `"` + strings.ReplaceAll(s, "\n", " / ") + `"` }
	switch {
	case c.added == "":
		return "without " + one(c.removed)
	case c.removed == "":
		return one(c.added)
	}
	return one(c.added) + " in place of " + one(c.removed)
}

// search runs the targeted searches, handing the first-pass advice over with the first status. It
// stops at the first error; a cancelled context ends it with the context's error. added is the number
// of listings the searches added.
func (ad *advisor) search(cands []*candidate, sofar *Advice) (lines []string, added int, err error) {
	for i, c := range cands {
		if err := ad.ctx.Err(); err != nil {
			return nil, 0, err
		}
		var first *Advice
		if i == 0 {
			first = sofar
		}
		report(ad.ctx, ad.in, fmt.Sprintf(statusSearching, i+1, len(cands)), first)
		n, serr := ad.in.Value.Search(ad.ctx, c.hyp, ad.wait)
		if err := ad.ctx.Err(); err != nil {
			return nil, 0, err
		}
		if serr != nil {
			lines = append(lines, c.label()+": "+serr.Error())
			break
		}
		lines = append(lines, fmt.Sprintf("%s: %d listings added", c.label(), n))
		added += n
	}
	return lines, added, nil
}

// build is a new Advice from the current values: one row per group (§6.5), ordered, and the verdict.
// noPrice: there is no Valuer (V14).
func (ad *advisor) build(v0 Valuation, noPrice bool) *Advice {
	a := ad.base
	a.Blocked = slices.Clone(ad.base.Blocked)
	a.Withheld = slices.Clone(ad.base.Withheld)
	a.Searches = slices.Clone(ad.base.Searches)
	a.Now = v0
	var rows []*Step
	for _, g := range ad.groups {
		steps := make([]*Step, len(g.vars))
		for i, v := range g.vars {
			steps[i] = evaluate(v, ad.vals[v], v0, noPrice)
			steps[i].Standing = standing(steps[i])
			if ad.in.PriceBound == BoundCeiling && steps[i].Standing == Gains {
				// A profit worked out from a ceiling is not one (final wave, C1): the step keeps its
				// numbers under "Could not be valued"; a loss stays a loss.
				steps[i].Standing, steps[i].Ceiling = Unvalued, true
			}
		}
		if a.BudgetDivine > 0 {
			n := len(steps)
			steps = slices.DeleteFunc(steps, func(s *Step) bool { return s.CostKnown && s.Cost > a.BudgetDivine+eps })
			// Mark grades are budgeted individually in the bench comparison.
			if g.kind != KindReforge {
				a.OverBudget += n - len(steps)
			}
			if len(steps) == 0 {
				continue
			}
		}
		k := shown(steps)
		row := steps[k]
		row.Variants = append(slices.Clone(steps[:k]), steps[k+1:]...)
		rows = append(rows, row)
	}
	if noPrice {
		a.Steps, a.Verdict = rows, Verdict{ID: VNoPrice}
		return &a
	}
	a.Steps, a.Verdict = verdictOf(rows)
	if len(rows) == 0 && a.OverBudget > 0 {
		a.Verdict = Verdict{ID: VOverBudget}
	}
	if moved(rows) {
		// C1: a step was moved for the ceiling, so no step is recommended. With none moved
		// (every valued step loses, or none could be valued) the ordinary verdict stands: a loss
		// worked out from a ceiling is a loss.
		a.Verdict = Verdict{ID: VCeiling}
	}
	a.CostSourceOff = ad.in.CostSourceOff && ad.in.Value != nil && !ad.anyPriceKnown()
	if m, ok := ad.in.Value.(Modeler); ok {
		model := m.Model()
		a.Model = &model
	}
	return &a
}
