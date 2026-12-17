package price

import (
	"testing"
	"time"
)

func TestPeerEvidenceExcludesOwnAndDuplicate(t *testing.T) {
	r, ls := bramblePool(t)
	res := Result{Item: r.item, Mine: r.mine, Basis: BasisSimilar, EstimatedAt: poolNow}
	for i, l := range ls {
		c := compareIn(r.item.Class, r.mine, l.Item)
		l.Cmp = &c
		l.Seller = string(rune('a' + i))
		l.Indexed = poolNow.Add(-13 * time.Hour)
		l.Sets = i == len(ls)-2
		res.Compared = append(res.Compared, l)
	}
	own := res.Compared[len(ls)-1]
	res.OwnListing = &own
	res.Compared = append(res.Compared, Listing{Divine: 5, Status: ListingDuplicate})
	e := res.Evidence()
	if !e.Hybrid || e.Excluded < 2 || e.Independent > len(ls)-1 || e.Anchor == nil || e.Old != e.Independent || e.BothDefences == 0 || e.SameBase == 0 {
		t.Fatal("unexpected overlap", e)
	}
	for _, l := range e.CloseAsks {
		if l.Item == own.Item {
			t.Fatal("own listing")
		}
	}
	for i, l := range res.Compared {
		if l.Sets != (i == len(ls)-2) || l.Stuck {
			t.Fatal("sensitivity check mutated source")
		}
	}
}
func TestEvidenceAnchorSellerSensitivity(t *testing.T) {
	r, _ := bramblePool(t)
	res := Result{Item: r.item, Mine: r.mine, Basis: BasisSimilar, EstimatedAt: poolNow}
	for i, s := range []string{"a", "A", "b", "c", "d"} {
		l := Listing{Item: r.mine, Seller: s, Divine: float64(i + 1), Sets: i == 0}
		c := compareIn(r.item.Class, r.mine, r.mine)
		l.Cmp = &c
		res.Compared = append(res.Compared, l)
	}
	e := res.Evidence()
	if e.Without < 3 || e.Independent != 4 || e.Close != 5 || e.TypicalLow < 1 || e.TypicalHigh > 5 {
		t.Fatal(e)
	}
}
