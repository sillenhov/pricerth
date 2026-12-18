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
