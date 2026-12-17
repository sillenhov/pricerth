package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"time"

	"pricerth/internal/character"
	"pricerth/internal/price"
)

type UpgradeStep struct {
	Slot, Name  string
	Gear        character.Gear
	Cost        float64
	Craft, Done bool
	Offer       *price.OfferRule `json:",omitempty"`
}
type Roadmap struct {
	Together bool
	League   string
	At       time.Time
	Profile  [32]byte
	Budget   float64
	Steps    []UpgradeStep
}

func ProfileKey(p character.Profile) [32]byte { b, _ := json.Marshal(p); return sha256.Sum256(b) }
func (s UpgradeStep) Watch(league string) WatchRule {
	if s.Offer == nil || s.Craft || s.Cost <= 0 {
		return WatchRule{}
	}
	return WatchRule{League: league, Name: s.Offer.Base, Offer: s.Offer, Target: s.Cost, Quantity: 1}
}
func (s UpgradeStep) Quote(league string, l Watchlist) (WatchPoint, bool) {
	if s.Offer == nil {
		return WatchPoint{}, false
	}
	var p WatchPoint
	for _, w := range l.Rules {
		if w.League == league && reflect.DeepEqual(s.Offer, w.Offer) && !w.Paused && w.Problem == "" && w.BelowOthers == 0 && len(w.Recent) > 0 {
			last := w.Recent[len(w.Recent)-1]
			if last.At.After(p.At) && last.Price > 0 {
				p = last
			}
		}
	}
	return p, !p.At.IsZero()
}
func (m Roadmap) validate() error {
	if m.League == "" || !libraryLabel(m.League) || m.At.IsZero() || !money(m.Budget) || len(m.Steps) < 1 || len(m.Steps) > character.MaxReplacements {
		return errors.New("check the roadmap league, budget and steps")
	}
	seen := map[string]bool{}
	for _, s := range m.Steps {
		if !character.ValidSlot(s.Slot) || seen[s.Slot] || !money(s.Cost) || s.Name == "" || !libraryLabel(s.Name) || !libraryLabel(s.Gear.Name) || s.Gear.Stats == nil {
			return errors.New("invalid or duplicate upgrade slot")
		}
		seen[s.Slot] = true
		for k, n := range s.Gear.Stats {
			if !slices.Contains(character.Stats, k) || math.IsNaN(n) || math.IsInf(n, 0) {
				return errors.New("invalid equipment contribution")
			}
		}
		if s.Offer != nil {
			if err := s.Watch(m.League).validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l Library) Road(league string) (Roadmap, bool) {
	for _, m := range l.Roadmaps {
		if m.League == league {
			m.Steps = slices.Clone(m.Steps)
			return m, true
		}
	}
	return Roadmap{}, false
}
func (l Library) WithoutRoad(league string) Library {
	l.Roadmaps = slices.DeleteFunc(slices.Clone(l.Roadmaps), func(m Roadmap) bool { return m.League == league })
	return l
}
func (l Library) SaveRoad(m Roadmap) (Library, error) {
	if err := m.validate(); err != nil {
		return l, err
	}
	l = l.WithoutRoad(m.League)
	m.Steps = slices.Clone(m.Steps)
	l.Roadmaps = append(l.Roadmaps, m)
	return l, nil
}

type UpgradeProgress struct {
	Before, After    character.Profile
	Spent, Remaining float64
	Changed          bool
	Dropped          []string
}

// A completed step consumes budget. Its actual stats come from the current
// profile so a later swap cannot silently re-equip an old hypothetical roll.
func (m Roadmap) Progress(p character.Profile) UpgradeProgress {
	v := UpgradeProgress{Before: p, After: p, Changed: ProfileKey(p) != m.Profile}
	for _, s := range m.Steps {
		if s.Done {
			v.Spent += s.Cost
			continue
		}
		v.After = v.After.Swap(s.Slot, s.Gear)
		v.Remaining += s.Cost
	}
	old, next := p.Totals(), v.After.Totals()
	for _, k := range character.Stats {
		if n := p.Goals[k]; n > 0 && old[k] >= n && next[k] < n {
			v.Dropped = append(v.Dropped, k)
		}
	}
	return v
}
