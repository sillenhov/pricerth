package profit

import (
	"context"
	"math"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// Separate synthetic before/after pools exercise property reconstruction
// across equipment classes. They do not measure market prediction error.
func TestProfitPrintedProperties(t *testing.T) {
	for _, tc := range []struct{ class, base, prop string }{
		{"Helmets", "Ancestral Tiara", "Energy Shield"},
		{"Gloves", "Advanced Wrapped Mitts", "Evasion Rating"},
		{"Boots", "Iron Greaves", "Armour"},
		{"Shields", "Crest Shield", "Armour"},
		{"Bows", "Dualstring Bow", "Physical Damage"},
	} {
		t.Run(tc.class, func(t *testing.T) {
			p, f := market(t, 10)
			f.Class = tc.class
			for _, o := range p.Source.(Snapshot) {
				it := o.Item
				it.Class, it.BaseType = tc.class, tc.base
				it.Properties = map[string]float64{tc.prop: it.Properties["Energy Shield"]}
				if f.Class == "Bows" {
					it.Properties["Attacks per Second"] = 1.5
				}
			}
			r, e := p.Scan(t.Context(), f)
			if e != nil || len(r.Results) != 1 || r.Results[0].Group != Recommended {
				t.Fatal(e, len(r.Results))
			}
			c := r.Results[0]
			if c.Projected.Properties[tc.prop] != 480 || c.Offer.Item.Properties[tc.prop] != 400 || c.Quote.Net != 4 {
				t.Fatal(c.Projected.Properties, c.Quote)
			}
			if f.Class == "Bows" && c.Projected.Properties[price.PropTotalDPS] != 720 {
				t.Fatal("weapon DPS")
			}
		})
	}
}

func TestProfitSocketAndRune(t *testing.T) {
	p, f := market(t, 10)
	f.Class = "Helmets"
	f.Quality = false
	f.Sockets = true
	f.Runes = true
	for i, o := range p.Source.(Snapshot) {
		it := o.Item
		it.Class, it.BaseType = f.Class, "Ancestral Tiara"
		if i < 7 {
			continue
		}
		it.RuneSockets = 1
		it.Quality = 0
		it.Properties["Energy Shield"] = 472
		it.Mods = append(it.Mods, parser.Mod{Type: parser.ModRune, Text: "18% increased Armour, Evasion and Energy Shield", ItemClass: f.Class, Values: []float64{18}})
	}
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 {
		t.Fatal(e, len(r.Results))
	}
	c := r.Results[0]
	if c.Group != Recommended || len(c.Steps) != 2 || c.Steps[0].Material != "Artificer's Orb" || c.Steps[1].Material != "Greater Iron Rune" || math.Abs(c.Quote.Investment-5.1) > 1e-8 || c.Projected.Properties["Energy Shield"] != 472 {
		t.Fatal(c.Group, c.Reason, c.Steps, c.Quote)
	}
	if c.Offer.Item.RuneSockets != 0 || c.Projected.EmptyRuneSockets != 0 {
		t.Fatal("socket state")
	}
	p.Cost = func(_ context.Context, name string) (float64, bool) { return .05, name != "Greater Iron Rune" }
	r, e = p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 || r.Results[0].Group != Missing {
		t.Fatal("recommended with missing rune cost", e)
	}
}

// A controlled pair of starting sellers and a finished cohort exercise
// the entire preset, including the premium over selling unchanged.
func TestProfitVileRobeEndToEnd(t *testing.T) {
	p, _ := market(t, 15)
	f := highESFinish().Filters
	f.Budget = 6.2
	inputs := p.Source.(Snapshot)
	inputs[1].EvidenceOnly = false
	for i, o := range inputs {
		it := o.Item
		it.BaseType = f.Base
		if i >= 7 {
			it.Properties["Energy Shield"] = 653
			it.RuneSockets = 2
			it.Mods = append(it.Mods, parser.Mod{Type: parser.ModRune, Text: "36% increased Armour, Evasion and Energy Shield", ItemClass: it.Class, Values: []float64{36}})
		}
	}
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 2 || len(r.Suggestions) != 1 {
		for _, c := range r.Results {
			t.Log(c.Group, c.Reason, c.Action(), c.Quote.Conservative)
		}
		t.Fatal(e, r.Checked, len(r.Suggestions))
	}
	for _, c := range r.Results {
		if len(c.Steps) != 5 || c.Group != Recommended || c.Projected.RuneSockets != 2 || c.Projected.Quality != 20 || c.Projected.Properties["Energy Shield"] < 600 || math.Abs(c.Quote.Conservative-8.8) > 1e-8 {
			t.Fatal(c.Group, c.Action(), c.Quote)
		}
		if c.Offer.Item.Quality != 0 || c.Offer.Item.RuneSockets != 0 {
			t.Fatal("changed the original item")
		}
	}
	st := r.Suggestions[0]
	if st.Random || st.Sellers != 2 || len(st.Filters.Sequence) != 5 {
		t.Fatal(st)
	}
	again, e := p.Scan(t.Context(), st.Filters)
	if e != nil || len(again.Results) != 2 || again.Results[0].Group != Recommended || again.Results[0].Action() != r.Results[0].Action() {
		t.Fatal("recipe did not replay", e)
	}
	f.Budget = 6.19
	below, e := p.Scan(t.Context(), f)
	if e != nil || len(below.Suggestions) > 0 {
		t.Fatal("suggested above budget", e)
	}
}
