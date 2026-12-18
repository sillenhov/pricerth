package profit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func TestProfitProbeEmptyCache(t *testing.T) {
	var ids []string
	for i := range 43 {
		ids = append(ids, fmt.Sprint(i))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req trade.SearchRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			g := req.Query.Filters
			if g[trade.GroupType].Filters["category"].Option != "armour.helmet" || *g[trade.GroupType].Filters["quality"].Max != 0 || *g[trade.GroupTrade].Filters["price"].Min != 10 || *g[trade.GroupTrade].Filters["price"].Max != 20 {
				t.Error(g)
			}
			json.NewEncoder(w).Encode(trade.SearchResponse{ID: "test", Total: 200, Result: ids})
			return
		}
		var replies []trade.FetchResult
		for _, id := range strings.Split(strings.TrimPrefix(r.URL.Path, "/api/trade2/fetch/"), ",") {
			v := trade.FetchResult{ID: id, Item: trade.ItemDetails{BaseType: "Ancestral Tiara", ItemLevel: 80, Rarity: "Rare"}}
			v.Listing.Account.Name = "seller " + id
			v.Listing.Price = &trade.Price{Amount: 15, Currency: "divine"}
			if id == "13" {
				v.Item.ItemLevel = 20
			}
			replies = append(replies, v)
		}
		json.NewEncoder(w).Encode(map[string]any{"result": replies})
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", nil)
	client.BaseURL = srv.URL
	f := Default()
	f.Class = "Helmets"
	f.Budget = 30
	f.NoQuality = true
	f.Level = 50
	l := Local{League: "Test", Request: &Probe{Criteria: f.Criteria, Band: 2}}
	l.fetch(t.Context(), liveMarket{client, price.Deps{}}, f)
	l.Now = time.Now()
	finder := Finder{Source: l, League: l.League, Now: l.Now}
	r, e := finder.Scan(t.Context(), f)
	if e != nil || len(l.Market) != 43 || r.Checked != 42 || r.Filtered != 1 || r.Coverage.Total != 200 || !r.Coverage.Incomplete() || r.Coverage.Problem != "" {
		t.Fatal(e, r.Checked, r.Filtered, r.Coverage)
	}
	if l.Market[0].Listing.Seller == "seller 0" {
		t.Fatal("raw seller")
	}
}
func TestProfitProbeLimits(t *testing.T) {
	for _, code := range []int{403, 429, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "15"); w.WriteHeader(code) }))
		client := trade.NewClient(srv.Client(), "test", "", nil)
		client.BaseURL = srv.URL
		m := liveMarket{client, price.Deps{}}
		list, c := m.search(context.Background(), "League", price.Rates{}, Default(), Probe{Criteria: Default().Criteria})
		srv.Close()
		if len(list) > 0 || c.Problem == "" || !c.Incomplete() {
			t.Fatal(code, c)
		}
	}
}
