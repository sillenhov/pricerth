package main

import (
	"context"
	"math"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/practice"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

func TestPracticeCurrencyPrices(t *testing.T) {
	for name, unit := range map[string]price.Unit{"Exalted Orb": price.UnitExalted, "Chaos Orb": price.UnitChaos, "Divine Orb": price.UnitDivine} {
		d, ok := practice.CurrencyCost(t.Context(), name)
		amount, valid := practice.Rates.FromDivine(d, unit)
		if !ok || !valid || math.Abs(amount.Value-1) > 1e-10 {
			t.Fatal(name, d, amount)
		}
	}
	if v, ok := practice.CurrencyCost(t.Context(), "Unquoted material"); ok || v != 0 {
		t.Fatal("invented quote", v)
	}
}
func TestPracticeJourney(t *testing.T) {
	c := newCheckRuntime().reopen(t.Context(), project.WorkItem{Practice: true})
	o := c.Options
	if c.Err != nil || !o.NoHistory || !o.Practice || o.ProjectDir != "" || o.Stored || o.Remember || o.Workspace != "Valuation" {
		t.Fatal(c.Err)
	}
	r := <-c.Final
	if r.Item != c.Item || c.Item.Properties["Energy Shield"] != 214 || r.Listings != 3 || r.Like != 3 || r.Headline.Value != 2 {
		t.Fatal(r)
	}
	strict := o.Reprice(t.Context(), []price.FilterChoice{{ID: r.Filters[0].ID, Required: true, Weight: 1}})
	if strict.Listings != 2 || strict.Headline.Value != 3 || r.Listings != 3 || strict.Item != c.Item {
		t.Fatal(strict)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if o.Reprice(ctx, nil) != nil {
		t.Fatal("cancelled preview")
	}
	p, e := o.Targets(t.Context(), r)
	if e != nil {
		t.Fatal(e)
	}
	var keep, add string
	for _, m := range p.Mods() {
		if m.Current && strings.Contains(m.CurrentText, "96%") {
			keep = m.ID
		}
		if m.Label() == "maximum Life" {
			add = m.ID
		}
	}
	if keep == "" || add == "" {
		t.Fatal("missing example modifiers", keep, add)
	}
	result, e := p.SolveWith(t.Context(), []craft.Goal{{ID: add}}, []string{keep}, nil)
	if e != nil || len(result.Routes) == 0 || len(result.Routes[0].Steps) == 0 || !result.Routes[0].Known {
		t.Fatal(result.Message, e)
	}
	if a := o.Crafts(t.Context(), r, nil); len(a.Lines) == 0 || a.Retry || !a.UpgradeOnly {
		t.Fatal(a)
	}
}
