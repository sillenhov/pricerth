package ui

import (
	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/profit"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProfitGuide(t *testing.T) {
	g := &offerGuide{expires: time.Now().Add(time.Minute), steps: []profit.Step{
		{Material: "Armourer's Scrap", Count: 2, Cost: .02, Known: true},
		{Material: "Omen of Sinistral Exaltation", Count: 1, Cost: .05, Known: true},
		{Material: "Exalted Orb", Count: 1, Cost: .02, Known: true},
	}}
	scrap := craft.Use{Name: g.steps[0].Material, Each: .01, Known: true}
	omen := craft.Use{Name: g.steps[1].Material, Each: .05, Known: true}
	orb := craft.Use{Name: g.steps[2].Material, Each: .02, Known: true}
	a := []craft.CraftAction{
		{Known: true, Evidence: "Preparation", Step: htc.Step{Currency: "prepare", Name: scrap.Name}, Uses: []craft.Use{scrap, scrap}},
		{Known: true, Evidence: "Verified", Step: htc.Step{Currency: "exalt", Name: orb.Name}, Uses: []craft.Use{orb}},
		{Known: true, Evidence: "Verified", Step: htc.Step{Currency: "exalt", Name: orb.Name, OmenName: omen.Name}, Uses: []craft.Use{orb, omen}},
	}
	s := sandboxView{frames: []simulationFrame{{parent: -1}, {parent: 0, uses: a[0].Uses}, {parent: 1, uses: a[2].Uses}, {parent: 0, uses: a[1].Uses}, {parent: 0}}, actions: a}
	for _, i := range []int{0, 1, 2, 3, 4, 0} {
		s.jump(i)
		s.actions = a
		g.selectNext(&s)
		if i == 0 && (s.selected != &a[0] || s.group != "Bench") || i == 1 && (s.selected != &a[2] || s.omen != omen.Name) || i > 1 && s.selected != nil {
			t.Errorf("wrong step for frame %d", i)
		}
	}
	for _, reason := range []string{"cost", "expired"} {
		s.jump(0)
		s.actions = a
		if reason == "cost" {
			a[0].Uses[0].Each = 1
		} else {
			g.expires = time.Now()
		}
		g.selectNext(&s)
		if s.selected != nil || !strings.Contains(s.caution, reason) {
			t.Fatal(reason, s.caution)
		}
	}
}
func TestProfitLimit(t *testing.T) {
	for _, v := range []float64{.000134599, .99, 1., 1.00001, 1.99999, 10.102, 105.99, 3000, 24598.76} {
		n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSuffix(purchaseLimit(v), " div"), ",", ""), 64)
		if err != nil || n > v || n < .999*v {
			t.Fatal(v, n, err)
		}
	}
}
