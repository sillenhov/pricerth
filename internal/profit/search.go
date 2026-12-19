package profit

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// A search owns a single price snapshot. A copy can advance independently
// when a cancelled worker and its replacement briefly overlap.
type Search struct {
	Report   Report
	finder   Finder
	filters  Filters
	queue    []Offer
	resales  resaleIndex
	pools    map[string]*price.Result
	finishes map[string]finishIndex
	quotes   map[string]craft.Use
}

func (f Finder) Scan(ctx context.Context, filters Filters) (Report, error) {
	s, err := f.Begin(ctx, filters)
	if err != nil {
		return Report{}, err
	}
	return s.Advance(ctx, nil)
}

func poolKey(t *price.ItemSummary) string {
	class := t.Class
	// Live data may identify a skill gem by the parent trade category.
	// Keep an imported skill gem and a listing of that same base together.
	cat := gamedata.ClassCategory(class)
	switch {
	case strings.HasPrefix(cat, "gem"):
		class = "Gems"
	case strings.HasPrefix(cat, "currency"):
		class = "Stackable Currency"
	}
	return class + "\x00" + t.BaseType
}

func (o Offer) identity() string {
	l := o.Listing
	if l.ID != "" {
		return l.ID
	}
	t := l.Item
	if key := resaleKey(l); key != "" {
		return "copy/" + l.Seller + "/" + t.Name + "/" + key
	}
	return fmt.Sprintf("copy/%s/%s/%s/%d/%d/%d/%s/%v/%v", l.Seller, poolKey(t), t.Name, t.ItemLevel, t.Quality, t.Sockets, t.Rarity, t.Printed, t.Mods)
}

// WatchKey keeps listing and seller identities out of saved alerts.
func (o Offer) WatchKey() string {
	h := sha256.Sum256([]byte(o.identity()))
	return fmt.Sprintf("%x", h[:16])
}

