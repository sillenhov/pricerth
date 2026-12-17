package ui

import (
	"errors"
	"fmt"
	"slices"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

// The draft survives panel switches. Only Apply changes the estimate and
// Reset restores the first check without another trade request.
type filterState struct {
	trial          bool
	preview        *price.Result
	submitted      []price.FilterChoice
	rows           []price.FilterRow
	original       *price.Result
	draft, applied []price.FilterChoice
	generation     int
	pending        bool
	problem        string
}

func (s *filterState) init(res *price.Result) {
	s.original, s.rows = res, res.Filters
	s.reset()
	s.applied = slices.Clone(s.draft)
}

func (s *filterState) reset() {
	s.preview, s.submitted, s.trial = nil, nil, false
	s.draft = make([]price.FilterChoice, len(s.rows))
	for i, r := range s.rows {
		s.draft[i] = price.FilterChoice{ID: r.ID, Weight: 1}
	}
	s.problem = ""
}

func (s *filterState) adjust(i, delta int) {
	if s.pending || i < 0 || i >= len(s.rows) || s.rows[i].LockOnly {
		return
	}
	s.preview = nil
	s.draft[i].Weight = max(0.5, min(3, s.draft[i].Weight+0.5*float64(delta)))
	s.problem = ""
}

func (s *filterState) toggle(i int) {
	if s.pending || i < 0 || i >= len(s.rows) {
		return
	}
	s.preview = nil
	s.draft[i].Required = !s.draft[i].Required
	s.problem = ""
}

func (s *filterState) dirty() bool { return !slices.Equal(s.draft, s.applied) }
func (s *filterState) active() bool {
	return slices.ContainsFunc(s.applied, customized)
}
func customized(c price.FilterChoice) bool { return c.Required || c.Weight != 1 }
func (s *filterState) changed(i int) bool  { return customized(s.draft[i]) }
func (s *filterState) weight(i int) string { return fmt.Sprintf("%g×", s.draft[i].Weight) }
func (s *filterState) required(i int) bool { return s.draft[i].Required }
func (s *filterState) canApply() bool      { return !s.pending && s.dirty() }

func (s *filterState) summary() string {
	if s.pending {
		return "Checking new filters…"
	}
	if !s.active() {
		return "Standard search"
	}
	n := 0
	for _, c := range s.applied {
		if c.Required {
			n++
		}
	}
	if n == 0 {
		return "Custom weights"
	}
	return fmt.Sprintf("Custom search · %d required", n)
}

func (vm *viewModel) beginFilters() (id int, choices []price.FilterChoice, ok bool) {
	s := &vm.filters
	if s.original == nil {
		return
	}
	for _, c := range s.draft {
		if customized(c) {
			choices = append(choices, c)
		}
	}
	if len(choices) == 0 {
		s.preview, s.trial = nil, false
		s.generation++
		s.applied = slices.Clone(s.draft)
		s.pending, s.problem = false, ""
		if vm.res != s.original {
			vm.replacePrice(s.original)
		}
		return
	}
	if !s.canApply() {
		return 0, nil, false
	}
	if s.preview != nil && slices.Equal(s.submitted, s.draft) {
		s.generation++
		vm.acceptSearch(s.preview)
		return
	}
	s.submitted = slices.Clone(s.draft)
	s.generation++
	s.pending, s.problem = true, ""
	return s.generation, choices, true
}

func (vm *viewModel) finishFilters(id int, res *price.Result) bool {
	s := &vm.filters
	if !s.pending || id != s.generation {
		return false
	}
	trial := s.trial
	s.pending, s.trial = false, false
	switch {
	case !slices.Equal(s.submitted, s.draft):
		s.problem = "Filters changed. Preview the new draft."
	case res == nil:
		s.problem = "Search interrupted. Try again."
	case res.FilterError != "":
		s.problem = res.FilterError
	case res.Headline.IsZero() && len(res.Sources) == 0:
		s.problem = "Could not check these filters. Try again."
	default:
		for _, src := range res.Sources {
			if src.Err != nil && res.Headline.IsZero() {
				s.problem = filterFailure(res, src.Err)
				return true
			}
		}
		if trial {
			s.preview = res
		} else {
			vm.acceptSearch(res)
		}
	}
	return true
}

func (vm *viewModel) acceptSearch(r *price.Result) {
	s := &vm.filters
	s.preview, s.trial = nil, false
	s.applied = slices.Clone(s.draft)
	vm.recordOffers(r, "", nil, 0)
	vm.replacePrice(r)
}

// Do not show transport errors or replace the current quote on a
// failed request. Reuse the price card's rate-limit and base-type advice.
func filterFailure(res *price.Result, err error) string {
	check := viewModel{sources: res.Sources, res: res, item: res.Item}
	if check.tradeDown() {
		return "Trade is down for maintenance. Try again later."
	}
	if msg := check.noPriceSentence(); msg != textNoAnswer && msg != textNothingFound {
		return msg
	}
	if errors.Is(err, trade.ErrBadQuery) {
		return "Trade rejected this search. Try fewer requirements."
	}
	return "Could not reach Trade. Check your connection and try again."
}

func (vm *viewModel) replacePrice(res *price.Result) {
	vm.sources, vm.meta = nil, nil
	vm.craft = craftState{}
	vm.applyFinal(res)
}
