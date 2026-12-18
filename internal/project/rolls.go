package project

import (
	"errors"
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
