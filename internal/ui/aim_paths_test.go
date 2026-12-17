package ui

import (
	"context"
	"pricerth/internal/character"
	"pricerth/internal/craft"
	"strings"
	"testing"
)

func TestAimPathsAndMissingData(t *testing.T) {
	vm := simulationFixture(t)
	vm.toggleWorkspace()
	vm.goPanel("Build goals")
	l, _ := vm.aimRows()
	for _, r := range l {
		for _, b := range r.buttons {
			if b.label == "Find upgrades" {
				t.Fatal("offered empty search")
			}
		}
	}
	g := craft.GoalSet{Keep: []string{"prefix|#% increased Energy Shield"}, Add: []craft.Goal{{ID: "prefix|+# to maximum Energy Shield"}, {ID: "suffix|+#% to Fire Resistance"}}}
	p := vm.plannerForItem()
	result, err := p.SolveGoals(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	vm.loadGoals(g)
	vm.target.result = result
	v := &vm.desk.aim
	v.budget = "50"
	v.include = true
	h := vm.characterView()
	h.profile.Goals["Fire Resistance"] = 20
	r, goals, err := vm.aimInput()
	if err != nil {
		t.Fatal(err)
	}
	route := vm.currentRoute()
	if route == nil {
		t.Fatal("no route")
	}
	if err = r.addRoute(t.Context(), p, g, *route, 50); err != nil || r.paths.path == nil || len(r.paths.samples) < 2 {
		t.Fatal(r.paths.notice, err)
	}
	if err = r.solve(t.Context(), goals, nil, buildLimits{}, nil); err != nil || len(r.picks) == 0 {
		t.Fatal("missing route", err)
	}
	x := r.picks[0]
	if x.ExpectedSpend != r.paths.path.Mean || x.Cost != route.MaxCost || x.Probability != r.paths.path.Probability {
		t.Fatal(x)
	}
	r.build = true
	called := 0
	err = r.checkSamples(t.Context(), goals, []string{"build"}, buildLimits{}, func(context.Context, string, []character.Replacement) (character.Performance, error) {
		called++
		return character.Performance{Partial: true}, nil
	})
	if err != nil || called == 0 || !strings.Contains(r.paths.samples[0].impact, "Unknown") {
		t.Fatal("partial metrics cannot pass", err, r.paths.samples)
	}
	r.held = map[string]bool{"Helmet": true}
	if err = r.checkSamples(t.Context(), goals, []string{"build"}, buildLimits{}, nil); err != nil || !strings.Contains(r.paths.samples[0].impact, "unprotected") {
		t.Fatal("protected slot")
	}
	vm.target.keep = nil
	if r.key == vm.aimKey() {
		t.Fatal("stale route")
	}
}
