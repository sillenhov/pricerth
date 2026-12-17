package project

import (
	"errors"
	"pricerth/internal/craft"
	"slices"
)

// Recipe contains advice, never a crafting transaction. A recheck replaces
// the preview only after the user confirms the new item state.
type Recipe struct {
	Patch           string   `json:",omitempty"`
	Finish          *float64 `json:",omitempty"`
	Steps           []RecipeStep
	Follow          []craft.RetryFollow
	Chance, Reserve float64
	Limited         bool
}
type RecipeStep struct {
	Action  string
	Cost    float64
	Choices []craft.TargetChoice
}

func (s CraftSession) Horizon() int {
	if s.RecoverySteps == 0 {
		return 48
	}
	return s.RecoverySteps
}

func (s CraftSession) validateAdvice() error {
	if !slices.Contains([]int{6, 12, 24, 48, 96}, s.Horizon()) || !money(s.SellAt) {
		return errors.New("invalid craft limits")
	}
	p := s.Recipe
	if p == nil {
		return nil
	}
	if p.Finish != nil && (!money(*p.Finish) || *p.Finish > 1) {
		return errors.New("invalid first action odds")
	}
	if !s.NextKnown || s.Next == "" || !money(p.Reserve) || !money(p.Chance) || p.Chance > 1.000001 || len(p.Steps) > 256 || len(p.Follow) > 128 {
		return errors.New("invalid saved recipe")
	}
	for i, x := range p.Steps {
		if x.Action == "" || !money(x.Cost) || len(x.Choices) > 256 {
			return errors.New("invalid saved step")
		}
		for _, c := range x.Choices {
			if c.Next <= i+1 || c.Next > len(p.Steps) {
				return errors.New("invalid saved branch")
			}
		}
	}
	for _, x := range p.Follow {
		if x.Action == "" || !money(x.Cost) || !money(x.Chance) || x.Chance > 1.000001 {
			return errors.New("invalid recipe follow-up")
		}
	}
	return nil
}
