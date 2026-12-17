package project

import (
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

// A roll is a single, named event. A blocked interaction is never a miss.
type Roll struct {
	League, Patch, Base, Method, Goal, Result string
	At                                        time.Time
	Expected                                  *float64  `json:",omitempty"`
	ConfirmedAt                               time.Time `json:",omitempty"`
	Session                                   string    `json:",omitempty"`
}

func (l Library) checkRolls() error {
	if len(l.Rolls) > 20000 {
		return errors.New("roll log is full")
	}
	seen := map[struct {
		ID string
		At int64
	}]bool{}
	for _, r := range l.Rolls {
		for _, s := range []string{r.League, r.Patch, r.Base, r.Method, r.Goal} {
			if strings.TrimSpace(s) == "" || !libraryLabel(s) {
				return errors.New("use short labels for the action and what counts as a hit")
			}
		}
		if r.At.IsZero() || !slices.Contains([]string{"Hit", "Miss", "Blocked"}, r.Result) || r.Expected != nil && (!money(*r.Expected) || *r.Expected > 1) {
			return errors.New("invalid observed roll or probability")
		}
		if r.Session != "" {
			k := struct {
				ID string
				At int64
			}{r.Session, r.ConfirmedAt.UnixNano()}
			if r.ConfirmedAt.IsZero() || seen[k] {
				return errors.New("this confirmed step already has an observation")
			}
			seen[k] = true
		}
	}
	return nil
}

type RollStats struct {
	Base, Method, Goal                        string
	Hits, Misses, Blocked, Predicted, Matched int
	Expected, Variance                        float64
	Conflict                                  bool
}

func (s RollStats) Check() bool {
	return s.Conflict || s.Blocked > 0 || s.Predicted >= 10 && math.Abs(float64(s.Matched)-s.Expected) > 2.58*math.Sqrt(s.Variance)+.5
}
func (l Library) RollStats(league, patch string) []RollStats {
	type key struct{ base, method, goal string }
	by := map[key]int{}
	var rows []RollStats
	for i := len(l.Rolls) - 1; i >= 0; i-- {
		r := l.Rolls[i]
		if r.League != league || r.Patch != patch {
			continue
		}
		k := key{normalized(r.Base), normalized(r.Method), normalized(r.Goal)}
		j, ok := by[k]
		if !ok {
			j = len(rows)
			by[k] = j
			rows = append(rows, RollStats{Base: r.Base, Method: r.Method, Goal: r.Goal})
		}
		x := &rows[j]
		switch r.Result {
		case "Blocked":
			x.Blocked++
			continue
		case "Hit":
			x.Hits++
		default:
			x.Misses++
		}
		if r.Expected != nil {
			p := *r.Expected
			x.Predicted++
			x.Expected += p
			x.Variance += p * (1 - p)
			if r.Result == "Hit" {
				x.Matched++
				x.Conflict = x.Conflict || p == 0
			} else {
				x.Conflict = x.Conflict || p == 1
			}
		}
	}
	return rows
}
