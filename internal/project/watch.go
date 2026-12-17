package project

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"pricerth/internal/character"
	"pricerth/internal/craft"
	"reflect"
	"slices"
	"strings"
	"time"

	"pricerth/internal/filelock"
	"pricerth/internal/price"
	"pricerth/internal/sources"
)

const watchFile = "watchlist.json"
const maxWatches = 48

// A craft watch freezes the inputs at the time the player opts in. A
// changed plan cannot silently switch categories or spending assumptions.
type Projection struct{ Chance, Initial, Replacement float64 }

type WatchRule struct {
	SearchKey                          string  `json:",omitempty"`
	BelowOthers                        int     `json:",omitempty"`
	DropFrom                           float64 `json:",omitempty"`
	ProjectID                          string
	Basket                             []craft.RouteMaterial
	Compare                            *Projection
	Upgrade                            bool
	League, Name, Category, ExchangeID string
	Offer                              *price.OfferRule `json:",omitempty"`
	Quantity                           int
	Target                             float64
	Above                              bool
}

type WatchPoint struct {
	Reference float64 `json:",omitempty"`
	At        time.Time
	Price     float64
	Source    string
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
	if !money(r.Target) || r.Target <= 0 || r.Quantity < 1 || r.Quantity > 1000000 {
		return errors.New("enter a positive target and a quantity from 1 to 1,000,000")
	}
	for _, v := range []string{r.League, r.Name} {
		if strings.TrimSpace(v) == "" || !libraryLabel(v) {
			return errors.New("check the league and item name")
		}
	}
	if r.Upgrade && r.Offer == nil || r.Compare != nil && len(r.Basket) == 0 || len(r.ProjectID) > 64 {
		return errors.New("invalid watch type")
	}
	if r.BelowOthers != 0 && (r.Offer == nil || r.BelowOthers < 1 || r.BelowOthers >= 100) {
		return errors.New("choose a discount between 1 and 99 percent for gear")
	}
	if r.DropFrom != 0 && (!money(r.DropFrom) || r.Above || r.DropFrom <= r.Target) {
		return errors.New("choose a target below the reference price")
	}
	if r.SearchKey != "" {
		b, err := hex.DecodeString(r.SearchKey)
		if err != nil || len(b) != 16 || r.DropFrom <= 0 || r.Offer != nil || len(r.Basket) != 0 || r.Quantity != 1 || r.Category != "" || r.ExchangeID != "" {
			return errors.New("invalid search alert")
		}
		return nil
	}
	if len(r.Basket) > 0 {
		if r.Offer != nil || r.Above || r.Category != "" || r.ExchangeID != "" || r.Quantity != 1 || len(r.Basket) > 64 {
			return errors.New("invalid material list")
		}
		if c := r.Compare; c != nil && (!(c.Chance > 0 && c.Chance <= 1) || !money(c.Initial) || !money(c.Replacement)) {
			return errors.New("invalid craft cost assumptions")
		}
		seen := map[string]bool{}
		for _, m := range r.Basket {
			if m.Name == "" || !libraryLabel(m.Name) || seen[m.Name] || m.Quantity < 1 || m.Quantity > 1000000 || !(m.Mean > 0 && m.Mean <= float64(m.Quantity)+1e-6) {
				return errors.New("invalid planned material")
			}
			seen[m.Name] = true
		}
	} else if m := r.Offer; m != nil {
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

func (r WatchRule) UsesExchange() bool { return r.Offer == nil && r.SearchKey == "" }

func (r WatchRule) matchesPoint(p WatchPoint) bool {
	return r.Hit(p.Price) && (r.BelowOthers == 0 || p.Reference > 0 && p.Price <= p.Reference*float64(100-r.BelowOthers)/100)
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
	if w.Paused || !at.After(w.Checked) {
		return false
	}
	w.Checked, w.Problem = at, problem
	if problem != "" || p.At.IsZero() || !money(p.Price) || p.Price == 0 || len(w.Recent) > 0 && !p.At.After(w.Recent[0].At) {
		return true
	}
	if w.BelowOthers > 0 && (p.Reference <= 0 || !money(p.Reference)) {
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
			if !w.Origin.valid() || w.ID == 0 || w.ID > l.Sequence || seen[w.ID] || w.validate() != nil || len(w.Recent) > 12 {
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
	var profile *character.Profile
	for _, w := range l.Rules {
		if w.Paused || w.League != league || w.UsesExchange() {
			continue
		}
		if w.SearchKey != "" {
			if t, ok := result.SearchObservation(w.SearchKey); ok && result.League == league && !t.At.After(now) && now.Sub(t.At) < price.ResultTTL {
				updates = append(updates, WatchUpdate{ID: w.ID, At: now, Point: WatchPoint{Price: t.Divine, Source: "Search median", At: t.At.UTC()}})
			}
			continue
		}
		var eligible func(*price.ItemSummary) bool
		if w.Upgrade {
			if profile == nil {
				saved, err := s.LoadProfile(league)
				if err != nil {
					return l, err
				}
				profile = &saved
			}
			eligible = func(item *price.ItemSummary) bool {
				var slots []string
				for _, slot := range character.Slots(w.Offer.Class) {
					if _, ok := profile.Items[slot]; ok {
						slots = append(slots, slot)
					}
				}
				options := []character.Option{{Slots: slots, Gear: SummaryGear(item)}}
				gains, _ := profile.Upgrades(context.Background(), options, 0)
				return len(gains) > 0
			}
		}
		p := WatchPoint{At: now, Source: "Trade check"}
		if result != nil && result.League == league && (result.EstimatedAt.IsZero() || !result.EstimatedAt.After(now) && now.Sub(result.EstimatedAt) < price.ResultTTL) {
			if !result.EstimatedAt.IsZero() {
				p.At = result.EstimatedAt.UTC()
			}
			if w.BelowOthers > 0 {
				p.Price, p.Reference = w.Offer.Deal(result, eligible)
				p.Source = "Compared sellers"
			} else {
				p.Price = w.Offer.LowestEligible(result, eligible)
			}
		}
		if w.BelowOthers == 0 && w.Offer.Matches(class, manual) && (eligible == nil || eligible(manual)) && ask > 0 && (p.Price == 0 || ask < p.Price) {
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

// SummaryGear uses only visible equipment contributions for manual goals.
func SummaryGear(item *price.ItemSummary) character.Gear {
	props := map[string]float64{}
	for _, p := range item.Props {
		props[p.Name] = p.Value
	}
	var lines []string
	for _, m := range item.Mods {
		lines = append(lines, m.Text)
	}
	return character.ReadGear(item.BaseType, lines, props)
}

// Drain one batch per desktop notification. The unread alert stays visible
// until acknowledged even when the OS suppresses a notification.
func (s Store) TakeAlerts() ([]Watch, error) {
	var batch []Watch
	_, err := s.watches(func(l *Watchlist) (bool, error) {
		changed := false
		for i := range l.Rules {
			w := &l.Rules[i]
			if w.Pending && !w.SnoozedUntil.After(time.Now()) {
				if !l.Quiet && w.Unread && !w.Paused && l.Hours.allows(*w, time.Now()) && l.Hours.allows(*w, w.Alert.At.Local()) {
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
