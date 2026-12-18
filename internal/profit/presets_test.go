package profit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func TestProfitAllPresets(t *testing.T) {
	shared := Default()
	shared.Budget, shared.MaxBuy, shared.MaxCraft, shared.MinROI = 12, 11, 2, .4
	shared.Runes = false
	custom := Default()
	custom.Class, custom.Budget, custom.MaxBuy, custom.MinProfit = "Boots", 40, 6, 3
	custom.Sequence = []string{"Socket"}
	list := AllPresets(shared, []Strategy{{"Mine", custom}})
	if len(list) != len(Ideas())+1 {
		t.Fatal(len(list))
	}
	got := list[0].Filters
	if got.Budget != 12 || got.MaxBuy != 6 || got.MaxCraft != 2 || got.MinROI != .4 || got.MinProfit != 3 || !slices.Equal(got.Sequence, custom.Sequence) || custom.Budget != 40 || got.Runes {
		t.Fatal(got)
	}
	for _, p := range list {
		if p.Filters.Budget != 12 || p.Filters.Runes {
			t.Error(p)
		}
	}
	shared.Class = "Amulets"
	shared.Others = []Criteria{{Class: "Boots"}}
	if len(AllPresets(shared, nil)) != len(Ideas())+2 {
		t.Fatal("shortlist omitted")
	}
}

func TestProfitPresetOverlapAndResume(t *testing.T) {
	p, f := market(t, 12)
	items := p.Source.(Snapshot)
	items[1].EvidenceOnly = false
	items[1].Listing.Divine = 4
	expensive := f
	expensive.Finish = price.ItemTotals{"Energy Shield": 800}
	cheap := f
	cheap.Sequence = []string{"Quality"}
	cheap.Budget = 6
	p.Source = Local{League: p.League, Market: items, Presets: []Strategy{{"Unreachable", expensive}, {"Quality only", cheap}, {"Same", cheap}}}
	run, e := p.Begin(t.Context(), Default())
	if e != nil {
		t.Fatal(e)
	}
	var snapshot Search
	r, e := run.Advance(t.Context(), func(v Search) {
		if v.Report.Checked == 1 {
			snapshot = v
		}
	})
	if e != nil || r.Checked != 2 || len(r.Results) != 2 || len(r.Presets) != 3 {
		t.Fatal(e, r.Checked, len(r.Results), r.Presets)
	}
	for _, st := range r.Presets {
		if st.Checked != 2 {
			t.Fatal("overlap skipped", st)
		}
	}
	if r.Presets[0].Picks != 0 || r.Presets[1].Picks != 2 || r.Presets[2].Picks != 2 {
		t.Fatal(r.Presets)
	}
	if snapshot.Report.Presets[1].Checked != 1 || !snapshot.Report.Partial {
		t.Fatal("mutated checkpoint")
	}
	again, e := snapshot.Advance(t.Context(), nil)
	if e != nil || !reflect.DeepEqual(r, again) {
		t.Fatal("resume changed results", e)
	}
	first := r.Results[0]
	if first.Quote.Conservative != 7 || first.Offer.Preset != 1 || first.Offer.Search != 0 || run.ForOffer(first.Offer).filters.Budget != 6 || len(first.Steps) != 1 {
		t.Fatal("wrong recipe or rank", first)
	}
	f.Budget = 4.99
	r, e = p.Scan(t.Context(), f)
	if e != nil || r.OverBudget != 1 || len(r.Results) != 1 || r.Results[0].Quote.Investment > f.Budget || r.Presets[1].Filters.Budget != 4.99 {
		t.Fatal(e, r.OverBudget, r.Checked)
	}
}