func (f Finder) Begin(ctx context.Context, filters Filters) (Search, error) {
	if f.Now.IsZero() {
		f.Now = time.Now()
	}
	if f.Source == nil || f.League == "" || filters.Class == "" {
		return Search{}, errors.New("Choose a league and an item type.")
	}
	filters, err := filters.Divines(f.Rates)
	if err != nil {
		return Search{}, err
	}
	offers, err := f.Source.Offers(ctx, filters)
	if err != nil {
		return Search{}, err
	}
	if f.Summarize == nil {
		f.Summarize = func(it *parser.Item) *price.ItemSummary { return price.CandidateSummary(it, price.Deps{}) }
	}
	source, _ := f.Source.(Local)
	f.Source = nil
	search := Search{finder: f, filters: filters, resales: resaleIndex{}, pools: map[string]*price.Result{}}
	r := &search.Report
	*r = Report{Coverage: source.Coverage, League: f.League, Rates: f.Rates, At: f.Now, Expires: f.Now.Add(price.ResultTTL)}
	var recipes recipeOffers
	if source.Markets != nil {
		recipes = newRecipeOffers()
	}
	banned, excluded := map[string]bool{}, map[string]bool{}
	eligible := map[string]bool{}
	for _, o := range offers {
		if o.Seen.After(f.Now) {
			continue
		}
		l := o.Listing
		if l.Status == price.ListingOwn && l.Seller != "" {
			banned[strings.ToLower(l.Seller)] = true
		}
		if l.ID != "" && f.Now.Sub(o.Seen) < price.ResultTTL {
			if l.UnreliableAsk() {
				excluded[l.ID] = true
			}
			if !o.EvidenceOnly {
				eligible[l.ID] = true
			}
		}
	}
	rules := filters.Searches()
	if filters.Category == Exchange || filters.Category == Recipes {
		rules = nil
	}
	if len(source.Presets) > 0 {
		rules = nil
		for i, st := range source.Presets {
			st.Filters.limitSpend(filters)
			rules = append(rules, st.Filters.Criteria)
			record := PresetResult{Strategy: st}
			if i < len(source.Reads) {
				record.Coverage = source.Reads[i]
			}
			r.Presets = append(r.Presets, record)
		}
	}
	queues := make([][]Offer, len(rules))
	needsResale := map[string]bool{}
	offers = slices.Clone(offers)
	slices.SortStableFunc(offers, func(a, b Offer) int { return b.Seen.Compare(a.Seen) })
	seen := map[string]bool{}
	for _, o := range offers {
		if ctx.Err() != nil {
			return Search{}, ctx.Err()
		}
		l := o.Listing
		if l.Item == nil && o.Item != nil {
			l.Item = f.Summarize(o.Item)
			o.Listing = l
		}
		matched := slices.ContainsFunc(rules, func(c Criteria) bool { return c.includes(l.Item) })
		part, relevant := recipes.match(l)
		if relevant && !filters.Category.recipe(part.class) {
			relevant = false
		}
		// Once a side was checked, older cached listings cannot supply
		// missing sellers or make an unavailable base look affordable.
		if ids, checked := source.recipeIDs[part]; checked && !slices.Contains(ids, l.ID) {
			relevant = false
		}
		if !matched && !relevant {
			continue
		}
		if o.Seen.IsZero() || o.Seen.After(f.Now) || f.Now.Sub(o.Seen) >= price.ResultTTL || !l.Indexed.IsZero() && (l.Indexed.After(f.Now.Add(time.Minute)) || f.Now.Sub(l.Indexed) > 24*time.Hour) {
			if matched {
				r.Stale++
			}
			continue
		}
		if l.UnreliableAsk() || banned[strings.ToLower(l.Seller)] || !valid(lotPrice(l)) || l.Stack < 0 || excluded[l.ID] {
			continue
		}
		l.Divine = lotPrice(l)
		l.Amount *= float64(max(1, l.Stack))
		o.Listing = l
		key := o.identity()
		if seen[key] {
			continue
		}
		seen[key] = true
		if until := o.Seen.Add(price.ResultTTL); until.Before(r.Expires) {
			r.Expires = until
		}
		if relevant {
			recipes.add(part, l)
			if _, checked := source.recipeIDs[part]; checked && o.Origin == "Trade" && o.InstantBuyout() {
				r.recipeStock = append(r.recipeStock, l)
			}
		}
		if !matched {
			continue
		}
		k := poolKey(l.Item)
		p := search.pools[k]
		if p == nil {
			p = &price.Result{Item: &parser.Item{Class: l.Item.Class}, EstimatedAt: f.Now, Rates: f.Rates, League: f.League}
			search.pools[k] = p
		}
		if l.Seller != "" && !l.Item.Uncertain {
			if !l.Item.Fixed && !l.Item.Corrupted && l.Stack <= 1 {
				p.Compared = append(p.Compared, l)
			} else {
				search.resales.add(l)
			}
			r.Offered++
		}
		if o.EvidenceOnly {
			// A newer comparable can update an existing candidate's price.
			// A listing seen only in a comparison stays evidence-only.
			if !eligible[l.ID] {
				continue
			}
			o.EvidenceOnly = false
		}
		if filters.MaxBuy > 0 && l.Divine > filters.MaxBuy || filters.Budget > 0 && l.Divine > filters.Budget {
			r.OverBudget++
			continue
		}
		// Give a more specific base the first chance to claim a shared offer.
		n := -1
		for i, c := range rules {
			if !c.Matches(l.Item) {
				continue
			}
			if len(r.Presets) > 0 {
				if cap := r.Presets[i].Filters.purchaseCap(); cap > 0 && l.Divine > cap {
					continue
				}
				o.presets = append(o.presets, i)
			}
			if n < 0 || c.Base != "" && rules[n].Base == "" || c.Base == rules[n].Base && len(queues[i]) < len(queues[n]) {
				n = i
			}
		}
		if n < 0 {
			r.Filtered++
			continue
		}
		o.resolveItem()
		if o.resaleOnly() {
			needsResale[k] = true
		}
		o.Search = n
		if len(r.Presets) > 0 {
			o.Search = 0
			o.Preset = n
		}
		queues[n] = append(queues[n], o)
	}
	if source.Markets != nil {
		r.Markets = source.withRecipes(recipes, f.Rates, filters)
	}
	indexes := map[string]finishIndex{}
	search.finishes = indexes
	for k, p := range search.pools {
		indexes[k] = finishes(p.Compared)
		if needsResale[k] {
			for _, l := range p.Compared {
				search.resales.add(l)
			}
		}
	}
	for _, q := range queues {
		for i := range q {
			if ctx.Err() != nil {
				return Search{}, ctx.Err()
			}
			o := &q[i]
			o.potential = indexes[poolKey(o.Listing.Item)].margin(o.Listing, filters)
		}
		slices.SortStableFunc(q, func(a, b Offer) int {
			return cmp.Or(cmp.Compare(b.potential, a.potential), cmp.Compare(a.Listing.Divine, b.Listing.Divine), cmp.Compare(a.Listing.ID, b.Listing.ID))
		})
	}
	for i := 0; ; i++ {
		start := len(search.queue)
		for _, q := range queues {
			if i < len(q) {
				search.queue = append(search.queue, q[i])
			}
		}
		if len(search.queue) == start {
			break
		}
	}
	r.Skipped = len(search.queue)
	return search, ctx.Err()
}

