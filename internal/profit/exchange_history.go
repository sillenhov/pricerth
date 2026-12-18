package profit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"pricerth/internal/price"
)

// GGG's public currency exchange feed contains completed hours. It has no
// current order book, seller identities, or information on unfilled orders.
const exchangeHours = 6
const hourlyEndpoint = "https://web.poecdn.com/api/currency-exchange/poe2/"

type exchangeVolume struct{ items, paid int64 }

func (v exchangeVolume) quote(n int) float64 {
	return float64(v.paid) * float64(n) / float64(v.items)
}

type currencyTrades struct{ exalted, chaos, jewellers exchangeVolume }
type exchangeHour map[string]currencyTrades

// Keep just the relevant pairs for one league in the running process.
type exchangeHistory struct {
	mu     sync.Mutex
	league string
	hours  map[int64]exchangeHour
	retry  time.Time
}

var recentExchange exchangeHistory
var errExchangePending = errors.New("exchange digest not published yet")

func (cache *exchangeHistory) check(ctx context.Context, client *http.Client, contact, league string, now time.Time, rates price.Rates, limits exchangeLimits) MarketReview {
	if limits.filters.HighOnly || limits.filters.MinChance > 0 {
		return MarketReview{Problem: "Market leads require unrestricted confidence and break-even odds."}
	}
	if !valid(rates.ExaltedPerDivine) || !valid(rates.ChaosPerDivine) {
		return MarketReview{Problem: "Exchange leads need current exalted and chaos rates."}
	}
	end := now.UTC().Truncate(time.Hour)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.league != league || cache.hours == nil {
		cache.league = league
		cache.hours = make(map[int64]exchangeHour)
	}
	first := end.Add(-exchangeHours * time.Hour)
	for hour := range cache.hours {
		if hour < first.Unix() || hour >= end.Unix() {
			delete(cache.hours, hour)
		}
	}
	var hours []exchangeHour
	for t := end.Add(-time.Hour); !t.Before(first); t = t.Add(-time.Hour) {
		h := cache.hours[t.Unix()]
		if h == nil {
			missing := MarketReview{Problem: "Exchange history incomplete. Check again later."}
			if now.Before(cache.retry) || ctx.Err() != nil {
				return missing
			}
			data, err := cache.read(ctx, client, contact, league, t)
			if err != nil {
				if errors.Is(err, errExchangePending) {
					// An unchanged cursor ends the stream until the next UTC hour.
					cache.retry = end.Add(time.Hour)
				} else if ctx.Err() == nil && !cache.retry.After(now) {
					cache.retry = now.Add(time.Minute)
				}
				return missing
			}
			cache.hours[t.Unix()] = data
			h = data
		}
		hours = append(hours, h)
	}
	return reviewExchange(hours, end, rates, limits)
}

func (cache *exchangeHistory) read(ctx context.Context, client *http.Client, contact, league string, t time.Time) (exchangeHour, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hourlyEndpoint+strconv.FormatInt(t.Unix(), 10), nil)
	if err != nil {
		return nil, err
	}
	if contact == "" {
		contact = "https://github.com/sillenhov/pricerth"
	}
	req.Header.Set("User-Agent", "OAuth pricerth/2.0 (contact: "+contact+")")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		now := time.Now()
		retry := resp.Header.Get("Retry-After")
		if secs, e := strconv.ParseUint(retry, 10, 32); e == nil && secs > 0 {
			cache.retry = now.Add(time.Duration(secs) * time.Second)
		} else if at, e := http.ParseTime(retry); e == nil {
			cache.retry = at
		} else if resp.StatusCode == http.StatusTooManyRequests {
			cache.retry = now.Add(time.Hour)
		}
		return nil, fmt.Errorf("exchange history HTTP %d", resp.StatusCode)
	}
	return decodeExchangeHour(io.LimitReader(resp.Body, 16<<20), league, t)
}

func decodeExchangeHour(r io.Reader, league string, t time.Time) (exchangeHour, error) {
	var data struct {
		Next    int64 `json:"next_change_id"`
		Markets []struct {
			League string
			Pair   []string         `json:"market_pair"`
			Volume map[string]int64 `json:"volume_traded"`
		}
	}
	if err := json.NewDecoder(r).Decode(&data); err != nil {
		return nil, err
	}
	if data.Next == t.Unix() {
		return nil, errExchangePending
	}
	if data.Next != t.Add(time.Hour).Unix() {
		return nil, errors.New("incomplete exchange hour")
	}
	wanted := map[string]bool{chaosID: true, jewellerID: true, verisiumID: true, medvedID: true}
	for _, r := range exchangeRoutes {
		wanted[r.input.id], wanted[r.output.id] = true, true
	}
	for _, route := range jewellerRoutes {
		wanted[route.output.id] = true
	}
	priority := map[string]int{exaltedID: 3, chaosID: 2, jewellerID: 1}
	h := exchangeHour{}
	for _, market := range data.Markets {
		if market.League != league || len(market.Pair) != 2 {
			continue
		}
		a, b := market.Pair[0], market.Pair[1]
		// Prefer quotes in exalts, then chaos. The third market is the
		// quantity of scraps or regals bought with Greater Jeweller's Orbs.
		if priority[a] > priority[b] {
			a, b = b, a
		}
		if !wanted[a] || a == b {
			continue
		}
		v := exchangeVolume{market.Volume[a], market.Volume[b]}
		if v.items <= 0 || v.paid <= 0 {
			continue
		}
		quotes := h[a]
		var dst *exchangeVolume
		switch b {
		case exaltedID:
			dst = &quotes.exalted
		case chaosID:
			dst = &quotes.chaos
		case jewellerID:
			dst = &quotes.jewellers
		default:
			continue
		}
		if dst.items != 0 {
			return nil, errors.New("duplicate exchange pair")
		}
		*dst = v
		h[a] = quotes
	}
	return h, nil
}
