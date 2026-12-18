package profit

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// Only additive actions enter this graph. An edge either prepares a copy
// or occupies one more affix, so every retained path has a natural end.
type position struct {
	depth    int
	item     *parser.Item
	summary  *price.ItemSummary
	ask      price.Benchmark
	moves    []move
	priority float64
}
type draw struct {
	p  float64
	to *position
}
type move struct {
	steps []Step
	draws []draw
}
type decision struct {
	route Route
	quote Quote
}
type remaining struct {
	at    *position
	spent float64
}

type plan struct {
	ctx     context.Context
	finder  Finder
	filters Filters
	offer   Offer
	market  *price.StageMarket
	peers   finishIndex
	pending []*position
	solved  map[remaining]decision
	limited bool
	reason  string
	lead    *Choice
}

func newPlan(ctx context.Context, f Finder, filter Filters, o Offer, m *price.StageMarket, peers finishIndex) *plan {
	if o.PreparationOnly {
		filter.Slams = false
	}
	return &plan{ctx: ctx, finder: f, filters: filter, offer: o, market: m, peers: peers, solved: map[remaining]decision{}}
}

func (p *plan) within(spent float64) bool {
	f := p.filters
	return (f.MaxCraft == 0 || spent <= f.MaxCraft+1e-9) && (f.Budget == 0 || p.offer.Listing.Divine+spent <= f.Budget+1e-9)
}

func (p *plan) solve(before price.Benchmark) (Choice, error) {
	if len(p.filters.Sequence) > 0 {
		return p.recipe(before)
	}
	root := &position{item: p.offer.Item, summary: p.offer.Listing.Item, ask: before, priority: 1}
	if err := p.grow(root); err != nil {
		return Choice{}, err
	}
	var best Choice
	var evaluated []Comparison
	for _, m := range append([]move{{}}, root.moves...) {
		d, ok := p.eval(root, m, 0)
		if !ok {
			continue
		}
		c := Choice{Offer: p.offer, Before: before, Quote: d.quote, Steps: d.route.Steps, Outcomes: d.route.Outcomes, Limited: p.limited}
		classify(&c, p.filters)
		if c.Quote.Complete && c.Quote.Known && c.Quote.Coverage >= 1-1e-8 && c.Paths() == 1 {
			evaluated = append(evaluated, Comparison{c.Action(), c.Quote.Cost, c.Quote.Low, c.Quote.Conservative})
		}
		if c.Group == "" {
			continue
		}
		if best.Group == "" || groupRank(c.Group) < groupRank(best.Group) || c.Group == best.Group && better(c.Quote, best.Quote) {
			best = c
		}
	}
	if best.Group == "" && p.limited && p.reason == "" {
		p.reason = "No supported route yet. Some continuations remain unexplored."
	}
	if best.Group == "" && p.reason != "" {
		best = Choice{Offer: p.offer, Before: before, Group: Missing, Reason: p.reason, Limited: p.limited}
	}
	slices.SortStableFunc(evaluated, func(a, b Comparison) int { return cmp.Compare(b.Profit, a.Profit) })
	best.Alternatives = evaluated
	best.Projected = example(best.Outcomes)
	return best, p.ctx.Err()
}

func groupRank(g string) int {
	switch g {
	case Recommended:
		return 0
	case Lead:
		return 1
	case Risk:
		return 2
	default:
		return 3
	}
}
func better(x, y Quote) bool {
	return cmp.Or(cmp.Compare(x.Conservative, y.Conservative), cmp.Compare(y.WorstLoss, x.WorstLoss), cmp.Compare(x.Target, y.Target), cmp.Compare(y.MaxCost, x.MaxCost)) > 0
}
func example(dist []Outcome) *parser.Item {
	var best *parser.Item
	weight := -1.
	for _, o := range dist {
		if o.Item == nil {
			continue
		}
		w := o.Probability
		if supported(o.Market) || o.Next != nil {
			w++
		}
		if w > weight {
			weight = w
			best = o.Item
			if o.Next != nil {
				best = example(o.Next.Outcomes)
			}
		}
	}
	return best
}

