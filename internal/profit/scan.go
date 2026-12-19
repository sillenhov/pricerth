// Package profit evaluates deliberate searches against snapshots of asking
// prices. It never submits an order or changes an original price check.
package profit

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

const (
	AllTypes    = "All item types"
	Recommended = "Recommended"
	Lead        = "Leads"
	Risk        = "High upside"
	Missing     = "Needs evidence"
)

// Criteria describe a starting item. Shared budgets and craft choices apply
// to the entire shortlist, including items matching more than one entry.
type Criteria struct {
	Class, Base, Name, Rarity, Mod     string
	Prefixes, Suffixes, Level, Tier    int
	Totals                             price.ItemTotals
	NoQuality, Unaugmented, Unsocketed bool
	ModCount                           int
	ExcludeMod                         string
}

func (c Criteria) Label() string {
	if c.Name != "" {
		return strings.TrimSpace(c.Name + " " + c.Base)
	}
	if c.Base != "" {
		return c.Base
	}
	return c.Class
}

type Filters struct {
	Category Category   `json:",omitempty"`
	Units    LimitUnits `json:",omitzero"`
	tradeCap price.Amount
	Finish   price.ItemTotals
	Sequence []string
	Criteria
	Others                                                 []Criteria
	Budget, MinProfit, MinROI, MaxBuy, MaxCraft, MinChance float64
	Quality, Sockets, Runes, Slams, HighOnly               bool
}

func Default() Filters {
	return Filters{Criteria: Criteria{Class: AllTypes}, MinProfit: 1, MinROI: .25, Quality: true, Sockets: true, Runes: true, Slams: true}
}
func (f Filters) purchaseCap() float64 {
	if f.Budget > 0 && (f.MaxBuy <= 0 || f.Budget < f.MaxBuy) {
		return f.Budget
	}
	return f.MaxBuy
}
func (f Filters) Searches() []Criteria {
	return append([]Criteria{f.Criteria}, f.Others...)
}
func (f Criteria) includes(s *price.ItemSummary) bool {
	if s == nil || f.Base != "" && !strings.EqualFold(s.BaseType, f.Base) || f.Name != "" && !strings.EqualFold(s.Name, f.Name) {
		return false
	}
	return f.IncludesClass(s.Class)
}
func (f Criteria) IncludesClass(class string) bool {
	if f.Class == AllTypes || strings.EqualFold(class, f.Class) {
		return true
	}
	cat, actual := gamedata.ClassCategory(f.Class), gamedata.ClassCategory(class)
	return cat != "" && (strings.HasPrefix(actual, cat+".") || f.Class == "Gems" && actual == "gem" || f.Class == "Augment" && slices.Contains([]string{"Runes", "Soul Cores", "Idols"}, class))
}
func (f Criteria) Matches(s *price.ItemSummary) bool {
	if !f.includes(s) || f.Rarity != "" && s.Rarity != f.Rarity || s.ItemLevel < f.Level {
		return false
	}
	cap := price.Capacity(s)
	if (f.NoQuality || f.Unaugmented || f.Unsocketed || f.Totals["Empty sockets"] > 0) && (s.Corrupted || s.Fixed || s.Uncertain) {
		return false
	}
	if (f.NoQuality && s.Quality != 0) || (f.Unsocketed && s.Sockets != 0) ||
		f.Unaugmented && (s.OccupiedSockets > 0 || s.Sockets > 0 && !s.SocketContentsKnown || slices.ContainsFunc(s.Mods, func(m price.ItemMod) bool { return m.Domain == "rune" })) {
		return false
	}
	if f.ExcludeMod != "" && slices.ContainsFunc(s.Mods, func(m price.ItemMod) bool {
		return strings.Contains(strings.ToLower(m.Text), strings.ToLower(f.ExcludeMod))
	}) {
		return false
	}
	if (f.Prefixes > 0 || f.Suffixes > 0 || f.ModCount > 0) && (cap.Blocked != "" || !cap.Known || cap.Prefixes < f.Prefixes || cap.Suffixes < f.Suffixes || f.ModCount > 0 && cap.Used != f.ModCount) {
		return false
	}
	if f.Mod != "" || f.Tier > 0 {
		if !slices.ContainsFunc(s.Mods, func(m price.ItemMod) bool {
			n, _ := strconv.Atoi(strings.TrimLeft(m.Tier, "PS"))
			return (f.Tier == 0 || n > 0 && n <= f.Tier) && strings.Contains(strings.ToLower(m.Text), strings.ToLower(f.Mod))
		}) {
			return false
		}
	}
	if len(f.Totals) > 0 {
		totals := price.Totals(s, false)
		for id, min := range f.Totals {
			if totals[id] < min {
				return false
			}
		}
	}
	return true
}

