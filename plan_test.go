package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"pricerth/internal/craft"
)

type slowPlanner struct{ duringSavings bool }

func (s slowPlanner) SolveGoals(context.Context, craft.GoalSet) (craft.TargetResult, error) {
	if !s.duringSavings {
		return craft.TargetResult{}, context.DeadlineExceeded
	}
	return craft.TargetResult{Routes: []craft.TargetRoute{{Known: true, Chance: 1}}}, nil
}
func (slowPlanner) Savings(context.Context, craft.GoalSet, craft.Economics) ([]craft.Saving, error) {
	return nil, context.DeadlineExceeded
}

func TestOfflineDeadlines(t *testing.T) {
	for _, late := range []bool{false, true} {
		var report planReport
		err := solveOffline(context.Background(), slowPlanner{late}, planRequest{Savings: true}, &report)
		if err != nil {
			t.Fatal(err)
		}
		if late {
			if len(report.Ranked) != 1 || report.Result.Partial || report.Warning == "" {
				t.Fatal("lost the original plan on a savings timeout")
			}
		} else if !report.Result.Partial || report.Result.Message == "" || len(report.Ranked) != 0 {
			t.Fatal("missing deadline in the plan result")
		}
	}
}

func TestOfflinePlan(t *testing.T) {
	var buf bytes.Buffer
	err := planCLI([]string{"internal/craft/testdata/items/magic_tiara.txt", "docs/tiara.json"}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	var out planReport
	if err = json.Unmarshal(buf.Bytes(), &out); err != nil || len(out.Result.Routes) == 0 || out.Result.Partial {
		t.Fatal(err, out.Result.Message)
	}
	if out.Recovery == nil || out.Recovery.Ordinary == nil || out.Recovery.Ordinary.Trials == nil {
		t.Fatal("missing recovery spending trials")
	}
}

func TestOfflineAbyssRecovery(t *testing.T) {
	var buf bytes.Buffer
	err := planCLI([]string{"internal/price/testdata/bramble_cloak.txt", "docs/bramble-recovery.json"}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	var out planReport
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	r := out.Recovery
	if r == nil || r.Budget != 9 || r.Steps != 6 || len(r.Alternatives) != 2 || r.Ordinary != nil {
		t.Fatal("expected separate priced reveal options after paying for the item", r)
	}
	loop, one := r.Alternatives[0], r.Alternatives[1]
	if loop.Cost != 9 || one.Cost != 3 || loop.Chance <= one.Chance || loop.Evidence != "Estimated" || !loop.OddsKnown {
		t.Fatal(r.Alternatives)
	}
	for _, p := range out.Ranked {
		if p.Route.Estimated {
			t.Fatal("estimated recovery entered safe rankings")
		}
	}
}

func TestOfflineFlexiblePlan(t *testing.T) {
	var buf bytes.Buffer
	if err := planCLI([]string{"internal/craft/testdata/items/magic_tiara.txt", "docs/flexible.json"}, &buf); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Ranked  []craft.CraftPolicy
		Savings []craft.Saving
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil || len(out.Ranked) == 0 || len(out.Savings) == 0 {
		t.Fatal(err, len(out.Ranked), len(out.Savings))
	}
	for _, c := range out.Savings {
		if c.Goals.Rules.FreePrefixes != 1 || len(c.Goals.Rules.Any) != 2 || c.Goals.Rules.Minimum[c.ID] != 40 || len(c.Goals.Keep) != 1 || c.Route.Loss > 0 || c.Reduction <= 0 {
			t.Fatal("relaxed more than a single tier")
		}
	}
}