// Revisit the same position separately when different orb grades left
// different budgets. The outcome of a roll is observable before acting.
func (p *plan) choose(n *position, spent float64) decision {
	key := remaining{n, spent}
	if result, ok := p.solved[key]; ok {
		return result
	}
	best, _ := p.eval(n, move{}, spent)
	for _, m := range n.moves {
		if p.ctx.Err() != nil {
			break
		}
		d, ok := p.eval(n, m, spent)
		if !ok || !d.quote.Known || !d.quote.Complete || d.quote.Coverage < .9-1e-8 || p.filters.HighOnly && !d.quote.Strong {
			continue
		}
		if supported(n.ask) && (d.quote.Expected <= n.ask.Fair+d.quote.Cost-spent || d.quote.Low <= n.ask.High+d.quote.Cost-spent) {
			continue
		}
		if len(p.filters.Finish) > 0 {
			if d.quote.GoalChance == 0 {
				continue
			}
			if best.quote.GoalChance == 0 {
				best = d
				continue
			}
		}
		if better(d.quote, best.quote) || !supported(n.ask) && best.quote.Coverage == 0 && d.quote.Conservative > best.quote.Conservative {
			best = d
		}
	}
	p.solved[key] = best
	return best
}

func (p *plan) eval(n *position, m move, spent float64) (decision, bool) {
	pricePaid := p.offer.Listing.Divine
	if len(m.steps) == 0 {
		r := Route{Outcomes: []Outcome{{Probability: 1, Item: n.item, Market: n.ask}}}
		return decision{r, score(pricePaid, spent, r, p.filters)}, true
	}
	amount, ok := cost(m.steps)
	if !ok || !p.within(spent+amount) {
		return decision{}, false
	}
	r := Route{Steps: m.steps, Outcomes: make([]Outcome, 0, len(m.draws))}
	for _, a := range m.draws {
		o := Outcome{Probability: a.p}
		if next := a.to; next != nil {
			o.Item, o.Market = next.item, next.ask
			if len(next.moves) > 0 {
				d := p.choose(next, spent+amount)
				if len(d.route.Steps) > 0 {
					o.Next = &d.route
				}
			}
		}
		r.Outcomes = append(r.Outcomes, o)
	}
	q := score(pricePaid, spent, r, p.filters)
	return decision{r, q}, q.Complete && q.Known && p.within(q.MaxCost)
}

// Require a plausible resale pool, even when intermediate items have
// no asks. Each actual quote is independently checked by StageMarket.
func (p *plan) possible(n *position) bool {
	c := price.Capacity(n.summary)
	for k, asks := range p.peers {
		if k.Rarity != "Rare" || k.Quality < n.summary.Quality || k.Sockets < n.summary.Sockets {
			continue
		}
		if n.summary.Rarity == "Rare" && (k.Prefixes > c.Prefixes || k.Suffixes > c.Suffixes) {
			continue
		}
		if price.Capacity(asks[0].Item).Used <= c.Used {
			continue
		}
		if len(asks) == 3 && slices.ContainsFunc(asks, func(l price.Listing) bool { return strings.EqualFold(l.Seller, p.offer.Listing.Seller) }) {
			continue
		}
		return true
	}
	return false
}

func (p *plan) queue(n *position) {
	if !p.filters.Slams || p.finder.Engine == nil {
		return
	}
	c := price.Capacity(n.summary)
	if c.Known && (n.item.Rarity == parser.RarityMagic || c.Prefixes+c.Suffixes > 0) && p.possible(n) {
		p.pending = append(p.pending, n)
	}
}

