package project

import (
	"errors"
	"math"
	"slices"
	"time"

	"pricerth/internal/itemstats"
	"pricerth/internal/price"
)

type UpgradeStep struct {
	Slot, Name  string
	Gear        itemstats.Gear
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

func (s UpgradeStep) Watch(league string) WatchRule {
	if s.Offer == nil || s.Craft || s.Cost <= 0 {
		return WatchRule{}
	}
	return WatchRule{League: league, Name: s.Offer.Base, Offer: s.Offer, Target: s.Cost, Quantity: 1}
}
func (m Roadmap) validate() error {
	if m.League == "" || !libraryLabel(m.League) || m.At.IsZero() || !money(m.Budget) || len(m.Steps) < 1 || len(m.Steps) > 4 {
		return errors.New("check the roadmap league, budget and steps")
	}
	seen := map[string]bool{}
	for _, s := range m.Steps {
		if !itemstats.ValidSlot(s.Slot) || seen[s.Slot] || !money(s.Cost) || s.Name == "" || !libraryLabel(s.Name) || !libraryLabel(s.Gear.Name) || s.Gear.Stats == nil {
			return errors.New("invalid or duplicate upgrade slot")
		}
		seen[s.Slot] = true
		for k, n := range s.Gear.Stats {
			if !slices.Contains(itemstats.Stats, k) || math.IsNaN(n) || math.IsInf(n, 0) {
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
