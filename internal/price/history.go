package price

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"pricerth/internal/filelock"
	"slices"
	"time"
)

const (
	historyFile     = "history-v1.json"
	retention       = 30 * 24 * time.Hour
	historyInterval = time.Hour
	historyLimit    = 4096
)

type HistoryPoint struct {
	At     time.Time
	Divine float64
}

// PriceHistory summarizes prior checks, excluding the current observation.
// Amounts are per item in divines regardless of the displayed currency.
type PriceHistory struct {
	Recent   []HistoryPoint `json:"-"`
	Count    int            `json:"previousChecks"`
	At       time.Time      `json:"previousAt"`
	Previous float64        `json:"previousDivine"`
	Min      float64        `json:"minDivine"`
	Max      float64        `json:"maxDivine"`
}

type observation struct {
	Key    string  `json:"key"`
	Time   int64   `json:"time"`
	Divine float64 `json:"divine"`
}

func historyKey(res *Result) string {
	item := *res.Item
	item.Raw, item.Note, item.StackSize, item.MaxStackSize = "", nil, 0, 0
	return cacheKey("history-v1", res.League, item)
}

func validPrice(x float64) bool { return x > 0 && !math.IsInf(x, 0) }

func recordHistory(res *Result, dir string, now time.Time) error {
	if res.Item == nil || res.League == "" || res.BoundKind != BoundNone || len(res.Cautions) > 0 || res.Confidence == ConfidenceNone {
		return nil
	}
	switch res.Basis {
	case BasisSimilar, BasisAsks, BasisMarket:
	default:
		return nil
	}
	d, ok := res.Rates.ToDivine(res.Headline)
	if !ok || !validPrice(d) {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, historyFile)
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = filelock.Exclusive(lock); err != nil {
		return err
	}
	defer filelock.Unlock(lock)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var old []observation
	if len(data) > 0 {
		if err = json.Unmarshal(data, &old); err != nil {
			return err
		}
	}
	key := historyKey(res)
	cutoff := now.Add(-retention).Unix()
	last := now.Add(-historyInterval).Unix()
	list := slices.DeleteFunc(old, func(o observation) bool {
		return o.Time < cutoff || !validPrice(o.Divine)
	})
	add := true
	h := PriceHistory{}
	for _, o := range list {
		if o.Key != key {
			continue
		}
		if o.Time > last {
			add = false
			continue
		}
		if h.Count == 0 {
			h.Min = o.Divine
		}
		h.Count++
		h.Recent = append(h.Recent, HistoryPoint{time.Unix(o.Time, 0).UTC(), o.Divine})
		h.Min, h.Max = min(h.Min, o.Divine), max(h.Max, o.Divine)
		if h.Count == 1 || h.At.Unix() < o.Time {
			h.At, h.Previous = time.Unix(o.Time, 0).UTC(), o.Divine
		}
	}
	if h.Count > 0 {
		slices.SortFunc(h.Recent, func(a, b HistoryPoint) int { return b.At.Compare(a.At) })
		h.Recent = h.Recent[:min(len(h.Recent), 6)]
		res.History = &h
	}
	if add {
		list = append(list, observation{key, now.Unix(), d})
	}
	if len(list) > historyLimit {
		list = list[len(list)-historyLimit:]
	}
	if !add && len(list) == len(old) {
		return nil
	}
	data, err = json.Marshal(list)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}