func TestProfitLeadRequiresIndependentFinishedPrices(t *testing.T) {
	p, f := market(t, 10)
	src := p.Source.(Snapshot)
	// Only one unchanged comparison. Every finish has six independent
	// sellers and clearing profit but the unchanged alternative is unknown.
	p.Source = append(slices.Clone(src[:2]), src[7:]...)
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 {
		t.Fatal(e, len(r.Results))
	}
	c := r.Results[0]
	if c.Group != Lead || c.Quote.Conservative != 4 || c.Quote.Low != 10 || c.Quote.Sellers != 6 || c.Quote.Coverage != 0 || c.Before.Supported || len(r.Suggestions) > 0 || c.Projected == nil {
		t.Fatal(c.Group, c.Quote)
	}
	for _, adjust := range []func(*Filters){
		func(f *Filters) { f.Budget = 5.9 }, func(f *Filters) { f.HighOnly = true }, func(f *Filters) { f.MinProfit = 4.1 },
		func(f *Filters) { f.MinROI = .7 }, func(f *Filters) { f.Finish = price.ItemTotals{"Energy Shield": 500} }, func(f *Filters) { f.Sequence = []string{"Socket"} },
	} {
		restricted := f
		adjust(&restricted)
		r, e := p.Scan(t.Context(), restricted)
		if e != nil || slices.ContainsFunc(r.Results, func(c Choice) bool { return c.Group == Lead || c.Group == Recommended }) {
			t.Fatal("unsafe lead", e, restricted)
		}
	}
	f.Sequence = []string{"Quality"}
	r, e = p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 || r.Results[0].Group != Lead {
		t.Fatal("exact preparation missed", e)
	}
	for j := range p.Source.(Snapshot)[2:] {
		p.Source.(Snapshot)[j+2].Listing.Seller = "one"
	}
	r, e = p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 || r.Results[0].Group != Missing {
		t.Fatal("one seller", e, r.Checked)
	}
}

func TestProfitMergedRollsAndBondedRunes(t *testing.T) {
	p, _ := market(t, 10)
	f := highESFinish().Filters
	items := p.Source.(Snapshot)
	for i := range items {
		it := items[i].Item
		it.Properties["Energy Shield"] = 633
		it.Mods = []parser.Mod{{Type: parser.ModExplicit, Text: "132% increased Energy Shield", Header: 1, Affix: parser.AffixPrefix, Tier: 2, Values: []float64{132}}}
		it.BaseType = "Vile Robe"
		if i >= 7 {
			it.Properties["Energy Shield"] = 878
			it.RuneSockets = 2
			for _, text := range []string{"36% increased Armour, Evasion and Energy Shield", "Bonded: +40 to maximum Life", "Bonded: +40 to maximum Mana"} {
				it.Mods = append(it.Mods, parser.Mod{Type: parser.ModRune, Text: text})
			}
		}
		s := price.CandidateSummary(it, price.Deps{})
		s.SocketContentsKnown = true
		s.OccupiedSockets = it.RuneSockets
		s.OpenPrefixes = 0
		items[i].Listing.Item = s
		items[i].Item = nil
	}
	f.Finish["Energy Shield"] = 870
	p.Cost = func(ctx context.Context, n string) (float64, bool) {
		v, ok := map[string]float64{"Artificer's Orb": .004593, "Armourer's Scrap": .009298, "Greater Iron Rune": .02259}[n]
		return v, ok
	}
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 {
		t.Fatal(e, r.Checked)
	}
	c := r.Results[0]
	if c.Group != Recommended || !c.Offer.PreparationOnly || len(c.Steps) != 5 || c.Projected.Properties["Energy Shield"] != 878 || c.Quote.Cost < .240325 || c.Quote.Cost > .240327 {
		t.Fatal(c.Group, c.Reason, c.Quote)
	}
	if c.Offer.Item.Advanced || c.Offer.Item.Quality != 0 {
		t.Fatal("fabricated or changed original")
	}
	if next := c.ProjectedSummary(); !next.SlotsKnown || next.OpenPrefixes != 0 || !next.SocketContentsKnown || next.OccupiedSockets != 2 {
		t.Fatal("preparation lost verified slots", next)
	}
	for _, o := range items[7:] {
		o.Listing.Item.Mods = append(o.Listing.Item.Mods, price.ItemMod{Domain: "rune", Text: "+12 to Strength"})
	}
	r, e = p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 || r.Results[0].Group != Missing {
		t.Fatal("unrelated rune counted", e)
	}
}

