package profit

import (
	"math"
	"pricerth/internal/price"
	"strings"
	"testing"
	"time"
)

func TestProfitDiscoverRepeatable(t *testing.T) {
	p, f := market(t, 10)
	src := p.Source.(Snapshot)
	src[1].EvidenceOnly = false
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Suggestions) != 1 || r.Suggestions[0].Sellers != 2 || r.Suggestions[0].Best != 4 || len(r.Results[0].Alternatives) != 2 {
		t.Fatal(e, r.Suggestions)
	}
	if !r.Suggestions[0].Filters.Matches(r.Results[0].Offer.Listing.Item) {
		t.Fatal("own preset cannot find the item")
	}
	r.Partial = true
	if len(Discover(r, f)) != 0 {
		t.Fatal("unconfirmed pattern")
	}
	r.Partial = false
	r.Results[0].Offer.Listing.Seller = strings.ToUpper(r.Results[1].Offer.Listing.Seller)
	if len(Discover(r, f)) != 0 {
		t.Fatal("one seller created a pattern")
	}
	src[1].Listing.Divine = 10
	p, f = market(t, 5)
	p.Source.(Snapshot)[1].EvidenceOnly = false
	r, e = p.Scan(t.Context(), f)
	if e != nil || len(r.Suggestions) > 0 {
		t.Fatal(e, "no premium")
	}
}

func TestProfitResearchHighES(t *testing.T) {
	p, _ := market(t, 10)
	o := p.Source.(Snapshot)[0]
	o.Listing.Item = price.CandidateSummary(o.Item, price.Deps{})
	f := Ideas()[0].Filters
	if !f.Matches(o.Listing.Item) {
		t.Fatal("zero quality item missed")
	}
	for _, empty := range []int{0, 1} {
		o.Item.RuneSockets = empty
		o.Item.EmptyRuneSockets = empty
		o.Listing.Item = price.CandidateSummary(o.Item, price.Deps{})
		if !f.Matches(o.Listing.Item) {
			t.Fatal("confirmed empty socket excluded")
		}
		options := (Search{filters: f}).Finishes(Choice{Offer: o})
		full := false
		for _, v := range options {
			if strings.Contains(v.Label, "2 × Perfect Iron Rune") && v.Item.Quality == 20 && v.Item.RuneSockets == 2 {
				full = true
				if v.Item.Properties["Energy Shield"] != 672 {
					t.Fatal(v.Item.Properties)
				}
			}
		}
		if !full || o.Item.Quality != 0 || o.Item.RuneSockets != empty {
			t.Fatal("bad preview", empty, len(options))
		}
	}
}

func TestProfitCustomRecipe(t *testing.T) {
	p, f := market(t, 10)
	f.Finish = price.ItemTotals{"Energy Shield": 480, "Quality": 20}
	for _, steps := range [][]string{nil, {"Quality"}, {"Armourer's Scrap"}} {
		f.Sequence = steps
		r, e := p.Scan(t.Context(), f)
		if e != nil || len(r.Results) != 1 || r.Results[0].Group != Recommended || r.Results[0].Quote.GoalChance != 1 || r.Results[0].Quote.Cost != 1 {
			t.Fatal(e, r.Results)
		}
	}
	f.Finish["Energy Shield"] = 481
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 0 {
		t.Fatal("unmet finish", e)
	}
	f.Sequence = []string{"Quality", "Quality"}
	r, e = p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 || r.Results[0].Group != Missing {
		t.Fatal("illegal sequence was replaced", e)
	}
	f.Sequence = []string{"Quality"}
	f.Budget = 5.1
	r, e = p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 || r.Results[0].Group != Missing || !strings.Contains(r.Results[0].Reason, "budget") {
		t.Fatal("overspend", e)
	}
}

func TestProfitResearchMinimumAsk(t *testing.T) {
	p, f := market(t, 10)
	p.Source = p.Source.(Snapshot)[:1]
	f.Runes, f.Sockets = true, true
	f.Finish = price.ItemTotals{"Energy Shield": 600, "Quality": 20, "Sockets": 2}
	f.Budget = 6.2
	s, e := p.Begin(t.Context(), f)
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.Advance(t.Context(), nil)
	if e != nil || len(r.Results) != 1 || r.Results[0].Group != Missing || len(r.Suggestions) > 0 {
		t.Fatal(e, r)
	}
	list := s.Finishes(r.Results[0])
	if len(list) == 0 {
		t.Fatal("no preview")
	}
	for _, v := range list {
		if !v.Known || v.Item.Properties["Energy Shield"] < 600 || v.Item.Quality != 20 || v.Item.RuneSockets != 2 || math.Abs(v.Cost-1.2) > 1e-8 || math.Abs(v.MinimumAsk-7.75) > 1e-8 {
			t.Fatal(v)
		}
	}
	s.filters.Budget = 6.19
	if n := len(s.Finishes(r.Results[0])); n != 0 {
		t.Fatal("preview was over budget", n)
	}
	s.filters.Budget = 6.2
	delete(s.quotes, "Armourer's Scrap")
	for _, v := range s.Finishes(r.Results[0]) {
		if v.Known || v.MinimumAsk != 0 {
			t.Fatal("unpriced material treated as free")
		}
	}
}

func TestProfitResearchStrategyKeepsCriteria(t *testing.T) {
	p, f := market(t, 10)
	f.Totals = price.ItemTotals{"Energy Shield": 397}
	f.ExcludeMod = "cold"
	f.Level = 80
	f.Unsocketed = true
	q, e := p.Scan(t.Context(), f)
	if e != nil || len(q.Results) != 1 {
		t.Fatal(q, e)
	}
	st := FromChoice(q.Results[0], f)
	if st.Filters.Totals["Energy Shield"] != 400 || f.Totals["Energy Shield"] != 397 || st.Filters.Level != 80 || st.Filters.ExcludeMod != "cold" || !st.Filters.Unsocketed {
		t.Fatal(st)
	}
}

func TestProfitProbeCandidateRefresh(t *testing.T) {
	p, f := market(t, 10)
	list := p.Source.(Snapshot)
	list[0].Listing.ID = "candidate"
	update := list[0]
	update.EvidenceOnly = true
	update.Listing.Divine = 4
	list[0].Seen = p.Now.Add(-time.Minute)
	p.Source = append(list, update)
	r, e := p.Scan(t.Context(), f)
	if e != nil || r.Checked != 1 || len(r.Results) != 1 || r.Results[0].Offer.Listing.Divine != 4 || r.Results[0].Offer.EvidenceOnly {
		t.Fatal(e, r)
	}
}
