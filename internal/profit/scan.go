// Package profit evaluates deliberate searches against snapshots of asking
// prices. It never submits an order or changes an original price check.
package profit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

const (
	Easy        = "Easy improvements"
	Slam        = "One slam away"
	Base        = "Crafting bases"
	Upside      = "High upside"
	Recommended = "Recommended"
	Risk        = "High upside"
	Missing     = "Needs evidence"
)

type Filters struct {
	Class, Base, Rarity, Preset                            string
	Budget, MinProfit, MinROI, MaxBuy, MaxCraft, MinChance float64
	Quality, Sockets, Runes, Slams, HighOnly               bool
	Prefixes, Suffixes, Level, Tier                        int
	Mod                                                    string
	Totals                                                 price.ItemTotals
}

func Default() Filters {
	return Filters{MinProfit: 1, MinROI: .25, Quality: true, Sockets: true, Runes: true, Preset: Easy, Rarity: "Rare"}
}
func (f Filters) Matches(s *price.ItemSummary) bool {
	if s == nil || !strings.EqualFold(s.Class, f.Class) || f.Base != "" && !strings.EqualFold(s.BaseType, f.Base) || f.Rarity != "" && s.Rarity != f.Rarity || s.ItemLevel < f.Level {
		return false
	}
	cap := price.Capacity(s)
	if cap.Blocked != "" || f.Prefixes > 0 && (!cap.Known || cap.Prefixes < f.Prefixes) || f.Suffixes > 0 && (!cap.Known || cap.Suffixes < f.Suffixes) {
		return false
	}
	if f.Preset == Slam || f.Preset == Base {
		if !cap.Known || cap.Prefixes+cap.Suffixes == 0 || f.Preset == Slam && s.Rarity != "Rare" {
			return false
		}
	}
	if f.Preset == Base && !slices.ContainsFunc(s.Mods, func(m price.ItemMod) bool { return m.Tier == "P1" || m.Tier == "S1" || m.Domain == "fractured" }) {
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
	Listing      price.Listing
	Item         *parser.Item
	EvidenceOnly bool
	Seen         time.Time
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
}

func (c Choice) Action() string {
	if len(c.Steps) == 0 {
		return "Resell unchanged"
	}
	names := make([]string, len(c.Steps))
	for i, s := range c.Steps {
		names[i] = s.Name
	}
	return strings.Join(names, " → ")
}

type Report struct {
	Results                          []Choice
	Checked, Offered, Stale, Skipped int
	At                               time.Time
	Rates                            price.Rates
	League                           string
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

func (f Finder) Scan(ctx context.Context, filter Filters) (Report, error) {
	if f.Now.IsZero() {
		f.Now = time.Now()
	}
	report := Report{League: f.League, Rates: f.Rates, At: f.Now}
	if f.Source == nil || f.League == "" || filter.Class == "" {
		return report, errors.New("Choose a league and an equipment class.")
	}
	offers, err := f.Source.Offers(ctx, filter)
	if err != nil {
		return report, err
	}
	if f.Summarize == nil {
		f.Summarize = func(it *parser.Item) *price.ItemSummary { return price.CandidateSummary(it, price.Deps{}) }
	}
	pool := &price.Result{Item: &parser.Item{Class: filter.Class}, EstimatedAt: f.Now, Rates: f.Rates, League: f.League}
	banned, excluded := map[string]bool{}, map[string]bool{}
	for _, o := range offers {
		l := o.Listing
		if l.Status == price.ListingOwn && l.Seller != "" {
			banned[strings.ToLower(l.Seller)] = true
		}
		if l.ID != "" && (l.Status == price.ListingOwn || l.Status == price.ListingBait || l.Status == price.ListingDuplicate || l.Status == price.ListingUnpriced || l.Stuck) {
			excluded[l.ID] = true
		}
	}
	seen := map[string]bool{}
	var candidates []Offer
	offers = slices.Clone(offers)
	slices.SortStableFunc(offers, func(a, b Offer) int { return b.Seen.Compare(a.Seen) })
	for _, o := range offers {
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		l := o.Listing
		if l.Item == nil && o.Item != nil {
			l.Item = f.Summarize(o.Item)
			o.Listing = l
		}
		if l.Item == nil || !strings.EqualFold(l.Item.Class, filter.Class) || filter.Base != "" && !strings.EqualFold(filter.Base, l.Item.BaseType) {
			continue
		}
		if o.Seen.IsZero() || o.Seen.After(f.Now) || f.Now.Sub(o.Seen) >= price.ResultTTL || !l.Indexed.IsZero() && (l.Indexed.After(f.Now.Add(time.Minute)) || f.Now.Sub(l.Indexed) > 24*time.Hour) {
			report.Stale++
			continue
		}
		if l.Status == price.ListingOwn || l.Stuck || l.Status == price.ListingBait || l.Status == price.ListingDuplicate || l.Status == price.ListingUnpriced || banned[strings.ToLower(l.Seller)] || !valid(l.Divine) || l.Stack > 1 || excluded[l.ID] {
			continue
		}
		if l.ID != "" {
			if seen[l.ID] {
				continue
			}
			seen[l.ID] = true
		}
		if l.Seller != "" {
			pool.Compared = append(pool.Compared, l)
		}
		if o.EvidenceOnly || !filter.Matches(l.Item) || filter.MaxBuy > 0 && l.Divine > filter.MaxBuy || filter.Budget > 0 && l.Divine > filter.Budget {
			continue
		}
		if o.Item == nil {
			o.Item = l.Item.CraftCopy()
		}
		candidates = append(candidates, o)
	}
	report.Offered = len(pool.Compared)
	// Evaluate the cheapest candidates first. A bounded page avoids a long
	// interactive engine job on a large cache. All peers remain in evidence.
	slices.SortStableFunc(candidates, func(a, b Offer) int {
		if v := cmp.Compare(a.Listing.Divine, b.Listing.Divine); v != 0 {
			return v
		}
		return cmp.Compare(a.Listing.ID, b.Listing.ID)
	})
	cost := f.Cost
	quotes := map[string]craft.Use{}
	f.Cost = func(ctx context.Context, name string) (float64, bool) {
		if q, ok := quotes[name]; ok {
			return q.Each, q.Known
		}
		if cost == nil {
			return 0, false
		}
		v, ok := cost(ctx, name)
		quotes[name] = craft.Use{Name: name, Each: v, Known: ok && valid(v)}
		return v, ok && valid(v)
	}
	for i, o := range candidates {
		if i >= 32 {
			report.Skipped = len(candidates) - i
			break
		}
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		report.Checked++
		r, err := f.evaluate(ctx, pool, o, filter)
		if err != nil {
			return report, err
		}
		report.Results = append(report.Results, r...)
	}
	Sort(report.Results, "Profit")
	return report, ctx.Err()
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
			if x.BreakEven != y.BreakEven {
				return cmp.Compare(y.BreakEven, x.BreakEven)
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
		return cmp.Or(cmp.Compare(y.Conservative, x.Conservative), cmp.Compare(y.ROI, x.ROI), cmp.Compare(y.Sellers, x.Sellers), cmp.Compare(a.Action(), b.Action()))
	})
}

func classify(c *Choice, f Filters) {
	q, b := c.Quote, c.Before
	c.Group = Missing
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
		c.Reason = "No clear premium over selling unchanged after materials."
	case q.Loss > .5 || q.BreakEven+1e-9 < f.MinChance:
		c.Reason = "Too many outcomes lose money."
		if q.Net > 0 && q.High-q.Investment >= f.MinProfit {
			c.Group = Risk
		}
	case q.Conservative+1e-9 < f.MinProfit || q.ROI+1e-9 < f.MinROI || q.Conservative <= 0:
		c.Reason = "Below the minimum profit or return."
		if q.Net > 0 && q.High-q.Investment >= f.MinProfit && q.High/q.Investment >= 1+f.MinROI {
			c.Group = Risk
		}
	default:
		c.Group = Recommended
		c.Reason = "Lower comparable asks clear both thresholds."
	}
}