func TestProfitPresetLiveBatches(t *testing.T) {
	f := Default()
	f.Budget = 20
	first, second := f, f
	first.Class, second.Class = "Helmets", "Body Armours"
	third := first
	third.Finish = price.ItemTotals{"Energy Shield": 400}
	var order []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var q trade.SearchRequest
			if e := json.NewDecoder(r.Body).Decode(&q); e != nil {
				t.Error(e)
				return
			}
			c := q.Query.Filters[trade.GroupType].Filters["category"].Option
			if *q.Query.Filters[trade.GroupTrade].Filters["price"].Max != 20 {
				t.Error("wrong budget")
			}
			order = append(order, c)
			ids := []string{}
			for i := range 17 {
				ids = append(ids, fmt.Sprintf("%s%d", c, i))
			}
			json.NewEncoder(w).Encode(trade.SearchResponse{ID: c, Result: ids, Total: 32})
			return
		}
		var replies []trade.FetchResult
		ids := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/trade2/fetch/"), ",")
		order = append(order, ids[0])
		for _, id := range ids {
			v := trade.FetchResult{ID: id, Item: trade.ItemDetails{Rarity: "Rare", BaseType: "Test", ItemLevel: 80, Unidentified: true}}
			v.Listing.Price = &trade.Price{Amount: 4, Currency: "divine"}
			v.Listing.Account.Name = "seller " + id
			replies = append(replies, v)
		}
		json.NewEncoder(w).Encode(map[string]any{"result": replies})
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", nil)
	client.BaseURL = srv.URL
	l := Local{League: "Example", Presets: []Strategy{{"a", first}, {"b", second}, {"a alternate", third}}}
	l.fetchPresets(t.Context(), liveMarket{client: client}, 0)
	if !slices.Equal(order, []string{"armour.helmet", "armour.helmet0", "armour.chest", "armour.chest0", "armour.helmet10", "armour.chest10"}) || len(l.Market) != 34 || l.Coverage.Total != 64 || !l.Coverage.Incomplete() || l.Reads[2].Fetched != 17 {
		t.Fatal(order, l.Coverage, l.Reads)
	}
	p := Finder{League: l.League, Source: l, Now: time.Now()}
	r, e := p.Scan(t.Context(), f)
	if e != nil || r.Checked != 34 || len(r.Presets) != 3 || r.Presets[2].Checked != 17 {
		t.Fatal(e, r.Checked, r.Presets)
	}
}

func TestProfitPresetsRespectCooldown(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", trade.NewLimiter("", nil))
	client.BaseURL = srv.URL
	l := Local{League: "Example", Presets: AllPresets(Default(), nil)}
	l.fetchPresets(t.Context(), liveMarket{client: client}, 0)
	if calls != 1 || !l.Coverage.Incomplete() || len(l.Reads) != len(Ideas()) || l.Reads[len(l.Reads)-1].Problem == "" {
		t.Fatal(calls, l.Coverage)
	}
}

func TestProfitPresetEarlyFinish(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method == http.MethodPost {
			json.NewEncoder(w).Encode(trade.SearchResponse{ID: "first", Result: []string{"example"}, Total: 1})
			return
		}
		v := trade.FetchResult{ID: "example", Item: trade.ItemDetails{Rarity: "Rare", BaseType: "Test", ItemLevel: 80, Unidentified: true}}
		v.Listing.Price = &trade.Price{Amount: 4, Currency: "divine"}
		v.Listing.Account.Name = "seller"
		json.NewEncoder(w).Encode(map[string]any{"result": []trade.FetchResult{v}})
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", nil)
	client.BaseURL = srv.URL
	l := Local{League: "Example", Presets: AllPresets(Default(), nil), Reading: func(n int, stop context.CancelFunc) {
		if n > 0 {
			stop()
		}
	}}
	l.fetchPresets(t.Context(), liveMarket{client: client}, 0)
	if calls != 2 || len(l.Market) != 1 || !strings.Contains(l.Coverage.Problem, "Stopped early") || l.Reads[1].Problem == "" {
		t.Fatal(calls, l.Coverage)
	}
	p := Finder{League: l.League, Source: l, Now: time.Now()}
	r, e := p.Scan(t.Context(), Default())
	if e != nil || len(r.Presets) != len(Ideas()) {
		t.Fatal(e, r.Presets)
	}
	first := l.Presets[0]
	r.PrioritizeUnseen(l.Presets)
	if !reflect.DeepEqual(first, l.Presets[len(l.Presets)-1]) {
		t.Fatal("repeated the completed probe")
	}
}

