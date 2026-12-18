package craft

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// ForItem rebuilds the catalogue after a simulated step. While marks are
// pending, continue with the last clean planner and its ordinary roll pool.
func (p *TargetPlanner) ForItem(ctx context.Context, it *parser.Item) (*TargetPlanner, error) {
	in := p.in
	in.Item = it
	return NewTargetPlanner(ctx, in)
}

// Replay each mark from the checked item. An arbitrary clipboard placeholder,
// a stale slot or a newly locked target cannot authorize a reforge.
func (p *TargetPlanner) sandboxLocks(s CraftState, keep []string) (map[int]bool, error) {
	set, msg := p.selectWith(nil, keep, nil)
	if len(keep) > 0 && msg != "" {
		return nil, errors.New(msg)
	}
	locked := make(map[int]bool)
	base := p.State()
	for _, m := range base.Affixes {
		if set.keep[targetID(m.Side, m.Text)] {
			locked[m.Header] = true
		}
	}
	stale := errors.New("select an action for the current simulated item")
	if len(base.Pending) > 0 || len(s.Pending) > len(base.Affixes) {
		return nil, stale
	}
	grades, _, _ := slotGrades(markSlot(base.Item), base.Item.ItemLevel)
	for _, mark := range s.Pending {
		i := slices.IndexFunc(grades, func(m Material) bool { return m.Floor == mark.Floor })
		if i < 0 {
			return nil, stale
		}
		next, err := base.Mark(mark.Header, grades[i].Name, locked)
		if err != nil {
			return nil, err
		}
		base = next
	}
	if !reflect.DeepEqual(base, s) {
		return nil, stale
	}
	return locked, nil
}

// MarkActions prices each material when placed. Reforging the entire set
// consumes no additional material. Bench weights and order are estimates.
func (p *TargetPlanner) MarkActions(ctx context.Context, s CraftState, keep []string) ([]CraftAction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	locked, err := p.sandboxLocks(s, keep)
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case p.lock <- struct{}{}:
	}
	defer func() { <-p.lock }()
	ad := advisor{ctx: ctx, in: p.in, costs: maps.Clone(p.quotes)}
	var actions []CraftAction
	if n := len(s.Pending); n > 0 {
		step := htc.Step{Currency: "reforge", Name: "Reforge", Variant: fmt.Sprint(s.Pending)}
		actions = append(actions, CraftAction{Name: fmt.Sprintf("Reforge all marked slots (%d) · permanent", n), Evidence: "Estimated", Step: step, Offers: 1, Known: true})
	}
	grades, _, _ := slotGrades(markSlot(s.Item), s.Item.ItemLevel)
	for _, m := range s.Affixes {
		if locked[m.Header] || MarkEvidence(m) != "Verified" {
			continue
		}
		for _, grade := range grades {
			if _, err := s.Mark(m.Header, grade.Name, locked); err != nil {
				continue
			}
			u := ad.use(grade.Name)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			step := htc.Step{Currency: "forgemark", Variant: strconv.Itoa(m.Header), Name: grade.Name}
			name := fmt.Sprintf("Mark %s #%d · %s · %s", m.Side, m.Header, strings.Join(m.Lines, " / "), grade.Name)
			actions = append(actions, CraftAction{Name: name, Step: step, Known: u.Known, Cost: u.Each, Uses: []Use{u}, Evidence: "Verified", Offers: 1})
		}
	}
	p.quotes = ad.costs
	return actions, ctx.Err()
}

// SimulationActions adds value rerolls, which cannot satisfy a new
// modifier family and therefore do not belong in the route solver.
func (p *TargetPlanner) SimulationActions(ctx context.Context, keep []string) ([]CraftAction, error) {
	a, e := p.Actions(ctx, keep)
	if e == nil && len(keep) == 0 && slices.ContainsFunc(p.in.Item.Mods, rerolled) {
		a = append(a, CraftAction{Name: "Divine Orb", Evidence: "Reroll values within tiers", Step: htc.Step{Currency: "divine", Name: "Divine Orb"}, Known: true, Offers: 1, Cost: 1, Uses: []Use{{Name: "Divine Orb", Each: 1, Known: true}}})
	}
	if e == nil {
		for _, step := range Preparations(p.in.Item, p.Capacity()) {
			u := Use{Name: step.Material}
			if p.in.CurrencyCost != nil {
				u.Each, u.Known = p.in.CurrencyCost(ctx, u.Name)
			}
			label := step.Action
			if step.UpperBound {
				label += fmt.Sprintf(" · up to %d × %s", step.Count, step.Material)
			}
			a = append(a, CraftAction{Name: label, Evidence: "Preparation", Step: htc.Step{Currency: "prepare", Name: step.Material}, Offers: 1, Cost: float64(step.Count) * u.Each, Known: u.Known, Uses: slices.Repeat([]Use{u}, step.Count)})
		}
	}
	return a, e
}

