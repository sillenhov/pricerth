package project

import (
	"math"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/parser"
)

func sample() CraftSession {
	it := &parser.Item{
		Name: "Bramble Cloak", BaseType: "Assassin Garb", Class: "Body Armours", Rarity: parser.RarityRare,
		ItemLevel: 80, Advanced: true, Quality: 20, RuneSockets: 2, Properties: map[string]float64{"Evasion Rating": 1439, "Energy Shield": 451},
		Raw: "private clipboard", Note: &parser.PriceNote{Kind: "private note", Amount: 25}, Dropped: []string{"private discarded line"},
		Mods: []parser.Mod{
			{Affix: parser.AffixPrefix, Type: parser.ModExplicit, Name: "Banshee's", Tier: 1, Header: 1, Text: "+147 to Evasion Rating", Raw: "private roll", Values: []float64{147}, Ranges: []parser.Range{{Min: 142, Max: 161}}},
			{Affix: parser.AffixPrefix, Type: parser.ModExplicit, Name: "Banshee's", Tier: 1, Header: 1, Text: "+46 to maximum Energy Shield"},
			{Affix: parser.AffixSuffix, Type: parser.ModExplicit, Name: "of Dousing", Tier: 1, Header: 2, Text: "58% reduced Ignite Duration on you"},
		},
	}
	return CraftSession{Status: Active, Name: "Armour", League: "Test League", Start: it, Current: it, Budget: 2, Next: "Chaos Orb", NextCost: .3, NextKnown: true,
		Goals: craft.GoalSet{Keep: []string{"prefix|Evasion"}, LockedRolls: map[string]string{"prefix|Evasion": "+147 to Evasion Rating"}, Remove: []string{"suffix|Ignite"}, Add: []craft.Goal{{ID: "suffix|Fire Resistance", Tier: 2}}}}
}

func TestCompatible(t *testing.T) {
	s := sample()
	if s.Compatible(nil, s.League) || s.Compatible(s.Current, "Another league") {
		t.Fatal("foreign league or missing item")
	}
	next := snapshot(s.Current)
	next.BaseType = " ASSASSIN  Garb "
	if !s.Compatible(next, "test league") {
		t.Fatal("normalized identity lost")
	}
	for _, mutate := range []func(*parser.Item){
		func(i *parser.Item) { i.ItemLevel-- },
		func(i *parser.Item) { i.Class = "Helmets" },
		func(i *parser.Item) { i.Name = "Different rare" },
		func(i *parser.Item) { i.BaseType = "Other base" },
		func(i *parser.Item) { i.Rarity = parser.RarityMagic },
	} {
		it := snapshot(s.Current)
		mutate(it)
		if s.Compatible(it, s.League) || s.Confirm(it, "Chaos Orb", 1, true) == nil || len(s.History) > 0 {
			t.Fatal("accepted a different item", it)
		}
	}
	magic := snapshot(s.Current)
	magic.Rarity, magic.Name = parser.RarityMagic, ""
	magic.BaseType = "Banshee's Assassin Garb of Dousing"
	s = CraftSession{League: s.League, Current: magic}
	if !s.Compatible(next, s.League) || s.Confirm(next, "Regal Orb", .1, true) != nil {
		t.Fatal("valid Magic to Rare transition rejected")
	}
	next.Name = "A different copy"
	if s.Compatible(next, s.League) {
		t.Fatal("rare name must be checked after upgrade")
	}
}

func TestChanges(t *testing.T) {
	s := sample()
	next := snapshot(s.Current)
	slices.Reverse(next.Mods)
	for i := range next.Mods {
		next.Mods[i].Header = 4 - next.Mods[i].Header
	}
	if got := s.Changes(next); got != nil {
		t.Fatal("header order or sale note counted as an attempt", got)
	}
	next.Mods[1].Text = "+48 to maximum Energy Shield"
	next.Mods[0].Type = parser.ModFractured
	next.Quality = 22
	next.RuneSockets = 3
	next.Properties["Energy Shield"] = 461
	next.Sanctified = true
	got := strings.Join(s.Changes(next), "\n")
	for _, part := range []string{"Removed prefix T1", "+46 to maximum Energy Shield", "Added prefix T1", "+48 to maximum Energy Shield",
		"Added fractured suffix", "Quality 20% → 22%", "Energy Shield 451 → 461", "Rune sockets 2 → 3", "Sanctified"} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in %s", part, got)
		}
	}
	if strings.Count(got, "+147 to Evasion Rating") != 2 || strings.Contains(got, "private") {
		t.Fatalf("lost hybrid grouping or leaked text %s", got)
	}
	if spent, known := s.Spent(); !known || spent != 0 || len(s.History) != 0 {
		t.Fatal("preview silently consumed currency")
	}
}

func TestConfirm(t *testing.T) {
	s := sample()
	first := s.Current
	next := snapshot(first)
	next.Quality = 21
	if err := s.Confirm(next, "Armourer's Scrap", .2, true); err != nil {
		t.Fatal(err)
	}
	if s.Current.Quality != 21 || s.Start.Quality != 20 || len(s.History) != 1 || s.History[0].Before.Quality != 20 ||
		s.NextKnown || s.Next != "" || s.NextCost != 0 {
		t.Fatal("bad transition", s)
	}
	first.Mods[0].Values[0] = 0
	next.Properties["Energy Shield"] = 100
	if s.Start.Mods[0].Values[0] != 147 || s.History[0].Before.Mods[0].Values[0] != 147 || s.Current.Properties["Energy Shield"] != 451 {
		t.Fatal("snapshots share mutable data")
	}
	if err := s.Confirm(s.Current, "Divine Orb", .5, false); err != nil || s.History[1].Change != "Same roll" {
		t.Fatal("explicitly confirmed identical roll lost", err)
	}
	if spent, known := s.Spent(); known || spent != .2 {
		t.Fatal("an unpriced roll cannot give an exact total", spent, known)
	}
	for _, n := range []float64{-1, math.Inf(1), math.NaN()} {
		if s.Confirm(s.Current, "Chaos Orb", n, true) == nil {
			t.Fatal("invalid cost accepted", n)
		}
	}
	if s.Confirm(s.Current, " ", 1, true) == nil {
		t.Fatal("blank action accepted")
	}
	s.Status = Paused
	if s.Confirm(s.Current, "Chaos Orb", .5, true) == nil || len(s.History) != 2 {
		t.Fatal("inactive session spent currency")
	}
}