func TestProfitTargetedFinishCriteria(t *testing.T) {
	p, _ := market(t, 10)
	o := p.Source.(Snapshot)[0]
	it := o.Item
	it.BaseType = "Vile Robe"
	it.Properties["Energy Shield"] = 633
	it.Mods = append(it.Mods, parser.Mod{Type: parser.ModExplicit, Text: "132% increased Energy Shield", Header: 2, Affix: parser.AffixPrefix, Tier: 2, Values: []float64{132}})
	o.Listing.Item = price.CandidateSummary(it, price.Deps{})
	f := Ideas()[0].Filters
	b, ok := comparisonProbe(Snapshot{o}, f, f.Criteria)
	if !ok || b.Criteria.Totals["Energy Shield"] < 850 || b.Criteria.Totals["Sockets"] != 2 {
		t.Fatal("weakest stock crowds out projected finish", b)
	}
	f = resistantRobe().Filters
	q := Probe{Criteria: f.Criteria, Finished: true}.query(f)
	if len(q.Query.Stats) != 1 || len(q.Query.Stats[0].Filters) != 2 || q.Query.Filters[trade.GroupTrade] != nil {
		t.Fatal("lost resistance constraints")
	}
}

func TestProfitPresetFullCatalogue(t *testing.T) {
	limits := Default()
	limits.Budget = 11
	presets := AllPresets(limits, nil)
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req trade.SearchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		group := req.Query.Filters[trade.GroupTrade]
		if req.Query.Type == "Vile Robe" || req.Query.Type == "Trarthan Cannon" {
			if group != nil {
				t.Error("narrow finish search excluded other currencies")
			}
		} else if group == nil || group.Filters["price"].Max == nil || *group.Filters["price"].Max != 11 {
			t.Error("budget missing from broad starting search")
		}
		requests++
		// One invalid criterion must not suppress unrelated searches.
		if requests == 2 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(trade.SearchResponse{})
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", nil)
	client.BaseURL = srv.URL
	l := Local{League: "Example", Presets: presets}
	l.fetchPresets(t.Context(), liveMarket{client: client}, 0)
	if requests != len(presets) || len(l.Reads) != len(presets) || l.Reads[1].Problem == "" || l.Reads[len(l.Reads)-1].Problem != "" {
		t.Fatal(requests, l.Reads)
	}
}

type presetClock struct {
	at   time.Time
	wait time.Duration
}

func (c *presetClock) Now() time.Time { return c.at }
func (c *presetClock) Sleep(ctx context.Context, d time.Duration) error {
	c.at = c.at.Add(d)
	c.wait += d
	return ctx.Err()
}

func TestProfitTemporaryGateway(t *testing.T) {
	for _, test := range []struct {
		name     string
		code     int
		text     string
		retry    string
		requests int
	}{
		{"transient", 502, "Bad Gateway", "", 4},
		{"persistent", 504, "Gateway Timeout", "", 2},
		{"maintenance", 503, "Maintenance", "", 1},
		{"explicit", 502, "Scheduled maintenance", "", 1},
		{"backoff", 502, "Bad Gateway", "600", 1},
		{"limit", 429, "Too Many Requests", "600", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls%2 == 1 || test.name == "persistent" {
					w.Header().Set("Content-Type", "text/html")
					if test.retry != "" {
						w.Header().Set("Retry-After", test.retry)
					}
					w.WriteHeader(test.code)
					fmt.Fprint(w, "<html>"+test.text+"</html>")
					return
				}
				if r.Method == http.MethodPost {
					json.NewEncoder(w).Encode(trade.SearchResponse{ID: "first", Result: []string{"test"}, Total: 1})
					return
				}
				v := trade.FetchResult{ID: "test", Item: trade.ItemDetails{Rarity: "Rare", BaseType: "Test", Unidentified: true}}
				v.Listing.Price = &trade.Price{Amount: 4, Currency: "divine"}
				v.Listing.Account.Name = "seller"
				json.NewEncoder(w).Encode(map[string]any{"result": []trade.FetchResult{v}})
			}))
			defer srv.Close()
			clock := &presetClock{at: time.Now()}
			client := trade.NewClient(srv.Client(), "test", "", trade.NewLimiter("", clock))
			client.BaseURL = srv.URL
			l := Local{League: "Example", Presets: []Strategy{Ideas()[0]}}
			l.fetchPresets(t.Context(), liveMarket{client: client}, 0)
			if calls != test.requests || clock.wait != time.Duration(test.requests/2)*8*time.Second {
				t.Fatal(calls, clock.wait, l.Coverage)
			}
			if test.name == "transient" {
				if l.Coverage.Incomplete() || len(l.Market) != 1 || l.Coverage.Fetched != 1 {
					t.Fatal("did not recover", l.Coverage)
				}
			} else if !l.Coverage.Incomplete() || len(l.Market) > 0 {
				t.Fatal("false completion", l.Coverage)
			}
		})
	}
}

