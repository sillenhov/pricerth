package profit

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
)

func bodyHistory() []exchangeHour {
	var hours []exchangeHour
	for range exchangeHours {
		hours = append(hours, exchangeHour{
			chaosID: {exalted: exchangeVolume{100, 1200}},
			currencyPath + "CurrencyLesserEssenceLife": {exalted: exchangeVolume{60, 64}},
			currencyPath + "CurrencyEssenceLife":       {chaos: exchangeVolume{10, 16}},
		})
	}
	return hours
}

func TestMarketLots(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	f := Filters{Budget: .1, MinROI: 1}
	h := bodyHistory()
	// One expensive purchase hour, another weak resale hour and a third
	// with an unfavorable exchange rate. Use the worst of all three.
	h[0][currencyPath+"CurrencyLesserEssenceLife"] = currencyTrades{exalted: exchangeVolume{60, 66}}
	h[1][currencyPath+"CurrencyEssenceLife"] = currencyTrades{chaos: exchangeVolume{10, 14}}
	h[2][chaosID] = currencyTrades{exalted: exchangeVolume{100, 900}}
	check := func(f Filters, band int) []MarketLead {
		return reviewExchange(h, time.Now(), rates, exchangeLimits{filters: f, band: band}).Leads
	}
	got := check(f, 0)
	if len(got) != 1 {
		t.Fatal(got)
	}
	v := got[0]
	if v.Inputs != 9 || v.Outputs != 3 || v.PayExalted != 10 || v.ReceiveChaos != 4 || math.Abs(v.Profit-.224) > 1e-8 || math.Abs(v.ROI-2.24) > 1e-8 || v.InputVolume != 360 || v.OutputVolume != 60 {
		t.Fatal(v)
	}
	f.MaxBuy = .07
	if got := check(f, 3); len(got) != 1 || got[0].Inputs != 6 || got[0].PayExalted != 7 || got[0].ReceiveChaos != 2 {
		t.Fatal(got)
	}
	if got := check(f, 1); len(got) != 0 {
		t.Fatal("price band", got)
	}
	for _, limit := range []Filters{{Budget: .069}, {MinProfit: .225}, {MinROI: 2.25}, {HighOnly: true}, {MinChance: .01}} {
		if got := check(limit, 0); len(got) > 0 {
			t.Fatal(limit, got)
		}
	}
	h[2][chaosID] = currencyTrades{exalted: exchangeVolume{100, 1300}}
	if got := check(f, 0); len(got) != 1 || math.Abs(got[0].Proceeds-.18) > 1e-8 {
		t.Fatal("must cap FX at the scan rate", got)
	}
	h[1][currencyPath+"CurrencyLesserEssenceLife"] = currencyTrades{exalted: exchangeVolume{60, 60}, chaos: exchangeVolume{60, 40}}
	if got := check(Filters{}, 0); len(got) > 0 {
		t.Fatal("unprocessed material worth more", got)
	}
}

func TestMarketIncompleteOrThin(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	for _, change := range []func([]exchangeHour) []exchangeHour{
		func(h []exchangeHour) []exchangeHour { return h[:5] },
		func(h []exchangeHour) []exchangeHour { delete(h[2], chaosID); return h },
		func(h []exchangeHour) []exchangeHour {
			h[1][currencyPath+"CurrencyLesserEssenceLife"] = currencyTrades{exalted: exchangeVolume{17, 18}}
			return h
		},
		func(h []exchangeHour) []exchangeHour {
			h[3][currencyPath+"CurrencyEssenceLife"] = currencyTrades{chaos: exchangeVolume{5, 9}}
			return h
		},
		func(h []exchangeHour) []exchangeHour {
			h[5][currencyPath+"CurrencyEssenceLife"] = currencyTrades{chaos: exchangeVolume{40, 10}}
			return h
		},
	} {
		if got := reviewExchange(change(bodyHistory()), time.Now(), rates, exchangeLimits{}); len(got.Leads) > 0 {
			t.Fatal(got)
		}
	}
}

type historyTransport func(*http.Request) (*http.Response, error)