// ForOffer keeps just the evidence for one simulator window. The
// discovery queue and other items' decision trees can then be released.
func (s Search) ForOffer(o Offer) Search {
	if o.Listing.Item == nil {
		return Search{}
	}
	k := poolKey(o.Listing.Item)
	s.filters = s.Report.FiltersFor(o, s.filters)
	s.Report.Presets = nil
	s.Report.Markets = MarketReview{}
	s.Report.Results, s.queue, s.Report.Suggestions = nil, nil, nil
	s.resales = nil
	s.pools = map[string]*price.Result{k: s.pools[k]}
	s.finishes = map[string]finishIndex{k: s.finishes[k]}
	return s
}

// Next evaluates up to 32 new offers without discarding earlier matches.
func (s *Search) Next(ctx context.Context) (Report, error) {
	return s.advance(ctx, nil, 32)
}

// Advance publishes immutable checkpoints. A cancelled search can continue
// with the next unexamined offer, using the original observation times.
func (s *Search) Advance(ctx context.Context, progress func(Search)) (Report, error) {
	return s.advance(ctx, progress, len(s.queue))
}

func (s *Search) advance(ctx context.Context, progress func(Search), limit int) (Report, error) {
	var last time.Time
	r, f := s.Report, s.finder
	r.Partial = false
	r.Results = slices.Clone(r.Results)
	r.Presets = slices.Clone(r.Presets)
	cost := f.Cost
	quotes := maps.Clone(s.quotes)
	if quotes == nil {
		quotes = map[string]craft.Use{}
	}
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
	markets := map[string]*price.StageMarket{}
	prepared := map[string]bool{}
	for _, o := range s.queue[r.Checked:min(len(s.queue), r.Checked+limit)] {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		key := poolKey(o.Listing.Item)
		p := s.pools[key]
		var matches []Choice
		// A single purchase can match different recipes. Price every one
		// against the same evidence, keeping just its best result.
		for i := 0; i < max(1, len(o.presets)); i++ {
			if len(o.presets) > 0 {
				o.Preset = o.presets[i]
			}
			filter := r.FiltersFor(o, s.filters)
			var choices []Choice
			if o.resaleOnly() {
				choices = s.resales.evaluate(o, filter, f.Now)
			} else {
				if markets[key] == nil {
					markets[key] = p.Stages()
				}
				var err error
				choices, err = f.evaluate(ctx, markets[key], s.finishes[key], o, filter)
				if err != nil {
					return r, err
				}
			}
			if len(r.Presets) > 0 {
				r.Presets[o.Preset].record(choices)
			}
			if len(choices) > 0 && (len(matches) == 0 || prefer(choices[0], matches[0])) {
				matches = choices
			}
		}
		// Even an unsupported resale can be researched. Fetch each
		// applicable material once, without putting network I/O in the UI.
		if len(matches) == 1 && matches[0].Offer.Item != nil && !prepared[key] && len(r.FiltersFor(matches[0].Offer, s.filters).Sequence) == 0 {
			cap := price.Capacity(o.Listing.Item)
			if cap.Known && cap.QualityMaterial != "" {
				prepared[key] = true
				if s.filters.Quality {
					f.Cost(ctx, cap.QualityMaterial)
				}
				if s.filters.Sockets {
					f.Cost(ctx, "Artificer's Orb")
				}
				if s.filters.Runes {
					for _, r := range craft.IronRunes() {
						f.Cost(ctx, r)
					}
				}
			}
		}
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		if len(matches) == 0 {
			r.Below++
		}
		r.Results = append(r.Results, matches...)
		r.Checked++
		r.Skipped--
		// Do not clone long result lists on every tick. Deliver early results
		// immediately, then bound the number of outstanding UI snapshots.
		if progress != nil && (r.Checked <= 2 || time.Since(last) >= 150*time.Millisecond) {
			last = time.Now()
			snapshot := *s
			snapshot.quotes = maps.Clone(quotes)
			snapshot.Report = r
			snapshot.Report.Partial = r.Skipped > 0
			snapshot.Report.Presets = slices.Clone(r.Presets)
			snapshot.Report.Results = slices.Clone(r.Results)
			Sort(snapshot.Report.Results, "Profit")
			progress(snapshot)
		}
	}
	Sort(r.Results, "Profit")
	r.Suggestions = Discover(r, s.filters)
	s.quotes = quotes
	s.Report = r
	return r, ctx.Err()
}