func TestProfitOneRuneOnSmallBudget(t *testing.T) {
	const ex = 1. / 268.8
	p, _ := market(t, 1./18.52)
	f := oneRuneRobe().Filters
	f.Budget, f.MinROI, f.MinProfit = 10*ex, 1, 0
	shared := Default()
	shared.MinROI = 1
	if first := AllPresets(shared, nil)[0]; first.Name != oneRuneRobe().Name {
		t.Fatal(first.Name)
	}
	items := p.Source.(Snapshot)
	for i := range items {
		it := items[i].Item
		it.BaseType, it.Quality, it.RuneSockets = "Vile Robe", 20, 2
		n := 1
		it.Properties["Energy Shield"] = 570
		if i >= 7 {
			n = 2
			it.Properties["Energy Shield"] = 657
		} else {
			items[i].Listing.Divine = ex
		}
		it.EmptyRuneSockets = 2 - n
		for _, line := range []string{fmt.Sprintf("%d%% increased Armour, Evasion and Energy Shield", 18*n), fmt.Sprintf("Bonded: +%d to maximum Life", 20*n), fmt.Sprintf("Bonded: +%d to maximum Mana", 20*n)} {
			it.Mods = append(it.Mods, parser.Mod{Type: parser.ModRune, Text: line})
		}
		s := price.CandidateSummary(it, price.Deps{})
		s.SocketContentsKnown, s.OccupiedSockets = true, n
		items[i].Listing.Item, items[i].Item = s, nil
	}
	p.Cost = func(_ context.Context, name string) (float64, bool) { return .02165, name == "Greater Iron Rune" }
	finish, ok := comparisonProbe(items, f, f.Criteria)
	if !ok || !finish.Criteria.Matches(items[7].Listing.Item) || f.Matches(items[7].Listing.Item) {
		t.Fatal("only the starting item should require an empty socket", finish)
	}
	empty := Default()
	empty.Totals = price.ItemTotals{"Empty sockets": 1}
	q := marketRequest(empty, nil).Query.Filters[trade.GroupEquipment].Filters["total_augment_sockets"]
	if q.Min == nil || *q.Min != 1 {
		t.Fatal("socket filter missing", q)
	}
	r, err := p.Scan(t.Context(), f)
	if err != nil || len(r.Results) != 1 {
		t.Fatal(err, r.Checked, len(r.Results))
	}
	c := r.Results[0]
	if c.Group != Recommended || !c.Offer.PreparationOnly || len(c.Steps) != 1 || c.Steps[0].Material != "Greater Iron Rune" || c.Quote.ROI < 1.12 || c.Quote.ROI > 1.13 || c.Projected.EmptyRuneSockets != 0 || c.Offer.Item.EmptyRuneSockets != 1 || c.Projected.Properties["Energy Shield"] != 657 {
		t.Fatal(c.Group, c.Reason, c.Quote, c.Steps, c.Projected)
	}
	f.Budget = 6 * ex
	r, err = p.Scan(t.Context(), f)
	if err != nil || len(r.Results) > 0 && (r.Results[0].Group == Recommended || r.Results[0].Group == Lead) {
		t.Fatal("materials exceed budget", err)
	}
	s := *items[0].Listing.Item
	s.SocketContentsKnown = false
	if f.Matches(&s) || s.PreparationCopy() != nil {
		t.Fatal("unknown sockets")
	}
	s.SocketContentsKnown, s.OccupiedSockets = true, 2
	if f.Matches(&s) || s.PreparationCopy() != nil {
		t.Fatal("full sockets")
	}
	s.OccupiedSockets = 1
	s.Mods = append(s.Mods, price.ItemMod{Domain: "rune", Text: "+12 to Strength"})
	if s.PreparationCopy() != nil {
		t.Fatal("unaccounted rune")
	}
}
