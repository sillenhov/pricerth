package main

import (
	"context"
	"encoding/json"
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
	Objective craft.Objective
	Costs     craft.Economics
	Prices    map[string]float64
	Deep      bool
	Savings   bool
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
	if req.Costs.Budget < 0 {
		return fmt.Errorf("budget cannot be negative")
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
	res, err := p.SolveGoals(ctx, req.GoalSet)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return enc.Encode(craft.TargetResult{Partial: true, Message: "Search time limit reached. Enable Deep to extend the search."})
		}
		return err
	}
	var savings []craft.Saving
	if req.Savings {
		savings, err = p.Savings(ctx, req.GoalSet, req.Costs)
		if err != nil {
			return err
		}
	}
	return enc.Encode(struct {
		Patch   string
		Result  craft.TargetResult
		Ranked  []craft.CraftPolicy
		Savings []craft.Saving `json:",omitempty"`
	}{eng.Patch(), res, res.Policies(req.Objective, req.Costs), savings})
}
