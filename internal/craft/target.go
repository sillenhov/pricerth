package craft

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// A TargetMod is a whole affix. Tiers are the available game tier numbers
// (1 is strongest). A hybrid occupies a single slot.
type TargetMod struct {
	ID, Side, Text string
	Tiers          []int
	TierText       map[int]string
	Current        bool
	CurrentTier    int
	CurrentText    string
	Fractured      bool
}

// Label removes redundant placeholders for simple stats. Keep the
// template where the position of a number is needed to read the effect.
func (m TargetMod) Label() string {
	parts := strings.Split(m.Text, " · ")
	for i, part := range parts {
		for _, prefix := range []string{"+#% to ", "+# to ", "#% ", "# "} {
			if name, ok := strings.CutPrefix(part, prefix); ok && name != "" && !strings.Contains(name, "#") {
				parts[i] = name
				break
			}
		}
	}
	return strings.Join(parts, " · ")
}

// Goal requires these stats on this side at the indicated tier or better.
// Zero accepts any tier. Matching a roll does not preserve its exact numbers.
type Goal struct {
	ID   string
	Tier int
}

// TargetMark is a single, irreversible bench option. Chance uses the
// ordinary same-side distribution as an approximation. Known covers Cost.
type TargetMark struct {
	Name         string
	Cost, Chance float64
	Known        bool
}

type TargetResult struct {
	MarkTarget string
	Marks      []TargetMark
	Strategies []Strategy // permanent or uncertain options outside ordinary route rankings
	Recovery   []Strategy // bounded retries on the same item, outside ordinary route rankings
	Routes     []TargetRoute
	Message    string
	Complete   bool // all goals are already met
	Partial    bool // routes only measure progress towards a longer goal
}

// TargetChoice links an observed outcome to the next numbered action.
type TargetChoice struct {
	When string
	Next int // 1-based position in Steps
}

// StepForecast is conditional on reaching this step. Finish is the chance
// to finish immediately. Success includes later actions on this same item.
// Unassigned probability ends the attempt without meeting all goals.
type StepForecast struct {
	Finish, Success float64
	Loss            float64 // terminal loss of an initially matched tier on this roll
	Branches        []RollBranch
}

type RollBranch struct {
	Condition   string
	Probability float64
	Next        int // 1-based position in Steps
}

// Cost is mean currency spend per attempt, including early stops. MaxCost
// covers the longest branch. Neither includes obtaining or restoring a base.
type TargetRoute struct {
	Estimated   bool
	MeanActions float64
	// Depth counts actions on the longest branch, even when the display
	// has extra numbered rows for mutually exclusive continuations.
	Depth                 int
	Choices               [][]TargetChoice
	Forecast              []StepForecast
	Supplies              []Supply // one currency and optional omen per step
	Steps                 []string
	StepCosts             []float64 // each step, including its omen, when all inputs have prices
	Cost, MaxCost, Chance float64
	Loss                  float64 // chance of losing a goal that already matched before step 1
	Known                 bool
	Notes                 []string
}

// TargetPlanner belongs to a single checked item. The catalogue is immutable.
// Solves share lazily-built continuation states and exchange quotes.
type TargetPlanner struct {
	in             Inputs
	it             *htc.Item
	choices        []targetAction
	pools          []targetAction
	mods           map[string]TargetMod
	requiredGroups map[string][]string
	next           map[transition]*targetState
	quotes         map[string]Use
	lock           chan struct{}
}

type targetAction struct {
	step     htc.Step
	outcomes []htc.Outcome
	assumed  bool
}

type targetState struct {
	mods    []htc.Placed
	actions []targetAction
}

type transition struct {
	removed int
	added   string
	rarity  parser.Rarity
	full    bool // also compare replacements after an annulment
}

func (p *TargetPlanner) Limits() (prefixes, suffixes int) { return p.it.MaxPrefixes, p.it.MaxSuffixes }

func (p *TargetPlanner) Mods() []TargetMod {
	out := make([]TargetMod, 0, len(p.mods))
	for _, m := range p.mods {
		m.Tiers = slices.Clone(m.Tiers)
		m.TierText = maps.Clone(m.TierText)
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b TargetMod) int {
		if a.Side != b.Side {
			return cmp.Compare(a.Side, b.Side)
		}
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Text, b.Text)
	})
	return out
}

func targetID(side, text string) string { return side + "|" + text }

