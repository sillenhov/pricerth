package ui

import (
	"context"
	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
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
	s.frames[1].guide = g.follow(t.Context(), s.frames[1])
	s.frames[2].guide = s.frames[1].guide.follow(t.Context(), s.frames[2])
	s.frames[3].guide = g.follow(t.Context(), s.frames[3])
	s.frames[4].guide = g.follow(t.Context(), s.frames[4])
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
		n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSuffix((profitMoney{rate: 1, unit: "divine"}).ceiling(v), " div"), ",", ""), 64)
		if err != nil || n > v || n < .999*v {
			t.Fatal(v, n, err)
		}
	}
}

func TestProfitGuideBranchUndo(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.page = "Sandbox"
	wait := jobQueue(vm)
	ctx := t.Context()
	vm.offerGuide = &offerGuide{expires: time.Now().Add(time.Minute), steps: []profit.Step{{Material: "Regal Orb", Count: 1, Cost: 1, Known: true}}, after: func(_ context.Context, it *parser.Item, paid float64) ([]profit.Step, float64) {
		if it == nil || it.Rarity != parser.RarityRare {
			return nil, 0
		}
		if paid == 1 {
			return []profit.Step{{Material: "Omen of Dextral Exaltation", Count: 1, Cost: 1, Known: true}, {Material: "Perfect Exalted Orb", Count: 1, Cost: 1, Known: true}}, 0
		}
		if paid == 3 {
			return nil, 12
		}
		return nil, 0
	}}
	vm.startSimulation()
	wait(t)
	s := &vm.desk.sim
	for i, name := range []string{"Regal Orb", "Perfect Exalted Orb"} {
		if s.selected == nil || s.selected.Step.Name != name || s.selected != s.recommended {
			t.Fatalf("step %d missing %q (%s)", i, name, s.caution)
		}
		vm.simulate(*s.selected, 0)
		wait(t)
		wait(t)
	}
	if s.selected != nil || !strings.Contains(s.caution, "Sell now") || s.frames[s.current].paid != 3 {
		t.Fatal("did not stop after paid branch", s.caution)
	}
	vm.jumpFrame(1)()
	wait(t)
	if s.selected == nil || s.selected.Step.OmenName != "Omen of Dextral Exaltation" || s.frames[1].paid != 1 {
		t.Fatal("undo lost recommendation", s.caution)
	}
	if g := s.frames[1].guide.follow(ctx, simulationFrame{}); g != nil {
		t.Fatal("manual edit followed guide")
	}
}
