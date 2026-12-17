package craft

import (
	"context"
	"errors"
	"strings"
)

// BusinessResult is in divine per run, including failed attempts. Capital
// reserves the full planned sequence or the hard budget, whichever is less.
type BusinessResult struct {
	Known                                                bool
	Losses                                               int
	Capital, Mean, Median, P10, Worst, Return, BreakEven float64
}
type Investment struct {
	Route    TargetRoute
	Strategy string
	Trial    TrialResult
}

func (r TargetRoute) Strategy() string {
	if len(r.Steps) == 0 {
		return ""
	}
	name, _, _ := strings.Cut(r.Steps[0], "\n")
	return strings.TrimSpace(name)
}

func (t TargetResult) Investments(ctx context.Context, e Economics, copies int, seed uint64) ([]Investment, error) {
	if !e.FinishedKnown || !finite(e.Finished) || e.Finished <= 0 {
		return nil, errors.New("enter an expected resale price in divine")
	}
	var out []Investment
	for _, policy := range t.Policies(Safe, e) {
		r := policy.Route
		trial, err := t.SimulateRoute(ctx, r, e, copies, seed)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		out = append(out, Investment{r, r.Strategy(), trial})
		if len(out) == 12 {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no fully priced protected route fits these inputs")
	}
	return out, nil
}
