// Package project stores local, explicitly confirmed crafting sessions.
package project

import (
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/parser"
)

const (
	Active   = "active"
	Paused   = "paused"
	Finished = "finished"
)

type Store struct{ Dir string }

type CraftSession struct {
	RecoverySteps                  int     `json:",omitempty"`
	SellAt                         float64 `json:",omitempty"`
	Recipe                         *Recipe `json:",omitempty"`
	Manual                         bool    `json:",omitempty"`
	ID, Name, League, Status, Next string
	Start, Current                 *parser.Item
	Goals                          craft.GoalSet
	History                        []Entry
	InitialEstimate                float64 `json:",omitempty"`
	Budget, NextCost               float64
	NextKnown                      bool
	Revision                       uint64
	CreatedAt, UpdatedAt           time.Time
}

type Entry struct {
	Patch          string   `json:",omitempty"`
	Finish         *float64 `json:",omitempty"`
	Action, Change string
	Cost           float64
	Known          bool
	Before         *parser.Item
	At             time.Time
}

// Spent returns the confirmed subtotal. A false second result means at
// least one entry is unpriced, so this is only a lower bound.
func (s CraftSession) Spent() (float64, bool) {
	total, known := 0.0, true
	for _, entry := range s.History {
		if !entry.Known || !money(entry.Cost) || !money(total+entry.Cost) {
			known = false
			continue
		}
		total += entry.Cost
	}
	return total, known
}

func money(v float64) bool { return v >= 0 && !math.IsInf(v, 0) }

// Keep parsed mechanics, including the numeric ranges that the crafting
// engine needs. Never save the copied text, discarded lines or sale note.
func snapshot(item *parser.Item) *parser.Item {
	if item == nil {
		return nil
	}
	x := *item
	x.Raw, x.Note, x.Dropped = "", nil, nil
	x.Properties = maps.Clone(item.Properties)
	x.Mods = slices.Clone(item.Mods)
	for i := range x.Mods {
		m := &x.Mods[i]
		m.Raw = ""
		m.Tags = slices.Clone(m.Tags)
		m.Values = slices.Clone(m.Values)
		m.Ranges = slices.Clone(m.Ranges)
		m.PrintedValues = slices.Clone(m.PrintedValues)
		m.PrintedRanges = slices.Clone(m.PrintedRanges)
	}
	return &x
}

func normalized(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), " ")) }

func base(item *parser.Item) string {
	if item.Rarity == parser.RarityMagic {
		return normalized(item.MagicBaseType())
	}
	return normalized(item.BaseType)
}

// Compatible checks identity clues available in the clipboard. Two copies
// with identical clues still need the player's explicit confirmation.
func (s CraftSession) Compatible(item *parser.Item, league string) bool {
	old := s.Current
	if old == nil {
		old = s.Start
	}
	if old == nil || item == nil || normalized(s.League) != normalized(league) ||
		old.ItemLevel != item.ItemLevel || normalized(old.Class) == "" || normalized(old.Class) != normalized(item.Class) ||
		base(old) == "" || base(old) != base(item) {
		return false
	}
	switch old.Rarity {
	case parser.RarityNormal:
		return item.Rarity == parser.RarityNormal || item.Rarity == parser.RarityMagic || item.Rarity == parser.RarityRare
	case parser.RarityMagic:
		return item.Rarity == parser.RarityMagic || item.Rarity == parser.RarityRare
	case parser.RarityRare:
		return item.Rarity == parser.RarityRare && normalized(old.Name) == normalized(item.Name)
	}
	return false
}

func (s *CraftSession) Confirm(item *parser.Item, action string, cost float64, known bool) error {
	if s == nil || !s.Compatible(item, s.League) {
		return errors.New("this item does not match the saved craft")
	}
	if s.Status != "" && s.Status != Active {
		return errors.New("resume the session before confirming a craft")
	}
	action = strings.TrimSpace(action)
	if action == "" || !money(cost) {
		return errors.New("confirm a named craft with a valid cost")
	}
	if !known {
		cost = 0
	}
	change := strings.Join(s.Changes(item), " · ")
	if change == "" {
		change = "Same roll"
	}
	old := s.Current
	if old == nil {
		old = s.Start
	}
	if s.Start == nil {
		s.Start = old
	}
	s.Start = snapshot(s.Start)
	var odds *float64
	if p := s.Recipe; p != nil && action == s.Next && p.Patch == craft.RulesPatch {
		odds = p.Finish
	}
	s.History = append(s.History, Entry{Finish: odds, Patch: craft.RulesPatch, Action: action, Change: change, Cost: cost, Known: known, Before: snapshot(old), At: time.Now().UTC()})
	s.Current = snapshot(item)
	s.Recipe = nil
	s.Next, s.NextCost, s.NextKnown = "", 0, false
	return nil
}