func (fn historyTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestExchangeHistory(t *testing.T) {
	var cache exchangeHistory
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	start := time.Now().UTC().Truncate(time.Hour)
	var calls int
	client := &http.Client{Transport: historyTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || !strings.HasPrefix(r.URL.String(), hourlyEndpoint) || !strings.Contains(r.UserAgent(), "example.org") || r.Header.Get("Cookie") != "" {
			t.Fatal(r)
		}
		ts, e := strconv.ParseInt(strings.TrimPrefix(r.URL.String(), hourlyEndpoint), 10, 64)
		if e != nil || ts%3600 != 0 {
			t.Fatal(ts, e)
		}
		item := gemPath + "SupportGemBhatairsVengeance"
		pair := func(league, a, b string, x, y int) string {
			return fmt.Sprintf(`{"league":%q,"market_pair":[%q,%q],"volume_traded":{%q:%d,%q:%d}}`, league, a, b, a, x, b, y)
		}
		body := fmt.Sprintf(`{"next_change_id":%d,"markets":[%s]}`, ts+3600, strings.Join([]string{
			pair("League", exaltedID, chaosID, 1000, 100),
			pair("League", item, exaltedID, 10, 30),
			pair("Other", chaosID, item, 10, 12),
			pair("League", chaosID, item, 10, 10),
			pair("League", chaosID, item, 0, 0),
		}, ","))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	check := func(now time.Time, league string) MarketReview {
		return cache.check(context.Background(), client, "example.org", league, now, rates, exchangeLimits{})
	}
	for i, dt := range []time.Duration{time.Minute, 2 * time.Minute, time.Hour} {
		out := check(start.Add(dt), "League")
		if len(out.Leads) != 1 || out.Leads[0].PayExalted != 3 || out.Leads[0].ReceiveChaos != 1 || out.Checked != len(exchangeRoutes)+len(jewellerRoutes) || calls != []int{6, 6, 7}[i] || len(cache.hours) != 6 {
			t.Fatal(out, calls)
		}
	}
	if got := check(start.Add(time.Hour), "Other"); len(got.Leads) != 0 || got.Problem == "" || calls != 13 {
		t.Fatal("league isolation", got, calls)
	}
	if _, err := decodeExchangeHour(strings.NewReader(`{"next_change_id":1}`), "League", start); err == nil {
		t.Fatal("accepted wrong hour")
	}
}

func TestExchangeStopAndBackoff(t *testing.T) {
	var cache exchangeHistory
	now := time.Now()
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	n := 0
	client := &http.Client{Transport: historyTransport(func(req *http.Request) (*http.Response, error) {
		n++
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	check := func(ctx context.Context, when time.Time, f Filters) {
		v := cache.check(ctx, client, "", "League", when, rates, exchangeLimits{filters: f})
		if v.Problem == "" || len(v.Leads) > 0 {
			t.Fatal(v)
		}
	}
	check(ctx, now, Filters{})
	check(context.Background(), now, Filters{HighOnly: true})
	if n != 0 {
		t.Fatal(n)
	}
	check(context.Background(), now, Filters{})
	check(context.Background(), now.Add(119*time.Second), Filters{})
	if n != 1 {
		t.Fatal(n)
	}
	check(context.Background(), now.Add(121*time.Second), Filters{})
	if n != 2 {
		t.Fatal(n)
	}
}

func TestExchangeEndOfStreamWaitsForHour(t *testing.T) {
	var cache exchangeHistory
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	now := time.Now().UTC().Truncate(time.Hour)
	n := 0
	client := &http.Client{Transport: historyTransport(func(r *http.Request) (*http.Response, error) {
		n++
		body := fmt.Sprintf(`{"next_change_id":%s,"markets":[]}`, strings.TrimPrefix(r.URL.String(), hourlyEndpoint))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for i, wait := range []time.Duration{0, time.Hour - time.Second, time.Hour} {
		got := cache.check(context.Background(), client, "", "League", now.Add(wait), rates, exchangeLimits{})
		if got.Problem == "" || len(got.Leads) != 0 || n != []int{1, 1, 2}[i] {
			t.Fatal(n, got)
		}
	}
}

func TestExchangeOmenLot(t *testing.T) {
	var hours []exchangeHour
	for _, v := range [][4]int64{{537, 352, 164, 49}, {627, 390, 108, 33}, {788, 422, 155, 50}, {563, 355, 95, 29}, {644, 433, 109, 30}, {697, 452, 101, 40}} {
		hours = append(hours, exchangeHour{chaosID: {exalted: exchangeVolume{100, 1500}}, currencyPath + "OmenOnLowLifeRecoverCharges": {exalted: exchangeVolume{v[0], v[1]}, chaos: exchangeVolume{v[2], v[3]}}})
	}
	out := reviewExchange(hours, time.Now(), price.Rates{ExaltedPerDivine: 270, ChaosPerDivine: 18}, exchangeLimits{filters: Filters{Budget: 8.0 / 270, MinROI: 1}})
	if len(out.Leads) != 1 {
		t.Fatal(out)
	}
	v := out.Leads[0]
	if v.Inputs != 11 || v.Outputs != 11 || v.PayExalted != 8 || v.ReceiveChaos != 3 || v.Sell != "Omen of Refreshment" {
		t.Fatal(v)
	}
}

func TestThreeExchangeOrders(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	scrap := currencyPath + "CurrencyArmourQuality"
	regal := currencyPath + "CurrencyUpgradeMagicToRare"
	start := time.Unix(0, 0)
	var hours []exchangeHour
	for i := range exchangeHours {
		pair := func(a, b string, x, y int) string {
			if i%2 == 0 {
				a, b, x, y = b, a, y, x
			}
			return fmt.Sprintf(`{"league":"League","market_pair":[%q,%q],"volume_traded":{%q:%d,%q:%d}}`, a, b, a, x, b, y)
		}
		cost, middle, exit := 39, 171, 234
		switch i {
		case 1:
			cost = 41
		case 2:
			middle = 149
		case 3:
			exit = 194
		}
		body := fmt.Sprintf(`{"next_change_id":3600,"markets":[%s]}`, strings.Join([]string{
			pair(chaosID, exaltedID, 100, 1000),
			pair(jewellerID, exaltedID, 10, cost),
			pair(jewellerID, scrap, 20, middle),
			pair(scrap, exaltedID, 100, exit),
			pair(jewellerID, regal, 24, 400),
			pair(regal, exaltedID, 500, 469),
		}, ","))
		h, err := decodeExchangeHour(strings.NewReader(body), "League", start)
		if err != nil {
			t.Fatal(err)
		}
		hours = append(hours, h)
	}
	check := func(f Filters) []MarketLead {
		return reviewExchange(hours, start, rates, exchangeLimits{filters: f}).Leads
	}
	got := check(Filters{})
	if len(got) != 2 {
		t.Fatal(got)
	}
	a, b := got[0], got[1]
	if a.PayExalted != 9 || a.Inputs != 2 || a.Outputs != 14 || a.ReceiveExalted != 27 || a.ReceiveChaos != 0 || a.MiddleVolume != 120 || math.Abs(a.Profit-.153) > 1e-8 {
		t.Fatal(a)
	}
	if b.PayExalted != 13 || b.Inputs != 3 || b.Outputs != 50 || b.ReceiveExalted != 46 || b.MiddleVolume != 144 || math.Abs(b.Profit-.284) > 1e-8 {
		t.Fatal(b)
	}
	if got := check(Filters{Budget: .09}); len(got) != 1 || got[0].Inputs != 2 {
		t.Fatal(got)
	}
	for _, f := range []Filters{{Budget: .089}, {MaxBuy: .08}, {MinProfit: .285}, {MinROI: 2.2}, {HighOnly: true}, {MinChance: .01}} {
		if got := check(f); len(got) != 0 {
			t.Fatal(f, got)
		}
	}
	h := hours[0]
	delete(h, regal)
	for _, change := range []currencyTrades{
		{exalted: h[scrap].exalted},
		{exalted: h[scrap].exalted, jewellers: exchangeVolume{55, 5}},
		{exalted: exchangeVolume{40, 95}, jewellers: h[scrap].jewellers},
		{exalted: exchangeVolume{100, 140}, jewellers: h[scrap].jewellers},
	} {
		h[scrap] = change
		if got := check(Filters{}); len(got) > 0 {
			t.Fatal(change, got)
		}
	}
}
