package ui

import (
	"slices"
	"testing"

	"pricerth/internal/price"
)

func TestAskTable(t *testing.T) {
	r := similarResult()
	dup := cl(1, price.StandingBetter)
	dup.Status = price.ListingDuplicate
	inc := cl(2, price.StandingWorse)
	inc.Status = price.ListingIncomparable
	r.Compared = append(r.Compared, dup, inc, cl(.1, price.StandingNone))
	vm := final(r)
	a := vm.answer()
	want := []askRow{{"Similar strength", 1, "8 div"}, {"Stronger", 2, "7–10 div"}, {"Weaker", 9, "0.65–25 div"}}
	if a.Asks.Heading != "Compared with yours" || !slices.Equal(a.Asks.Rows, want) || a.Meaning != "" {
		t.Errorf("summary %+v", a)
	}
	if !vm.setUnit(price.UnitExalted) {
		t.Fatal("setUnit")
	}
	want[0].Prices = "1,570 ex"
	want[1].Prices = "1,370–1,960 ex"
	want[2].Prices = "127–4,900 ex"
	if got := vm.answer().Asks.Rows; !slices.Equal(got, want) {
		t.Errorf("ex: got %v, want %v", got, want)
	}
}

func TestAskTableGroups(t *testing.T) {
	for _, tc := range []struct {
		standing price.Standing
		label    string
	}{
		{price.StandingSame, "Similar strength"},
		{price.StandingBetter, "Stronger"},
		{price.StandingWorse, "Weaker"},
		{price.StandingClose, "Slightly weaker"},
	} {
		r := similarResult()
		r.Compared = []price.Listing{cl(7, tc.standing), cl(7, tc.standing)}
		got := final(r).answer().Asks.Rows
		if !slices.Equal(got, []askRow{{tc.label, 2, "7 div"}}) {
			t.Errorf("wrong group for %s: %v", tc.standing, got)
		}
	}
	r := similarResult()
	r.Compared = []price.Listing{cl(1, price.StandingNone)}
	if got := final(r).answer().Asks.Rows; len(got) != 0 {
		t.Errorf("no standing: %v", got)
	}
}

func TestSimilarStrengthWithDifferentStats(t *testing.T) {
	r := similarResult()
	r.Like, r.Confidence, r.ConfidenceReason = 0, price.ConfidenceLow, "no listing close to yours"
	r.Compared = []price.Listing{
		cl(2, price.StandingClose), cl(8, price.StandingSame),
		cl(3, price.StandingWorse), cl(9, price.StandingBetter),
	}
	vm := final(r)
	a := vm.answer()
	if a.Trust.Reason != "No close stat matches" || len(a.Asks.Rows) != 4 {
		t.Fatalf("strength and stat match: %+v %+v", a.Asks.Rows, a.Trust)
	}
	lines := vm.listingLines(testNow)
	for i, row := range a.Asks.Rows {
		h := lines[2*i]
		if h.Heading != row.Label || h.Count != row.Count {
			t.Fatalf("summary %v and expanded group %v disagree", row, h)
		}
	}
}

func TestTabletAsksByRemainingUses(t *testing.T) {
	tab := func(n int, ask float64) price.Listing {
		l := cl(ask, price.StandingWorse)
		if n == 10 {
			l.Standing = price.StandingSame
		}
		l.Item = &price.ItemSummary{Uses: n}
		return l
	}
	r := similarResult()
	r.Mine = &price.ItemSummary{Uses: 10}
	r.Like = 2
	r.Compared = []price.Listing{tab(10, 1.5), tab(7, .9), tab(3, .4), tab(10, 1.7), tab(7, .8)}
	a := final(r).answer()
	want := []askRow{{"10 uses (same as yours)", 2, "1.5–1.7 div"}, {"7 uses", 2, "0.8–0.9 div"}, {"3 uses", 1, "0.4 div"}}
	if a.Meaning != "" || a.Trust.Reason != "2 close matches" || a.Asks.Heading != "Other tablets" || !slices.Equal(a.Asks.Rows, want) {
		t.Fatalf("tablet: %+v", a)
	}
	checkPanel := func() {
		t.Helper()
		vm := final(r)
		var groups []askRow
		for _, line := range vm.listingLines(testNow) {
			if line.Heading != "" && line.Heading != groupLeftOut {
				groups = append(groups, askRow{Label: line.Heading, Count: line.Count})
			}
		}
		rows := vm.answer().Asks.Rows
		for i := range rows {
			rows[i].Prices = ""
		}
		if !slices.Equal(rows, groups) {
			t.Fatalf("tablet summary %v and Listings %v disagree", rows, groups)
		}
	}
	checkPanel()
	r.Compared = append(r.Compared, tab(8, 1.2), tab(13, 2))
	dup := tab(20, 1.2)
	dup.Status = price.ListingDuplicate
	r.Compared = append(r.Compared, dup)
	checkPanel()
	if got := final(r).answer().Asks.Rows; len(got) > 3 || got[0] != want[0] || got[2] != (askRow{"3–8 uses", 4, "0.4–1.2 div"}) {
		t.Fatalf("many use counts: %v", got)
	}
	r.Compared = append(r.Compared, tab(0, 1.2))
	if got := final(r).answer().Asks; got.Heading != "Compared with yours" {
		t.Fatal("unknown uses silently dropped")
	}
}

func TestDefencesBesideActualAsk(t *testing.T) {
	r := similarResult()
	l := cl(25, price.StandingSame)
	l.Sets = true
	l.Cmp = &price.Comparison{Props: []price.PropDiff{
		{Name: "Item Level", Mine: 80, Theirs: 81},
		{Name: "Evasion Rating", Mine: 1439, Theirs: 1488},
		{Name: "Energy Shield", Mine: 451, Theirs: 447},
	}}
	r.Headline = div(20.35)
	r.Compared = []price.Listing{cl(2.59, price.StandingWorse), l}
	r.OwnListing = &price.Listing{Amount: 9, Currency: "divine", Status: price.ListingOwn, Inferred: true}
	vm := final(r)
	a := vm.answer()
	want := [][3]string{{"Defences", "Yours", "25 div ask"}, {"Evasion", "1,439", "1,488"}, {"Energy shield", "451", "447"}}
	if !slices.Equal(a.Defences, want) || a.OwnListing != "Exact copy at 9 divine. Excluded from estimate." {
		t.Fatalf("answer %+v", a)
	}
	if out, why := leftOut(*r.OwnListing, true); !out || why != "exact copy" {
		t.Errorf("wrong exclusion %v %q", out, why)
	}
	if !vm.setUnit(price.UnitExalted) || vm.answer().Defences[0][2] != "4,900 ex ask" {
		t.Error("did not convert reference")
	}
	l.Cmp.Note = price.QualityNote
	if vm.answer().Defences[0][0] != "At 20% quality" {
		t.Error("no quality label")
	}
	l.Cmp.Props = l.Cmp.Props[:2]
	if len(vm.answer().Defences) != 0 {
		t.Error("single shared rating shown as a pair")
	}
}