type Offer struct {
	Preset            int
	Origin, MarketURL string
	potential         float64
	Search            int
	Listing           price.Listing
	Item              *parser.Item
	EvidenceOnly      bool
	PreparationOnly   bool // the listed rolls are merged, so no random affix changes are safe
	presets           []int
	Seen              time.Time
}

func (o *Offer) resolveItem() {
	if o.Item != nil || o.Listing.Item == nil {
		return
	}
	o.Item = o.Listing.Item.CraftCopy()
	if o.Item == nil {
		o.Item = o.Listing.Item.PreparationCopy()
		o.PreparationOnly = o.Item != nil
	}
}

type Source interface {
	Offers(context.Context, Filters) ([]Offer, error)
}
type Snapshot []Offer

func (s Snapshot) Offers(context.Context, Filters) ([]Offer, error) { return s, nil }

type Choice struct {
	Offer         Offer
	Steps         []Step
	Quote         Quote
	Before        price.Benchmark
	Outcomes      []Outcome
	Projected     *parser.Item
	Group, Reason string
	Limited       bool
	Alternatives  []Comparison
}

func (c Choice) Conditional() bool {
	return slices.ContainsFunc(c.Outcomes, func(o Outcome) bool { return o.Next != nil })
}

func (c Choice) preparationOnly() bool {
	return len(c.Steps) > 0 && !c.Conditional() && !slices.ContainsFunc(c.Steps, func(s Step) bool {
		return !preparationMaterial(s.Material)
	})
}

// ProjectedSummary keeps verified slot counts for preparation. Merged
// trade rolls lack individual affix headers, and zero empty sockets in
// clipboard text alone cannot distinguish full sockets from unknown ones.
func (c Choice) ProjectedSummary() *price.ItemSummary {
	if c.Projected == nil {
		return nil
	}
	next := price.CandidateSummary(c.Projected, price.Deps{})
	base := c.Offer.Listing.Item
	if base == nil || !c.preparationOnly() {
		return next
	}
	if base.SlotsKnown {
		next.SlotsKnown, next.OpenPrefixes, next.OpenSuffixes = true, base.OpenPrefixes, base.OpenSuffixes
	}
	empty := c.Projected.EmptyRuneSockets
	next.SocketContentsKnown = (base.SocketContentsKnown || base.Sockets == 0) && empty >= 0 && empty <= next.Sockets
	if next.SocketContentsKnown {
		next.OccupiedSockets = next.Sockets - empty
	}
	return next
}

// ExamplePath follows the projected item. It is illustrative whenever
// there is more than one possible draw along the way.
func (c Choice) ExamplePath() ([]Step, price.Benchmark) {
	var find func(Route) ([]Step, price.Benchmark, bool)
	find = func(r Route) ([]Step, price.Benchmark, bool) {
		for _, o := range r.Outcomes {
			if o.Next != nil {
				if steps, b, ok := find(*o.Next); ok {
					return append(slices.Clone(r.Steps), steps...), b, true
				}
			} else if c.Projected != nil && o.Item == c.Projected {
				return r.Steps, o.Market, true
			}
		}
		return nil, price.Benchmark{}, false
	}
	steps, b, ok := find(Route{c.Steps, c.Outcomes})
	if !ok {
		return c.Steps, price.Benchmark{}
	}
	return steps, b
}

func (c Choice) Paths() int {
	var count func([]Outcome) int
	count = func(dist []Outcome) int {
		n := 0
		for _, o := range dist {
			if o.Next == nil {
				n++
			} else {
				n += count(o.Next.Outcomes)
			}
		}
		return n
	}
	return count(c.Outcomes)
}