func (p *TargetPlanner) add(side, text string, tier int, ranges [][2]float64, groups []string, current *htc.Placed) {
	id := targetID(side, text)
	m, exists := p.mods[id]
	if !exists {
		m = TargetMod{ID: id, Side: side, Text: strings.ReplaceAll(text, "\n", " · "), TierText: map[int]string{}}
		p.requiredGroups[id] = slices.Clone(groups)
	} else {
		// The same stat may be rolled normally or granted by an essence.
		// Only exclusions shared by every source are unconditional.
		p.requiredGroups[id] = slices.DeleteFunc(p.requiredGroups[id], func(g string) bool { return !slices.Contains(groups, g) })
	}
	if current != nil {
		m.Current = true
		m.CurrentText = strings.Join(current.Lines, " · ")
		m.CurrentTier = current.Tier
		m.Fractured = current.Fractured
	}
	if tier > 0 && !slices.Contains(m.Tiers, tier) {
		m.Tiers = append(m.Tiers, tier)
		slices.Sort(m.Tiers)
		if txt, ok := rangeText(text, ranges); ok {
			m.TierText[tier] = strings.ReplaceAll(txt, "\n", " · ")
		}
	}
	p.mods[id] = m
}

// NewTargetPlanner uses the same item and eligibility checks as ordinary
// advice. A listing price and a trade search are unnecessary.
func NewTargetPlanner(ctx context.Context, in Inputs) (*TargetPlanner, error) {
	p, err := startPlanner(ctx, in)
	if err != nil {
		return nil, err
	}
	it := p.it
	p.choices, err = p.actions(ctx, it)
	if err != nil {
		return nil, err
	}
	for i, m := range it.Mods {
		p.add(m.Side, m.Text, m.Tier, m.Ranges, m.Groups, &it.Mods[i])
	}
	p.pools, err = p.unoccupied(ctx)
	if err != nil {
		return nil, err
	}
	type tierKey struct {
		id   string
		tier int
	}
	seen := map[tierKey]bool{}
	for _, a := range slices.Concat(p.choices, p.pools) {
		for _, o := range a.outcomes {
			if r := o.Added; r != nil {
				key := tierKey{r.ModID, r.Tier}
				if seen[key] {
					continue
				}
				seen[key] = true
				p.add(r.Side, r.Text, r.Tier, r.Ranges, r.Groups, nil)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(p.mods) == 0 {
		return nil, errors.New("No eligible modifiers at this item level.")
	}
	return p, nil
}

func startPlanner(ctx context.Context, in Inputs) (*TargetPlanner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Item == nil || !Offered(in.Item) {
		return nil, errors.New("No modifier crafting for this item.")
	}
	if v, stop := itemGate(in.Item); stop {
		if v.ID == VFinishing {
			return nil, errors.New("Only finishing options are available on this item.")
		}
		return nil, errors.New((renderer{a: &Advice{Verdict: v}}).verdict(nil))
	}
	if in.Engine == nil {
		return nil, errors.New("The crafting engine is unavailable.")
	}
	it, err := in.Engine.Read(in.Item)
	if err != nil || it == nil {
		return nil, errors.New("The crafting engine could not read this base.")
	}
	if v, _, stop := readGate(in.Item, it, classKnown(it)); stop {
		if v.Reason == PlainCopy {
			return nil, errors.New("Use Ctrl+Alt+C to include modifier tiers and sides.")
		}
		return nil, errors.New((renderer{a: &Advice{Verdict: v}}).verdict(nil))
	}
	return &TargetPlanner{it: it, in: in, mods: map[string]TargetMod{}, requiredGroups: map[string][]string{}, next: map[transition]*targetState{}, quotes: map[string]Use{}, lock: make(chan struct{}, 1)}, nil
}

func (p *TargetPlanner) actions(ctx context.Context, it *htc.Item) ([]targetAction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	listed, err := p.in.Engine.Steps(it)
	if err != nil {
		return nil, errors.New("Could not calculate the available crafts.")
	}
	var steps []htc.Step
	if it.Rarity == "rare" {
		groups, _, _ := catalogue(it, listed, nil)
		for _, g := range groups {
			for _, v := range g.vars {
				// A bone offers three choices. Its marginal weights do not give
				// exclusive outcomes for a selected combination of modifiers.
				if v.kind != KindDesecrate {
					steps = append(steps, v.step)
				}
			}
		}
	} else {
		for _, s := range listed {
			if baseActions[s.Currency] != "" && s.Omen != omenLight {
				steps = append(steps, s)
			}
		}
	}
	return p.tables(ctx, it, steps)
}

func (p *TargetPlanner) tables(ctx context.Context, it *htc.Item, steps []htc.Step) ([]targetAction, error) {
	var out []targetAction
	for _, s := range steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if s.Omen == omenLight {
			if idx := factsOf(it).desecratedIdx; idx >= 0 {
				out = append(out, targetAction{step: s, outcomes: []htc.Outcome{{Removed: idx, P: 1}}})
			}
			continue
		}
		d, err := p.in.Engine.Outcomes(it, s)
		if err != nil || d == nil || !d.Exclusive || len(d.Outcomes) == 0 {
			continue
		}
		out = append(out, targetAction{step: s, outcomes: d.Outcomes, assumed: d.Assumed || d.AssumedShare > 0})
	}
	return out, ctx.Err()
}

// Whittling depends on the level of the specific tier rolled. The other
// second steps depend only on the occupied groups, side and item level, so
// one successful tier can represent that family after an identical removal.
func (p *TargetPlanner) continuation(ctx context.Context, step htc.Step, o htc.Outcome, replace bool) (*targetState, error) {
	key := transition{removed: o.Removed, rarity: p.in.Item.Rarity, full: o.Added == nil && replace}
	kind := KindExalt
	if o.Added != nil {
		key.added = o.Added.ModID
	}
	switch step.Currency {
	case "transmute":
		key.rarity = parser.RarityMagic
	case "regal":
		key.rarity = parser.RarityRare
	case "essence", "perfect-essence":
		key.rarity = parser.RarityRare
		kind = KindEssence
	}
	if cached, ok := p.next[key]; ok {
		return cached, nil
	}
	h, _, _, ok := hypothetical(p.in.Item, p.it, kind, o)
	if !ok {
		return nil, nil
	}
	h.Advanced, h.Rarity, h.Note = true, key.rarity, nil
	// A Magic copy includes its affix names. A Rare lookup requires
	// the original base, even after an affix has been removed.
	if p.in.Item.Rarity == parser.RarityMagic && key.rarity == parser.RarityRare {
		h.BaseType = htc.BaseName(p.in.Item)
	}
	it, err := p.in.Engine.Read(h)
	if err != nil || it == nil || it.BaseID != p.it.BaseID || it.Craftable() != nil {
		return nil, ctx.Err()
	}
	var actions []targetAction
	if o.Added == nil && key.rarity == parser.RarityRare && !key.full {
		steps := slices.Clone(exaltSteps)
		// Removing one modifier cannot open a previously unavailable
		// removal side. Re-evaluate the legal annuls on what remains.
		for _, a := range p.choices {
			if a.step.Currency == "annul" {
				steps = append(steps, a.step)
			}
		}
		f := factsOf(it)
		if !f.prefixFull && !f.suffixFull {
			for _, s := range exaltSteps {
				for i, omen := range exaltOmens {
					s.Omen = omen
					s.OmenName = []string{"Omen of Sinistral Exaltation", "Omen of Dextral Exaltation"}[i]
					steps = append(steps, s)
				}
			}
		}
		actions, err = p.tables(ctx, it, steps)
	} else {
		actions, err = p.actions(ctx, it)
	}
	if err != nil {
		return nil, err
	}
	actions = slices.DeleteFunc(actions, func(a targetAction) bool { return a.step.Omen == omenWhittling })
	state := &targetState{mods: it.Mods, actions: actions}
	p.next[key] = state
	return state, nil
}

// Include the fixed stat and range when every outcome adds that roll.
// A guaranteed addition can still be paired with a random removal.
func (a targetAction) instruction() string {
	title := targetStepName(a.step)
	if len(a.outcomes) == 0 || a.outcomes[0].Added == nil {
		return title
	}
	roll := a.outcomes[0].Added
	for _, o := range a.outcomes[1:] {
		if o.Added == nil || roll.Text != o.Added.Text || !slices.Equal(roll.Ranges, o.Added.Ranges) {
			return title
		}
	}
	if text, ok := rangeText(roll.Text, roll.Ranges); ok {
		title += "\nAdds " + oneLine(text)
	}
	return title
}

func targetStepName(s htc.Step) string {
	if s.OmenName != "" {
		return fmt.Sprintf("Activate %s, then use %s", s.OmenName, s.Name)
	}
	return s.Name
}