// sandboxDraw rejects partial probability tables. Failed draws never turn
// into an implicit retry or a guaranteed result from the remaining rows.
func sandboxDraw(rng *rand.Rand, outcomes []htc.Outcome) int {
	var total float64
	for _, o := range outcomes {
		if !finite(o.P) || o.P < 0 {
			return -1
		}
		total += o.P
	}
	if math.Abs(total-1) > 1e-8 {
		return -1
	}
	v := rng.Float64() * total
	for i, o := range outcomes {
		if v < o.P {
			return i
		}
		v -= o.P
	}
	return -1
}

// Simulate returns a new state. A choice of -1 draws an exclusive outcome
// from the seeded stream. A nonnegative index explores an exact outcome,
// including one hypothetical offer from a multi-offer action.
func (p *TargetPlanner) Simulate(ctx context.Context, s CraftState, keep []string, a CraftAction, choice int, seed uint64) (CraftState, error) {
	if err := ctx.Err(); err != nil {
		return s, err
	}
	if choice < -1 || choice >= len(a.Outcomes) {
		return s, errors.New("select an available outcome")
	}
	var actions []CraftAction
	var err error
	switch a.Step.Currency {
	case "forgemark", "reforge":
		actions, err = p.MarkActions(ctx, s, keep)
	default:
		if len(s.Pending) > 0 || !reflect.DeepEqual(s, p.State()) {
			return s, errors.New("finish the current marks or reload the simulated item")
		}
		actions, err = p.SimulationActions(ctx, keep)
	}
	if err != nil {
		return s, err
	}
	if !slices.ContainsFunc(actions, func(candidate CraftAction) bool { return reflect.DeepEqual(candidate, a) }) {
		return s, errors.New("this step is unavailable for the current item and Keep locks")
	}
	rng := rand.New(rand.NewPCG(seed, ^seed))
	values := rand.New(rand.NewPCG(^seed, seed))
	draw := func(lo, hi float64) float64 { return uniform(parser.Range{Min: lo, Max: hi}, 0, values) }
	switch a.Step.Currency {
	case "prepare":
		for _, step := range Preparations(p.in.Item, p.Capacity()) {
			if step.Material != a.Step.Name {
				continue
			}
			read, e := p.in.Engine.Read(step.Item)
			if e != nil || read == nil || read.Craftable() != nil || len(read.Mods) != len(s.Affixes) {
				return s, errors.New("cannot verify the prepared item")
			}
			return Inspect(step.Item, read), ctx.Err()
		}
		return s, errors.New("this preparation is unavailable")
	case "forgemark":
		header, err := strconv.Atoi(a.Step.Variant)
		if err != nil {
			return s, err
		}
		// The validated action list already excluded all locked headers.
		return s.Mark(header, a.Step.Name, nil)
	case "divine":
		h, ok := reroll(s.Item, values)
		if !ok {
			return s, errors.New("cannot separate all roll ranges on this item")
		}
		h.Raw, h.Note = "", nil
		h.Properties, _ = price.ProjectProperties(s.Item, h)
		it, err := p.in.Engine.Read(h)
		if err != nil || it == nil || it.Craftable() != nil || len(it.Mods) != len(s.Affixes) {
			return s, errors.New("could not validate the rerolled item")
		}
		return Inspect(h, it), ctx.Err()
	case "reforge":
		next, err := p.reforgeValues(s, func(pool []htc.Outcome) int { return sandboxDraw(rng, pool) }, draw)
		if err == nil {
			next.Item.Properties, _ = price.ProjectProperties(p.in.Item, next.Item)
		}
		if ctx.Err() != nil {
			return s, ctx.Err()
		}
		return next, err
	}
	if choice == -1 {
		if a.Offers != 1 || a.Step.Currency == "desecrate" {
			return s, errors.New("choose an offer manually to explore this craft")
		}
		choice = sandboxDraw(rng, a.Outcomes)
		if choice < 0 {
			return s, errors.New("the outcome weights are incomplete")
		}
	}
	if a.Outcomes[choice].P <= 0 || !finite(a.Outcomes[choice].P) {
		return s, errors.New("this roll is unavailable")
	}
	it, err := p.previewValues(a, choice, draw)
	if err != nil {
		return s, err
	}
	it.Properties, _ = price.ProjectProperties(p.in.Item, it)
	read, err := p.in.Engine.Read(it)
	if ctx.Err() != nil {
		return s, ctx.Err()
	}
	expected := len(s.Affixes)
	if a.Outcomes[choice].Removed >= 0 {
		expected--
	}
	if a.Outcomes[choice].Added != nil {
		expected++
	}
	if err != nil || read == nil || read.Craftable() != nil || len(read.Mods) != expected {
		return s, errors.New("could not validate the simulated modifiers")
	}
	return Inspect(it, read), nil
}