func (c Choice) Action() string {
	if len(c.Steps) == 0 {
		return "Resell unchanged"
	}
	return stepSummary(c.Steps)
}

// Group adjacent identical actions only in the overview. The recipe and
// numbered simulation instructions keep every individual operation.
func stepSummary(steps []Step) string {
	names := make([]string, 0, len(steps))
	for len(steps) > 0 {
		s, n := steps[0], 1
		for n < len(steps) && steps[n].Material == s.Material && steps[n].Name == s.Name {
			n++
		}
		name := s.Name
		switch {
		case s.Material == "Artificer's Orb":
			name = fmt.Sprintf("Add %d socket", n)
			if n != 1 {
				name += "s"
			}
		case strings.HasSuffix(s.Material, " Rune"):
			name = fmt.Sprintf("%d × %s", n, s.Material)
		case n > 1:
			name = fmt.Sprintf("%d × %s", n, s.Name)
		}
		names = append(names, name)
		steps = steps[n:]
	}
	return strings.Join(names, " → ")
}

type Report struct {
	recipeStock                             []price.Listing
	Markets                                 MarketReview
	Presets                                 []PresetResult
	Coverage                                Coverage
	Suggestions                             []Suggestion
	Partial                                 bool
	Results                                 []Choice
	Checked, Offered, Stale, Skipped, Below int
	Filtered, OverBudget                    int
	At, Expires                             time.Time
	Rates                                   price.Rates
	League                                  string
}
type Finder struct {
	Source    Source
	League    string
	Rates     price.Rates
	Engine    craft.Engine
	Summarize func(*parser.Item) *price.ItemSummary
	Cost      func(context.Context, string) (float64, bool)
	Now       time.Time
}

func Sort(list []Choice, order string) {
	slices.SortStableFunc(list, func(a, b Choice) int {
		x, y := a.Quote, b.Quote
		switch order {
		case "Capital":
			if x.Investment != y.Investment {
				return cmp.Compare(x.Investment, y.Investment)
			}
		case "Expected":
			if x.Net != y.Net {
				return cmp.Compare(y.Net, x.Net)
			}
		case "Chance":
			if d := cmp.Compare(y.Target, x.Target); d != 0 {
				return d
			}
		case "Downside":
			if x.WorstLoss != y.WorstLoss {
				return cmp.Compare(x.WorstLoss, y.WorstLoss)
			}
		case "ROI":
			if x.ROI != y.ROI {
				return cmp.Compare(y.ROI, x.ROI)
			}
		}
		return cmp.Or(cmp.Compare(y.Conservative, x.Conservative), cmp.Compare(x.WorstLoss, y.WorstLoss), cmp.Compare(y.ROI, x.ROI), cmp.Compare(y.Sellers, x.Sellers), cmp.Compare(a.Action(), b.Action()), cmp.Compare(a.Offer.Listing.ID, b.Offer.Listing.ID))
	})
}

func classify(c *Choice, f Filters) {
	q, b := c.Quote, c.Before
	c.Group = Missing
	couldMeet := q.Net > 0 && q.High-q.Investment >= f.MinProfit && q.High >= q.Investment*(1+f.MinROI)
	switch {
	case !q.Known:
		c.Reason = "A material price is missing."
	case !q.Complete:
		c.Reason = "The outcome probabilities are incomplete."
	case !b.Supported:
		c.Reason = "Reselling unchanged needs three close independent sellers and a reliable range."
	case q.Coverage < .9-1e-8:
		c.Reason = fmt.Sprintf("Only %.1f%% of outcomes have reliable asking prices.", 100*q.Coverage)
	case f.HighOnly && (!q.Strong || b.Confidence != price.ConfidenceHigh):
		c.Reason = "High confidence is required."
	case len(c.Steps) > 0 && (q.Net <= b.Fair-c.Offer.Listing.Divine || q.Low <= b.High+q.Cost):
		c.Group = ""
		c.Reason = "No clear premium over selling unchanged after materials."
	case len(f.Finish) > 0 && q.GoalChance < 1-1e-8:
		c.Group = ""
		c.Reason = "The projected item misses your finished targets."
		if q.Target > 0 {
			c.Group = Risk
			c.Reason = "Only some outcomes reach the finished targets."
		}
	case q.BreakEven+1e-9 < f.MinChance:
		c.Group = ""
		c.Reason = "Below the required break-even chance."
	case q.Loss > .5:
		c.Group = ""
		c.Reason = "Too many outcomes lose money."
		if couldMeet {
			c.Group = Risk
		}
	case q.Conservative+1e-9 < f.MinProfit || q.ROI+1e-9 < f.MinROI || q.Conservative <= 0:
		c.Reason = "Below the minimum profit or return."
		c.Group = ""
		if couldMeet {
			c.Group = Risk
		}
	default:
		c.Group = Recommended
		c.Reason = "Lower comparable asks clear both thresholds."
	}
}

