package profit

import (
	"pricerth/internal/price"
	"strings"
	"testing"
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
		options := ResearchFinishes(o, f)
		full := false
		for _, v := range options {
			if strings.Count(v.Label, "Perfect Iron Rune") == 2 && v.Item.Quality == 20 && v.Item.RuneSockets == 2 {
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
