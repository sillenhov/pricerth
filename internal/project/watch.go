package project

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"pricerth/internal/filelock"
	"pricerth/internal/price"
	"pricerth/internal/sources"
)

const watchFile = "price-alerts.json"
const maxWatches = 48

type WatchRule struct {
	Profit                             bool    `json:",omitempty"`
	SearchKey                          string  `json:",omitempty"`
	DropFrom                           float64 `json:",omitempty"`
	League, Name, Category, ExchangeID string
	Offer                              *price.OfferRule `json:",omitempty"`
	Quantity                           int
	Target                             float64
	Above                              bool
}

type WatchPoint struct {
	Key     string    `json:",omitempty"`
	Expires time.Time `json:",omitzero"`
	At      time.Time
	Price   float64
	Source  string
}

type Watch struct {
	SnoozedUntil time.Time    `json:",omitzero"`
	Origin       *WatchOrigin `json:",omitempty"`
	WatchRule
	ID              uint64
	Paused          bool
	Checked         time.Time
	Problem         string
	Recent          []WatchPoint
	Alert           WatchPoint
	Unread, Pending bool
}

type Watchlist struct {
	Hours    AlertHours
	Version  int
	Sequence uint64
	Rules    []Watch
	Quiet    bool
}

func (r WatchRule) validate() error {
	if !money(r.Target) || (!r.Profit && r.Target <= 0) || r.Quantity < 1 || r.Quantity > 1000000 {
		return errors.New("enter a positive target and a quantity from 1 to 1,000,000")
	}
	for _, v := range []string{r.League, r.Name} {
		if strings.TrimSpace(v) == "" || !libraryLabel(v) {
			return errors.New("check the league and item name")
		}
	}
	if r.Profit {
		if r.Offer != nil || r.SearchKey != "" || r.Target != 0 || !r.Above || r.Quantity != 1 || r.DropFrom != 0 || r.ExchangeID != "" || r.Category != "" || r.Name != "Profit Maker" {
			return errors.New("invalid shortlist watch")
		}
		return nil
	}
	if r.DropFrom != 0 && (!money(r.DropFrom) || r.Above || r.DropFrom <= r.Target) {
		return errors.New("choose a target below the reference price")
	}
	if r.SearchKey != "" {
		b, err := hex.DecodeString(r.SearchKey)
		if err != nil || len(b) != 16 || r.DropFrom <= 0 || r.Offer != nil || r.Quantity != 1 || r.Category != "" || r.ExchangeID != "" {
			return errors.New("invalid search alert")
		}
		return nil
	}
	if m := r.Offer; m != nil {
		if r.ExchangeID != "" || r.Category != "" || m.Base != r.Name || !libraryLabel(m.Class) || !libraryLabel(m.Rarity) || m.Class == "" || m.Rarity == "" || r.Above || r.Quantity != 1 || len(m.Required) > 64 {
			return errors.New("invalid gear watch")
		}
		for _, x := range m.Required {
			if x.ID == "" || !libraryLabel(x.Label) || !libraryLabel(x.ID) {
				return errors.New("invalid gear requirement")
			}
		}
	} else if !slices.Contains(sources.NinjaExchangeTypes, r.Category) || r.ExchangeID == "" || !libraryLabel(r.ExchangeID) {
		return errors.New("select an exchange item")
	}
	return nil
}

func (r WatchRule) UsesExchange() bool { return !r.Profit && r.Offer == nil && r.SearchKey == "" }

func (r WatchRule) matchesPoint(p WatchPoint) bool {
	return r.Hit(p.Price)
}

// WithDrop returns a new independent rule. The existing watch and its
// crossing state stay intact when a user adds another budget threshold.
func (w Watch) WithDrop(percent int) (WatchRule, error) {
	if percent < 1 || percent > 99 || len(w.Recent) == 0 || w.Problem != "" {
		return WatchRule{}, errors.New("a current quote and a 1–99% drop are required")
	}
	r := w.WatchRule
	r.Above = false
	r.DropFrom = w.Recent[0].Price
	r.Target = r.DropFrom * float64(100-percent) / 100
	return r, r.validate()
}

func (r WatchRule) Hit(value float64) bool {
	return value > 0 && (r.Above && value >= r.Target || !r.Above && value <= r.Target)
}