func (f Finder) evaluate(ctx context.Context, market *price.StageMarket, peers finishIndex, o Offer, filter Filters) ([]Choice, error) {
	base := o.Listing
	before, err := market.Benchmark(ctx, base, base.Item)
	if err != nil {
		return nil, err
	}
	if suspect(base, before, f.Now) {
		return []Choice{{Offer: o, Group: Missing, Before: before, Reason: "Unusually low ask. Confirm that the item is still available at this price."}}, nil
	}
	plan := newPlan(ctx, f, filter, o, market, peers)
	if !before.Supported {
		plan.filters.Slams = false
		if len(filter.Sequence) == 0 {
			if err := plan.prepare(&position{item: o.Item, summary: base.Item, ask: before}); err != nil {
				return nil, err
			}
		} else if _, err := plan.recipe(before); err != nil {
			return nil, err
		}
		if plan.lead != nil {
			return []Choice{*plan.lead}, nil
		}
		return []Choice{{Offer: o, Group: Missing, Before: before, Reason: "Unchanged price needs three close sellers and a reliable range. " + before.Reason}}, nil
	}
	choice, err := plan.solve(before)
	if err != nil {
		return nil, err
	}
	if plan.lead != nil && choice.Group != Recommended && choice.Group != Risk {
		return []Choice{*plan.lead}, nil
	}
	if choice.Group == "" {
		return nil, nil
	}
	return []Choice{choice}, nil
}

type stage struct {
	item  *parser.Item
	steps []Step
}

func stages(ctx context.Context, it *parser.Item, c price.CraftCapacity, filter Filters, cost func(context.Context, string) (float64, bool)) []stage {
	var out []stage
	var add func(stage, price.CraftCapacity, int)
	add = func(s stage, cap price.CraftCapacity, minKind int) {
		if ctx.Err() != nil {
			return
		}
		out = append(out, s)
		for _, prep := range craft.Preparations(s.item, cap) {
			next := cap
			kind := 0
			switch prep.Material {
			case "Artificer's Orb":
				if !filter.Sockets {
					continue
				}
				kind = 1
				next.SocketRoom--
				next.EmptySockets++
				next.EmptyKnown = true
			case cap.QualityMaterial:
				if !filter.Quality {
					continue
				}
				next.QualityRoom = 0
			default:
				if !filter.Runes {
					continue
				}
				kind = 2
				next.EmptySockets--
			}
			// Equivalent runes in opposite socket orders have the same price and effects.
			if kind == 2 && minKind == 2 && prep.Material < s.steps[len(s.steps)-1].Material {
				continue
			}
			if kind < minKind {
				continue
			}
			v, ok := cost(ctx, prep.Material)
			step := Step{prep.Action, prep.Material, prep.Count, v * float64(prep.Count), ok, prep.UpperBound}
			if ok && filter.MaxCraft > 0 {
				spent := step.Cost
				for _, prev := range s.steps {
					if prev.Known {
						spent += prev.Cost
					}
				}
				if spent > filter.MaxCraft {
					continue
				}
			}
			add(stage{prep.Item, append(slices.Clone(s.steps), step)}, next, kind)
		}
	}
	add(stage{it, nil}, c, 0)
	return out
}