func (p *plan) state(it *parser.Item) (*position, error) {
	s := p.finder.Summarize(it)
	if s != nil && p.offer.PreparationOnly {
		// Slots and affix roles come from the original listing, never from
		// counting the combined lines as individual modifiers.
		base := p.offer.Listing.Item
		if len(s.Mods) < len(base.Mods) {
			return nil, nil
		}
		for i, m := range base.Mods {
			if s.Mods[i].Text != m.Text {
				return nil, nil
			}
		}
		for _, m := range s.Mods[len(base.Mods):] {
			if m.Domain != "rune" {
				return nil, nil
			}
		}
		copy(s.Mods, base.Mods)
		s.SlotsKnown, s.OpenPrefixes, s.OpenSuffixes = base.SlotsKnown, base.OpenPrefixes, base.OpenSuffixes
		s.SocketContentsKnown = true
		s.OccupiedSockets = it.RuneSockets - it.EmptyRuneSockets
	}
	if s == nil || !price.Capacity(s).Known {
		return nil, nil
	}
	n := &position{item: it, summary: s}
	if len(p.peers[price.StageOf(s)]) > 0 {
		b, err := p.market.Benchmark(p.ctx, p.offer.Listing, s)
		if err != nil {
			return nil, err
		}
		n.ask = b
	}
	return n, nil
}

const missingFinish = "Need three independent close asks for the finished item."

func (p *plan) prepare(n *position) error {
	c := price.Capacity(n.summary)
	if c.QualityRoom+c.SocketRoom+c.EmptySockets == 0 {
		return nil
	}
	from := price.StageOf(n.summary)
	possible := false
	for k := range p.peers {
		if k.Rarity == from.Rarity && k.Prefixes == from.Prefixes && k.Suffixes == from.Suffixes && k != from && k.Quality >= from.Quality && k.Sockets >= from.Sockets {
			possible = true
			break
		}
	}
	if !possible {
		if n.item == p.offer.Item && (c.QualityRoom > 0 && p.filters.Quality || c.SocketRoom > 0 && p.filters.Sockets || c.EmptySockets > 0 && p.filters.Runes) {
			p.reason = missingFinish
		}
		return nil
	}
	for _, m := range stages(p.ctx, n.item, c, p.filters, p.finder.Cost) {
		if len(m.steps) == 0 {
			continue
		}
		child, err := p.state(m.item)
		if err != nil {
			return err
		}
		if child == nil {
			continue
		}
		if n.item == p.offer.Item {
			p.considerLead(n.ask, m.steps, child)
		}
		// These local improvements can be deferred until the winning roll.
		// Also compare paying up front when prepared starting asks exist.
		if !child.ask.Supported {
			if n.item == p.offer.Item && len(n.moves) == 0 && p.reason == "" {
				p.reason = missingFinish
			}
			continue
		}
		v, ok := cost(m.steps)
		if !ok {
			p.reason = "A preparation material has no current price."
			continue
		}
		if !p.within(v) {
			continue
		}
		if n.item == p.offer.Item && p.reason == missingFinish {
			p.reason = ""
		}
		n.moves = append(n.moves, move{m.steps, []draw{{1, child}}})
		if n.item == p.offer.Item {
			child.priority = .5
			p.queue(child)
		}
	}
	return p.ctx.Err()
}