// Only a new crossing or a first qualifying sample raises an alert. Missing
// quotes, network failures and stale data do not reset the last good sample.
func (w *Watch) observe(p WatchPoint, at time.Time, problem string) bool {
	if w.Profit || w.Paused || !at.After(w.Checked) {
		return false
	}
	w.Checked, w.Problem = at, problem
	if problem != "" || p.At.IsZero() || !money(p.Price) || p.Price == 0 || len(w.Recent) > 0 && !p.At.After(w.Recent[0].At) {
		return true
	}
	if w.matchesPoint(p) && (len(w.Recent) == 0 || !w.matchesPoint(w.Recent[0])) {
		w.Alert, w.Unread, w.Pending = p, true, true
	}
	w.Recent = append([]WatchPoint{p}, w.Recent[:min(len(w.Recent), 11)]...)
	return true
}

func (s Store) Watches() (Watchlist, error) { return s.watches(nil) }
func (s Store) watches(edit func(*Watchlist) (bool, error)) (Watchlist, error) {
	var empty Watchlist
	if s.Dir == "" {
		return empty, errors.New("no project directory configured")
	}
	path := filepath.Join(s.Dir, watchFile)
	if edit == nil {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return Watchlist{Version: 1}, nil
		}
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return empty, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	if err = filelock.Exclusive(f); err != nil {
		return empty, err
	}
	defer filelock.Unlock(f)
	l := Watchlist{Version: 1}
	src, err := os.Open(path)
	if err == nil {
		const maxBytes = 2 << 20
		data, e := io.ReadAll(io.LimitReader(src, maxBytes+1))
		src.Close()
		if e != nil {
			return empty, e
		}
		l = Watchlist{}
		if len(data) > maxBytes || !strictJSON(data, &l) || l.Version != 1 || !l.Hours.valid() || len(l.Rules) > maxWatches {
			return empty, errors.New("cannot read the saved watchlist")
		}
		seen := map[uint64]bool{}
		for _, w := range l.Rules {
			if !w.Origin.valid() || w.ID == 0 || w.ID > l.Sequence || seen[w.ID] || w.validate() != nil || (len(w.Recent) > 12 && !w.Profit || len(w.Recent) > 128) {
				return empty, errors.New("invalid saved watch")
			}
			seen[w.ID] = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return empty, err
	}
	if edit != nil {
		changed, e := edit(&l)
		if e != nil {
			return empty, e
		}
		if changed {
			if e = saveLocal(path, l); e != nil {
				return empty, e
			}
		}
	}
	return l, nil
}

func (s Store) AddWatch(r WatchRule) (Watchlist, error) {
	return s.AddWatchFor(r, nil)
}
func (s Store) AddWatchFor(r WatchRule, origin *WatchOrigin) (Watchlist, error) {
	if !origin.valid() {
		return Watchlist{}, errors.New("invalid saved watch filters")
	}
	return s.watches(func(l *Watchlist) (bool, error) {
		if err := r.validate(); err != nil {
			return false, err
		}
		if len(l.Rules) >= maxWatches || l.Sequence == ^uint64(0) {
			return false, fmt.Errorf("up to %d watches can be saved", maxWatches)
		}
		for _, w := range l.Rules {
			if reflect.DeepEqual(r, w.WatchRule) {
				return false, errors.New("this watch already exists")
			}
		}
		l.Sequence++
		l.Rules = append(l.Rules, Watch{ID: l.Sequence, WatchRule: r, Origin: origin})
		return true, nil
	})
}

type WatchAction string

const (
	PauseWatch   WatchAction = "Pause"
	ResumeWatch  WatchAction = "Resume"
	ReadWatch    WatchAction = "Mark read"
	DeleteWatch  WatchAction = "Remove"
	QuietWatches WatchAction = "Mute notifications"
	LoudWatches  WatchAction = "Enable notifications"
)

func (s Store) ChangeWatch(w Watch, action WatchAction) (Watchlist, error) {
	return s.watches(func(l *Watchlist) (bool, error) {
		if action == QuietWatches || action == LoudWatches {
			l.Quiet = action == QuietWatches
			for i := range l.Rules {
				l.Rules[i].Pending = false
			}
			return true, nil
		}
		for i := range l.Rules {
			x := &l.Rules[i]
			if x.ID != w.ID {
				continue
			}
			switch action {
			case PauseWatch, ResumeWatch:
				x.Paused = action == PauseWatch
				x.Pending = false
				x.Checked = time.Now().UTC()
				if !x.Paused {
					x.Checked = time.Time{}
				}
			case ReadWatch:
				if !x.Alert.At.Equal(w.Alert.At) {
					return false, errors.New("a newer alert has arrived. Reload the watchlist")
				}
				x.Unread, x.Pending = false, false
				x.SnoozedUntil = time.Time{}
			case DeleteWatch:
				l.Rules = slices.Delete(l.Rules, i, i+1)
			default:
				return false, errors.New("unknown watch action")
			}
			return true, nil
		}
		return false, errors.New("this watch was removed")
	})
}

// Exchange observations are merged by stable ID after the network request.
// A removed or paused rule cannot be resurrected by a late response.
type WatchUpdate struct {
	ID      uint64
	At      time.Time
	Point   WatchPoint
	Problem string
}

func (s Store) UpdateWatches(updates []WatchUpdate) (Watchlist, error) {
	return s.watches(func(l *Watchlist) (bool, error) {
		changed := false
		for i := range l.Rules {
			w := &l.Rules[i]
			for _, u := range updates {
				if w.ID == u.ID && w.observe(u.Point, u.At, u.Problem) {
					changed = true
				}
			}
			if l.Quiet {
				w.Pending = false
			}
		}
		return changed, nil
	})
}

func (s Store) WatchOffers(league string, result *price.Result, class string, manual *price.ItemSummary, ask float64) (Watchlist, error) {
	l, err := s.Watches()
	if err != nil || len(l.Rules) == 0 {
		return l, err
	}
	now := time.Now().UTC()
	var updates []WatchUpdate
	for _, w := range l.Rules {
		if w.Paused || w.League != league || w.Profit || w.UsesExchange() {
			continue
		}
		if w.SearchKey != "" {
			if t, ok := result.SearchObservation(w.SearchKey); ok && result.League == league && !t.At.After(now) && now.Sub(t.At) < price.ResultTTL {
				updates = append(updates, WatchUpdate{ID: w.ID, At: now, Point: WatchPoint{Price: t.Divine, Source: "Search median", At: t.At.UTC()}})
			}
			continue
		}
		p := WatchPoint{At: now, Source: "Trade check"}
		if result != nil && result.League == league && (result.EstimatedAt.IsZero() || !result.EstimatedAt.After(now) && now.Sub(result.EstimatedAt) < price.ResultTTL) {
			if !result.EstimatedAt.IsZero() {
				p.At = result.EstimatedAt.UTC()
			}
			p.Price = w.Offer.Lowest(result)
		}
		if w.Offer.Matches(class, manual) && ask > 0 && (p.Price == 0 || ask < p.Price) {
			p.Price, p.Source, p.At = ask, "Import", now
		}
		if p.Price > 0 {
			updates = append(updates, WatchUpdate{ID: w.ID, At: now, Point: p})
		}
	}
	if len(updates) == 0 {
		return l, nil
	}
	return s.UpdateWatches(updates)
}

// WatchProfits records one alert for a ranked batch, remembering only a
// fingerprint and the best recent margin per offer across overlapping pages.
func (s Store) WatchProfits(league string, points []WatchPoint) (Watchlist, error) {
	return s.watches(func(l *Watchlist) (bool, error) {
		now := time.Now().UTC()
		for i := range l.Rules {
			w := &l.Rules[i]
			if !w.Profit || w.Paused || w.League != league {
				continue
			}
			changed := false
			for _, p := range points {
				key, e := hex.DecodeString(p.Key)
				if e != nil || len(key) != 16 || !libraryLabel(p.Source) || p.At.IsZero() || p.At.After(now) || !now.Before(p.Expires) || p.Expires.After(p.At.Add(price.ResultTTL)) || !money(p.Price) || p.Price <= 0 {
					continue
				}
				j := slices.IndexFunc(w.Recent, func(x WatchPoint) bool { return x.Key == p.Key })
				if j >= 0 {
					old := w.Recent[j]
					if p.At.Before(old.At) || p.Price <= old.Price*1.05+1e-9 {
						continue
					}
					w.Recent = slices.Delete(w.Recent, j, j+1)
				}
				if !changed {
					w.Alert, w.Unread, w.Pending = p, true, !l.Quiet
					w.Checked = now
				}
				w.Recent = append([]WatchPoint{p}, w.Recent[:min(len(w.Recent), 127)]...)
				changed = true
			}
			return changed, nil
		}
		return false, nil
	})
}

func (s Store) TakeAlerts() ([]Watch, error) {
	var batch []Watch
	_, err := s.watches(func(l *Watchlist) (bool, error) {
		changed := false
		for i := range l.Rules {
			w := &l.Rules[i]
			if w.Pending && !w.SnoozedUntil.After(time.Now()) {
				if !l.Quiet && w.Visible(time.Now()) && !w.Paused && l.Hours.allows(*w, time.Now()) && l.Hours.allows(*w, w.Alert.At.Local()) {
					batch = append(batch, *w)
				}
				w.Pending, changed = false, true
			}
		}
		return changed, nil
	})
	if err != nil {
		return nil, err
	}
	return batch, nil
}