func (f Finder) evaluate(ctx context.Context, r *price.Result, o Offer, filter Filters) ([]Choice, error) {
	base := o.Listing
	before, err := r.StageBenchmark(ctx, base, base.Item)
	if err != nil {
		return nil, err
	}
	var list []Choice
	record := func(steps []Step, dist []Outcome) {
		q := Score(base.Divine, steps, dist, filter)
		if q.Known && (filter.MaxCraft > 0 && q.Cost > filter.MaxCraft || filter.Budget > 0 && q.Investment > filter.Budget) {
			return
		}
		c := Choice{Offer: o, Steps: steps, Quote: q, Before: before, Outcomes: dist}
		best := -1.
		for _, v := range dist {
			if v.Item == nil {
				continue
			}
			score := v.Probability
			if v.Market.Supported {
				score += 1
			}
			if score > best {
				best = score
				c.Projected = v.Item
			}
		}
		classify(&c, filter)
		list = append(list, c)
	}
	if filter.Preset != Slam {
		record(nil, []Outcome{{1, o.Item, before}})
	}
	cap := price.Capacity(base.Item)
	if o.Item == nil || !cap.Known {
		return []Choice{{Offer: o, Group: Missing, Before: before, Reason: "Missing advanced affix details. Import a full item copy."}}, nil
	}
	if !before.Supported {
		return []Choice{{Offer: o, Group: Missing, Before: before, Reason: "Need three independent close asks for the unchanged item. " + before.Reason}}, nil
	}
	modes := stages(ctx, o.Item, cap, filter, f.Cost)
	for _, m := range modes {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if len(m.steps) > 0 && filter.Preset != Slam {
			b, err := r.StageBenchmark(ctx, base, f.Summarize(m.item))
			if err != nil {
				return nil, err
			}
			record(m.steps, []Outcome{{1, m.item, b}})
		}
		if !filter.Slams || o.Item.Rarity != parser.RarityRare || cap.Prefixes+cap.Suffixes == 0 {
			continue
		}
		// Do not expand an entire roll table if even the slot counts
		// rule out three independent finished items.
		possible := map[string]bool{}
		for _, l := range r.Compared {
			t := l.Item
			if t == nil || l.Seller == "" || strings.EqualFold(l.Seller, base.Seller) || !strings.EqualFold(t.BaseType, base.Item.BaseType) || t.Rarity != "Rare" || t.Sockets != m.item.RuneSockets || t.Quality != m.item.Quality || !t.SlotsKnown || t.OpenPrefixes+t.OpenSuffixes != cap.Prefixes+cap.Suffixes-1 {
				continue
			}
			possible[strings.ToLower(l.Seller)] = true
		}
		if len(possible) < 3 {
			continue
		}
		p, e := craft.NewTargetPlanner(ctx, craft.Inputs{Engine: f.Engine, Item: m.item, CurrencyCost: f.Cost})
		if e != nil {
			if len(m.steps) == 0 {
				list = append(list, Choice{Offer: o, Group: Missing, Reason: e.Error(), Before: before})
			}
			continue
		}
		if !p.Capacity().Verified {
			continue
		}
		for _, a := range p.Slams(ctx) {
			steps := slices.Clone(m.steps)
			for _, u := range a.Uses {
				steps = append(steps, Step{u.Name, u.Name, 1, u.Each, u.Known, false})
			}
			if len(a.Uses) == 0 {
				continue
			}
			dist := make([]Outcome, 0, len(a.Outcomes))
			for j, x := range a.Outcomes {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				v := Outcome{Probability: x.P}
				if item, e := p.Preview(a, j); e == nil {
					props, ok := price.ProjectProperties(m.item, item)
					if ok || cap.QualityMaterial == "" {
						if ok {
							item.Properties = props
						}
						v.Item = item
						v.Market, err = r.StageBenchmark(ctx, base, f.Summarize(item))
						if err != nil {
							return nil, err
						}
					}
				}
				dist = append(dist, v)
			}
			record(steps, dist)
		}
	}
	if len(list) == 0 {
		return []Choice{{Offer: o, Before: before, Group: Missing, Reason: "No eligible slam with three comparable finished items in budget."}}, nil
	}
	Sort(list, "Profit")
	// One card per item in each group keeps different currencies from
	// crowding other offers off the page.
	var best []Choice
	for _, g := range []string{Recommended, Risk, Missing} {
		for _, v := range list {
			if v.Group == g {
				if g != Missing || len(best) == 0 {
					best = append(best, v)
				}
				break
			}
		}
	}
	return best, ctx.Err()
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
			if kind < minKind {
				continue
			}
			v, ok := cost(ctx, prep.Material)
			step := Step{prep.Action, prep.Material, prep.Count, v * float64(prep.Count), ok, prep.UpperBound}
			add(stage{prep.Item, append(slices.Clone(s.steps), step)}, next, kind)
		}
	}
	add(stage{it, nil}, c, 0)
	return out
}