func (p *plan) expand(n *position) error {
	ctx := p.ctx
	if ctx.Err() != nil {
		return ctx.Err()
	}
	table, err := craft.CheckSlams(ctx, craft.Inputs{Engine: p.finder.Engine, Item: n.item, CurrencyCost: p.finder.Cost})
	if err != nil {
		if n.item == p.offer.Item {
			p.reason = err.Error()
		}
		return ctx.Err()
	}
	c := price.Capacity(n.summary)
	if v := table.Capacity; !v.Verified || v.Prefixes != c.Prefixes || v.Suffixes != c.Suffixes {
		return nil
	}
	// Reuse every equivalent tier across grades and directional omens.
	type key struct {
		id, side, text, source string
		tier                   int
	}
	priced := map[key]*position{}
	for _, a := range table.Actions {
		if !a.Known {
			if n.item == p.offer.Item {
				p.reason = "A crafting material has no current price."
			}
			continue
		}
		if len(a.Uses) == 0 || !p.within(a.Cost) {
			continue
		}
		m := move{}
		for _, u := range a.Uses {
			m.steps = append(m.steps, Step{u.Name, u.Name, 1, u.Each, u.Known, false})
		}
		for i, x := range a.Outcomes {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if x.P == 0 {
				continue
			}
			add := x.Added
			k := key{add.ModID, add.Side, add.Text, add.Essence, add.Tier}
			child, seen := priced[k]
			if !seen {
				if it, e := table.Preview(a, i); e == nil {
					props, ok := price.ProjectProperties(n.item, it)
					if ok || c.QualityMaterial == "" {
						if ok {
							it.Properties = props
						}
						child, err = p.state(it)
						if err != nil {
							return err
						}
						if child != nil && (child.summary.Rarity != "Rare" || price.Capacity(child.summary).Used != c.Used+1) {
							child = nil
						}
						if child != nil {
							child.depth = n.depth + 1
							if err := p.prepare(child); err != nil {
								return err
							}
							p.queue(child)
						}
					}
				}
				priced[k] = child
			}
			if child != nil {
				child.priority = max(child.priority, n.priority*x.P)
			}
			m.draws = append(m.draws, draw{x.P, child})
		}
		n.moves = append(n.moves, m)
	}
	return ctx.Err()
}

func (p *plan) grow(root *position) error {
	if err := p.prepare(root); err != nil {
		return err
	}
	p.queue(root)
	// Limit distinct engine evaluations, never the number of modifiers in
	// the plan. Unexpanded states retain their real sell/prepare alternatives.
	deepest := -1
	for i := 0; i < 12 && len(p.pending) > 0; i++ {
		best := 0
		for j, n := range p.pending {
			// Reserve a pass for the next legal depth, then use best-first
			// selection. Common first rolls must not crowd out later slots.
			a, b := n.depth > deepest, p.pending[best].depth > deepest
			if a && !b || a == b && n.priority > p.pending[best].priority {
				best = j
			}
		}
		n := p.pending[best]
		deepest = max(deepest, n.depth)
		p.pending = slices.Delete(p.pending, best, best+1)
		if err := p.expand(n); err != nil {
			return err
		}
	}
	p.limited = len(p.pending) > 0
	return p.ctx.Err()
}

// After evaluates the actual roll, including all paid steps and the original
// purchase. Only quotes already observed by this scan are eligible. No
// comparable ask and no safe continuation means stop for more evidence.
func (s Search) After(ctx context.Context, o Offer, it *parser.Item, paid float64) ([]Step, float64) {
	s.filters = s.Report.FiltersFor(o, s.filters)
	if it == nil || o.PreparationOnly || o.Listing.Item == nil || !valid(paid) || !time.Now().Before(s.Report.Expires) {
		return nil, 0
	}
	f := s.finder
	f.Cost = func(_ context.Context, name string) (float64, bool) {
		v := s.quotes[name]
		return v.Each, v.Known
	}
	k := poolKey(o.Listing.Item)
	if s.pools[k] == nil {
		return nil, 0
	}
	o.Item = it
	p := newPlan(ctx, f, s.filters, o, s.pools[k].Stages(), s.finishes[k])
	root, err := p.state(it)
	if err != nil || root == nil || poolKey(root.summary) != k || !p.within(paid) {
		return nil, 0
	}
	if len(s.filters.Sequence) > 0 {
		// Recipe guidance consumes known steps in order. Never switch
		// to an optimizer-selected action after the last named step.
		if supported(root.ask) && reaches(it, s.filters.Finish) {
			return nil, root.ask.Fair
		}
		return nil, 0
	}
	root.priority = 1
	if p.grow(root) != nil {
		return nil, 0
	}
	d := p.choose(root, paid)
	if ctx.Err() != nil {
		return nil, 0
	}
	if len(d.route.Steps) > 0 && d.quote.Loss <= .5 && d.quote.BreakEven+1e-9 >= s.filters.MinChance && d.quote.Conservative > 0 {
		return d.route.Steps, 0
	}
	if supported(root.ask) && (!p.limited || len(root.moves) > 0) {
		return nil, root.ask.Fair
	}
	return nil, 0
}
