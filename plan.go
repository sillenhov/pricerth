package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// Plan is an offline, reproducible calculation. Price inputs are divine
// quotes keyed by the exact item names printed by the game.
type planRequest struct {
	craft.GoalSet
	Objective  craft.Objective
	Costs      craft.Economics
	Prices     map[string]float64
	RetrySteps int
	Deep       bool
	Savings    bool
}

type planReport struct {
	Recovery *craft.RetryPlan `json:",omitempty"`
	Patch    string
	Result   craft.TargetResult
	Ranked   []craft.CraftPolicy
	Savings  []craft.Saving `json:",omitempty"`
	Warning  string         `json:",omitempty"`
}

type offlineSolver interface {
	SolveGoals(context.Context, craft.GoalSet) (craft.TargetResult, error)
	Savings(context.Context, craft.GoalSet, craft.Economics) ([]craft.Saving, error)
}

func solveOffline(ctx context.Context, p offlineSolver, req planRequest, report *planReport) error {
	res, err := p.SolveGoals(ctx, req.GoalSet)
	if errors.Is(err, context.DeadlineExceeded) {
		message := "Search time limit reached. Try fewer goals."
		if !req.Deep {
			message = "Search time limit reached. Enable Deep to extend the search."
		}
		report.Result = craft.TargetResult{Partial: true, Message: message}
		return nil
	}
	if err != nil {
		return err
	}
	report.Result, report.Ranked = res, res.Policies(req.Objective, req.Costs)
	if req.Savings {
		report.Savings, err = p.Savings(ctx, req.GoalSet, req.Costs)
		if errors.Is(err, context.DeadlineExceeded) {
			report.Warning = "Savings comparison timed out. The original plan is still available."
			return nil
		}
	}
	return err
}

func planCLI(args []string, w io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return fmt.Errorf("usage: pricerth plan ITEM.txt [REQUEST.json]")
	}
	raw, err := readItemText(args[0])
	if err != nil {
		return err
	}
	item, err := parser.Parse(raw)
	if err != nil {
		return err
	}
	req := planRequest{Objective: craft.Safe}
	if len(args) == 2 {
		b, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		dec := json.NewDecoder(strings.NewReader(string(b)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			return err
		}
		if dec.Decode(new(any)) != io.EOF {
			return fmt.Errorf("expected a single request object")
		}
	}
	if req.RetrySteps < 0 || req.RetrySteps > 48 {
		return fmt.Errorf("RetrySteps must be 0 to 48")
	}
	c := req.Costs
	if min(c.Budget, c.Initial, c.Replacement, c.Salvage, c.Finished) < 0 || c.ReplacementKnown && c.Salvage > c.Replacement {
		return fmt.Errorf("costs must be nonnegative and recovery cannot exceed a known replacement price")
	}
	for name, price := range req.Prices {
		if price < 0 {
			return fmt.Errorf("price of %s cannot be negative", name)
		}
	}
	switch req.Objective {
	case craft.Safe, craft.Cheapest, craft.Fastest, craft.Budget, craft.Potential, craft.Profit:
	default:
		return fmt.Errorf("unknown objective %q", req.Objective)
	}
	eng, err := htc.New()
	if err != nil {
		return err
	}
	timeout := 20 * time.Second
	if req.Deep {
		timeout = 3 * time.Minute
		// The short interactive interpreter limit can exhaust its fallback
		// before it evaluates the final bone variants on a slow machine.
		eng.SetBudget(30 * time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	in := craft.Inputs{Engine: eng, Item: item, BudgetDivine: req.Costs.Budget, CurrencyCost: func(_ context.Context, s string) (float64, bool) { v, ok := req.Prices[s]; return v, ok }}
	p, err := craft.NewTargetPlanner(ctx, in)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	if len(args) == 1 {
		return enc.Encode(p.Mods())
	}
	report := planReport{Patch: eng.Patch()}
	if err := solveOffline(ctx, p, req, &report); err != nil {
		return err
	}
	if req.RetrySteps > 0 && ctx.Err() == nil {
		budget := req.Costs.Budget
		if budget > 0 {
			budget -= req.Costs.Initial
			if budget <= 0 {
				report.Warning = "No currency left after buying the first item."
				return enc.Encode(report)
			}
		}
		recovery, err := p.ExploreTrials(ctx, req.GoalSet, budget, req.RetrySteps)
		if err != nil {
			report.Warning = "Recovery comparison skipped. " + err.Error()
		} else {
			report.Recovery = &recovery
		}
	}
	return enc.Encode(report)
}
