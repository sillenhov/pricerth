package price

import (
	"context"
	"testing"
)

func TestIndependentOfferBenchmark(t *testing.T) {
	r, _ := bramblePool(t)
	res := Result{Item: r.item, Mine: r.mine, Basis: BasisSimilar, EstimatedAt: poolNow, OwnListing: &Listing{ID: "own", Seller: "own"}}
	for i, seller := range []string{"me", "ME", "own", "seller1", "seller2", "seller3", "seller4", "seller5"} {
		it := *r.mine
		it.Name = seller
		l := Listing{Item: &it, Seller: seller, Divine: 20, ID: seller}
		if i < 3 {
			l.Divine = 1
		}
		res.Compared = append(res.Compared, l)
	}
	b, err := res.BenchmarkOffer(context.Background(), res.Compared[0])
	if err != nil || !b.Supported || b.Near != 5 || b.Low < 19 || b.Fair < 19 {
		t.Fatal(b, err)
	}
	res.Compared = res.Compared[:5]
	b, err = res.BenchmarkOffer(context.Background(), res.Compared[0])
	if err != nil || b.Supported || b.Near != 2 || b.Fair > 0 {
		t.Fatal("weak evidence", b, err)
	}
}
