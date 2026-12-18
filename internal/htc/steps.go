package htc

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// Step is one use of one currency, with at most one omen.
type Step struct {
	// Currency is "transmute", "augment", "regal", "exalt", "chaos", "annul", "essence",
	// "perfect-essence" or "desecrate".
	Currency string
	// Strength is "", "greater" or "perfect" for the orbs sold at three strengths (transmute, augment,
	// regal, exalt, chaos); "lesser", "normal" or "greater" for a regular essence (its level);
	// "gnawed", "preserved" or "ancient" for a desecration's bone; "" otherwise.
	Strength string
	// Omen is "" or upstream's omen id: "OmenofSinistralExaltation", "OmenofWhittling", "OmenofLight",
	// "OmenofSinistralNecromancy", "OmenoftheLiege", …
	Omen string
	// Variant is the engine's id of which one: the modifier id an essence or perfect essence adds, or
	// the bone a desecration consumes ("jawbone", "rib", "collarbone"). "" otherwise.
	Variant string

	Name     string // as the game prints it: "Greater Exalted Orb", "Essence of Hysteria", "Gnawed Rib"
	OmenName string // as the game prints it: "Omen of Sinistral Exaltation"; "" without an omen
}

type stepKey struct{ currency, strength, omen, variant string }

func (s Step) key() stepKey { return stepKey{s.Currency, s.Strength, s.Omen, s.Variant} }

func (s Step) String() string {
	parts := []string{s.Currency}
	for _, p := range []string{s.Strength, s.Variant, s.Omen} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "/")
}

// Outcome is one way a step can turn out: one (removed modifier, added modifier, tier).
type Outcome struct {
	// P is the engine's chance of this outcome. For an Exclusive step: the chance the step ends in
	// exactly this outcome. For a desecration: the chance that ONE draw of the bone is this
	// modifier at this tier (the bone offers Distribution.Offers draws).
	P       float64
	Removed int   // index in Item.Mods of the modifier removed; -1 when the step removes nothing
	Added   *Roll // nil when the step adds nothing
}

// Roll is a modifier a step adds, at one tier. Its slices are the caller's own.
type Roll struct {
	ModID, Family, Side, Source string
	Groups                      []string // exclusion groups, as the engine decides exclusion
	// Text is upstream's template: "+#% to Fire Resistance", "\n" between the lines of a hybrid.
	// Ranges are the tier's ranges as upstream has them, in order. They are not always one per "#":
	// for some modifiers upstream bakes a number into the template ("Adds 1 to # Lightning damage to
	// Attacks" with ranges [[1,4],[60,71]]); see the rendering test in data_test.go.
	Text   string
	Ranges [][2]float64
	// Tier and TierName are the game's: the tier's number (1 = best) and name. For a modifier an
	// Essence, Perfect Essence or Alloy adds (Essence is set) they are those of the one ordinary
	// modifier of the base with the same side, template and ranges, which the game names a crafted
	// modifier after ("Razor-sharp", 3); when there is no such modifier, or more than one, the game's
	// tier is not known: Tier is 0 and TierName "". For a Perfect Essence the rule rests on one pair:
	// live trade data lists Perfect Essence of Hysteria's ring modifier as "of Euphoria" (Tier: 2) on six
	// rings (testdata/hysteria-evidence.json), and Hysteria's 13 other pairs with a twin are inferred
	// from it.
	Tier     int
	TierName string
	// Essence is the essence or alloy whose modifier this is, as the game names it ("Greater Essence
	// of Abrasion", "Essence of Hysteria"); "" for every other modifier.
	Essence   string
	ItemLevel int // the tier's level requirement
	// Assumed: this tier's weight is not published — inferred or a placeholder in upstream's data
	// (WeightSource says which), or the desecrated pool's 2,500, which upstream measured from offers
	// and the data does not tag.
	Assumed      bool
	WeightSource string
}

// Distribution is what one step does to one item.
type Distribution struct {
	Step     Step
	Outcomes []Outcome // most likely first
	// Exclusive: exactly one outcome happens, and the P sum to 1 (within 1e-9). False for a
	// desecration, whose P are one draw's (they also sum to 1) and which offers Offers draws.
	Exclusive bool
	Offers    int // draws a bone offers (3); 0 for every other step
	// Assumed: some tier or modifier in the denominator of this step's draws has an inferred or
	// placeholder weight. The denominator is the tiers eligible after side, floor, item level and
	// family exclusion, which are exactly the added tiers of the outcomes. Always true for a
	// desecration; false for a step with no weighted draw (annulment, essences). It is the any-at-all
	// flag: AssumedShare is the measure, and Assumed is AssumedShare > 0 (true for a desecration).
	Assumed bool
	// AssumedShare estimates how much of this step's draw rests on weights that are not published,
	// from 0 (none) to 1 (all of it). A desecration: 1 (the desecrated pool's weights are all
	// assumed). A step with no weighted draw (annulment, essences): 0. Otherwise, for each modifier r
	// the step removes (one r, "nothing", for a step that only adds), over the outcomes that remove r
	// and add a modifier:
	//   - I_r is the summed P of those whose added tier's weight is inferred, over their summed P;
	//   - K_r of the N_r distinct modifiers they add have a placeholder weight on some tier (the data
	//     carries 1, which says nothing), each counted as weighing what an average modifier of that
	//     draw weighs: K_r/N_r of it;
	//   - share_r = 1 − (1 − K_r/N_r) × (1 − I_r); 0 when no outcome that removes r adds anything.
	//
	// AssumedShare = Σ_r P_r × share_r / Σ_r P_r, where P_r is the summed P of the outcomes that
	// remove r (a Chaos Orb's chance of removing r). For a step that only adds it is share_r itself.
	AssumedShare float64
	Note         string // what P means for this step, and the assumptions about engine behavior
}

var (
	// ErrNoEffect is returned (wrapped in a *StepError) for a step the engine gives no outcome on
	// this item: every outcome has probability 0.
	ErrNoEffect = errors.New("htc: the step does nothing to this item")
	// ErrInconsistent is returned (wrapped in a *StepError) when the engine's table for a step fails
	// a check every table must pass — an Exclusive table that does not sum to 1, for one — or could
	// not be built at all (the engine or the glue threw). The step is withheld rather than shown with
	// wrong odds.
	ErrInconsistent = errors.New("htc: the engine's outcomes for this step fail a consistency check")
	// ErrUnknownStep is returned (wrapped in a *StepError) by Outcomes for a step that is not one of
	// the item's: a currency, strength, omen or variant the engine is not asked about on this item
	// (a Transmutation on a Rare, an omen the currency does not take, an essence of another base).
	ErrUnknownStep = errors.New("htc: not a step of this item")
)

// StepError says why a step has no outcome table.
type StepError struct {
	Step   Step
	Reason string
	err    error
}

func (e *StepError) Error() string { return fmt.Sprintf("htc: %s: %s", e.Step, e.Reason) }
func (e *StepError) Unwrap() error { return e.err }

// Steps lists the steps the engine evaluates on the item that pass every check: a step is listed
// exactly when Outcomes returns a table for it. A refused item (see Craftable) returns its
// *RefusalError.
//
// Every step is evaluated in one call into the interpreter, under the Engine's budget (DefaultBudget).
// When that call runs out of time or fails, each step is evaluated on its own under StepBudget, the
// cheapest kinds first (annulments, essences, the orbs that add a modifier, Chaos Orbs, desecrations),
// until twice the budget has been spent on the item — counting only the time the item's own calls hold
// the interpreter, not the time they wait for another's (so under concurrent use the wall time can be
// longer; see SetBudget). A step that runs out of time, or that the
// time left does not reach, is withheld with ErrTimeout; one whose call fails in any other way, with
// ErrInconsistent; the others are listed, in catalogue order as always. The result is kept with the
// Item.
func (e *Engine) Steps(it *Item) ([]Step, error) {
	listed, _, err := e.survey(it)
	return listed, err
}

// Withheld returns, for every step the engine evaluates on the item but Steps does not list, why
// (for --debug and for a "took too long" row): a *StepError wrapping ErrNoEffect, ErrInconsistent or
// ErrTimeout.
func (e *Engine) Withheld(it *Item) ([]*StepError, error) {
	_, withheld, err := e.survey(it)
	return withheld, err
}

// Exaltations validates the same tables as Steps for one currency. Keep
// this subset private to the call so a later plan still sees all crafts.
func (e *Engine) Exaltations(it *Item) ([]Distribution, error) {
	if err := it.Craftable(); err != nil {
		return nil, err
	}
	raw, _, err := e.callTimed(e.budgets().batch, "htcAll", string(it.state), "exalt")
	if err != nil {
		return nil, err
	}
	resp, err := decodeResponse("htcAll", raw)
	if err != nil {
		return nil, err
	}
	var local outcomeCache
	tables := local.fillLocked(resp)
	var out []Distribution
	for _, key := range tables.order {
		dist, err := it.build(tables.all[key], tables.mods)
		if err != nil {
			var withheld *StepError
			if !errors.As(err, &withheld) {
				return nil, err
			}
			continue
		}
		if dist.Step.Currency == "exalt" {
			out = append(out, *dist)
		}
	}
	return out, nil
}

func (e *Engine) survey(it *Item) ([]Step, []*StepError, error) {
	if err := it.Craftable(); err != nil {
		return nil, nil, err
	}
	c, err := e.allSteps(it)
	if err != nil {
		return nil, nil, err
	}
	var listed []Step
	var withheld []*StepError
	for _, k := range c.order {
		r := c.all[k]
		if _, err := it.build(r, c.mods); err != nil {
			var se *StepError
			if !errors.As(err, &se) {
				return nil, nil, err
			}
			withheld = append(withheld, se)
			continue
		}
		listed = append(listed, r.step())
	}
	return listed, withheld, nil
}

// Outcomes returns what one use of the step does to the item, every number the engine's. Before it
// is returned the table is checked against rules that are the engine's own or what the step
// promises; a table that breaks one is withheld, the rule named in the reason. Each P is in (0, 1];
// the P sum to 1 within 1e-9 (for a desecration the P of one draw); nothing removed is fractured; a
// sided omen adds or removes only on its side; a desecration offers 3 draws and every other step is
// Exclusive; and nothing added needs a higher item level than the item's, shares an exclusion group
// with what stays on the item, or lands on a full side.
//
// Every error about the step is a *StepError: ErrInconsistent for a table that fails a check or could
// not be built, ErrNoEffect for a step with no outcome, ErrUnknownStep for a step that is not one of
// the item's (one Steps would never list), ErrTimeout for a step that ran out of time (in Steps, or in
// this call when Steps has not run on the item).
func (e *Engine) Outcomes(it *Item, s Step) (*Distribution, error) {
	if err := it.Craftable(); err != nil {
		return nil, err
	}
	if c, ok := it.cache.get(); ok {
		r, ok := c.all[s.key()]
		if !ok {
			return nil, &StepError{Step: s, Reason: "not a step of this item", err: ErrUnknownStep}
		}
		return it.build(r, c.mods)
	}
	asked := stepJSON{Currency: s.Currency, Strength: s.Strength, Omen: s.Omen, Variant: s.Variant, Name: s.Name, OmenName: s.OmenName}
	t, mods, _ := e.oneStep(it, asked, e.budgets().batch)
	return it.build(&t, (&responseJSON{Mods: mods}).dict())
}

// tables is every step's table for one item, in catalogue order, with the modifiers they name.
type tables struct {
	mods  map[string]*modJSON
	all   map[stepKey]*tableJSON
	order []stepKey
}

// outcomeCache holds the tables Steps computed, so Outcomes on a listed step does not recompute.
type outcomeCache struct {
	mu sync.Mutex
	t  tables
	ok bool
}

func (c *outcomeCache) get() (*tables, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return &c.t, c.ok
}

// allSteps evaluates every step of the item once (see Steps) and keeps the tables for Outcomes.
func (e *Engine) allSteps(it *Item) (*tables, error) {
	c := it.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ok {
		return &c.t, nil
	}
	b := e.budgets()
	out, used, err := e.callTimed(b.batch, "htcAll", string(it.state))
	var resp *responseJSON
	if err == nil {
		resp, err = decodeResponse("htcAll", out)
	}
	if err != nil {
		// Out of time, or failed as a whole: one step at a time, where a failure costs that step alone.
		batchErr := err
		if resp, err = e.stepByStep(it, b, used); err != nil {
			return nil, fmt.Errorf("%w (after htcAll failed: %v)", err, batchErr)
		}
	}
	return c.fillLocked(resp), nil
}

// fillLocked keeps every step's table. A step answered twice keeps its first place and gets a table
// that says so: which answer is right is not known, so it is withheld (ErrInconsistent). c.mu must be
// held.
func (c *outcomeCache) fillLocked(resp *responseJSON) *tables {
	t := tables{mods: resp.dict(), all: make(map[stepKey]*tableJSON, len(resp.Steps))}
	for i := range resp.Steps {
		r := &resp.Steps[i]
		k := r.Step.key()
		if _, dup := t.all[k]; dup {
			t.all[k] = &tableJSON{Step: r.Step, Error: "the engine answered twice for this step"}
			continue
		}
		t.all[k] = r
		t.order = append(t.order, k)
	}
	c.t, c.ok = t, true
	return &c.t
}

// stepByStep evaluates the item's steps one call at a time, each under the step budget, until the
// item's total budget is spent; used is what the item has spent already. Only the time a call holds
// the interpreter counts, so waiting for another item's call costs this item nothing. The steps run
// cheapest kind first (fallbackRank), so the total runs out on the dear ones; the tables still come
// back in catalogue order. A step that runs out of time, or is not reached, gets a table that says
// so; one that fails in any other way, a table with the error (withheld as ErrInconsistent) — the
// other steps stand.
func (e *Engine) stepByStep(it *Item, b budgets, used time.Duration) (*responseJSON, error) {
	left := func() time.Duration { return b.total - used }
	out, held, err := e.callTimed(min(b.step, max(left(), 0)), "htcCatalogue", string(it.state))
	used += held
	if err != nil {
		return nil, err
	}
	var cat struct {
		Steps []stepJSON `json:"steps"`
	}
	if err := json.Unmarshal([]byte(out), &cat); err != nil {
		return nil, fmt.Errorf("htc: htcCatalogue: %w", err)
	}
	order := make([]int, len(cat.Steps))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		return fallbackRank(cat.Steps[i].Currency) - fallbackRank(cat.Steps[j].Currency)
	})
	resp := &responseJSON{Steps: make([]tableJSON, len(cat.Steps))}
	for _, i := range order {
		s := cat.Steps[i]
		budget := min(b.step, left())
		if budget <= 0 {
			resp.Steps[i] = tableJSON{Step: s, timeout: fmt.Sprintf("not reached: the %v for this item ran out", b.total)}
			continue
		}
		t, mods, held := e.oneStep(it, s, budget)
		used += held
		if t.Unknown != "" { // the catalogue lists it: an answer that contradicts the catalogue is an error
			t = tableJSON{Step: s, Error: "htcCatalogue lists it, and htcOutcomes says: " + t.Unknown}
		}
		resp.Mods = append(resp.Mods, mods...)
		resp.Steps[i] = t
	}
	return resp, nil
}

// fallbackRank orders the step-by-step fallback: annulments, essences, the orbs that add one
// modifier, Chaos Orbs, then desecrations — roughly cheapest to evaluate first; catalogue order
// within a kind.
func fallbackRank(currency string) int {
	switch currency {
	case "annul":
		return 0
	case "essence", "perfect-essence":
		return 1
	case "transmute", "augment", "regal", "exalt":
		return 2
	case "chaos":
		return 3
	}
	return 4 // "desecrate"
}

// oneStep evaluates one step in a call of its own (htcOutcomes) under budget. Whatever goes wrong
// comes back as the step's table: one that ran out of time, or one with the error, which build
// withholds as ErrInconsistent. held is how long the call held the interpreter.
func (e *Engine) oneStep(it *Item, s stepJSON, budget time.Duration) (t tableJSON, mods []modJSON, held time.Duration) {
	failed := func(format string, args ...any) (tableJSON, []modJSON, time.Duration) {
		return tableJSON{Step: s, Error: fmt.Sprintf(format, args...)}, nil, held
	}
	arg, err := json.Marshal(map[string]string{"currency": s.Currency, "strength": s.Strength, "omen": s.Omen, "variant": s.Variant})
	if err != nil {
		return failed("%v", err)
	}
	out, held, err := e.callTimed(budget, "htcOutcomes", string(it.state), string(arg))
	switch {
	case errors.Is(err, ErrTimeout):
		return tableJSON{Step: s, timeout: fmt.Sprintf("took longer than %v", budget)}, nil, held
	case err != nil:
		return failed("%v", err)
	}
	one, err := decodeResponse("htcOutcomes", out)
	if err != nil {
		return failed("%v", err)
	}
	if len(one.Steps) != 1 {
		return failed("htcOutcomes answered %d tables, not one", len(one.Steps))
	}
	if got := one.Steps[0].step(); got.key() != s.key() {
		return failed("htcOutcomes answered for %s", got)
	}
	return one.Steps[0], one.Mods, held
}

// responseJSON is what htcAll and htcOutcomes return: tables, and the modifiers their rows name.
type responseJSON struct {
	Mods  []modJSON   `json:"mods"`
	Steps []tableJSON `json:"steps"`
}

func decodeResponse(fn, raw string) (*responseJSON, error) {
	var r responseJSON
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return nil, fmt.Errorf("htc: %s: %w", fn, err)
	}
	return &r, nil
}

func (r *responseJSON) dict() map[string]*modJSON {
	m := make(map[string]*modJSON, len(r.Mods))
	for i := range r.Mods {
		m[r.Mods[i].ModID] = &r.Mods[i]
	}
	return m
}

type stepJSON struct {
	Currency string `json:"currency"`
	Strength string `json:"strength"`
	Omen     string `json:"omen"`
	Variant  string `json:"variant"`
	Name     string `json:"name"`
	OmenName string `json:"omenName"`
}

func (s stepJSON) key() stepKey { return stepKey{s.Currency, s.Strength, s.Omen, s.Variant} }

// tableJSON is one step's table as glue.js returns it.
type tableJSON struct {
	Step      stepJSON  `json:"step"`
	Exclusive bool      `json:"exclusive"`
	Offers    int       `json:"offers"`
	Note      string    `json:"note"`
	Outcomes  []rowJSON `json:"outcomes"`
	Error     string    `json:"error"`   // the engine or the glue threw building this table
	Unknown   string    `json:"unknown"` // not a step of the item
	timeout   string    // set on the Go side: the step ran out of time, or was not reached
}

// rowJSON is one outcome row: [P, removed modifier's index in Item.Mods (-1 for none), added
// modifier's id ("" for none), added tier's index (-1 for none)].
type rowJSON struct {
	P       float64
	Removed int
	Added   string
	Tier    int
}

func (r *rowJSON) UnmarshalJSON(b []byte) error {
	var a []json.RawMessage
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if len(a) != 4 {
		return fmt.Errorf("an outcome row has %d fields, not 4", len(a))
	}
	for i, dst := range []any{&r.P, &r.Removed, &r.Added, &r.Tier} {
		if err := json.Unmarshal(a[i], dst); err != nil {
			return fmt.Errorf("outcome row field %d: %w", i, err)
		}
	}
	return nil
}

type modJSON struct {
	ModID   string   `json:"modId"`
	Family  string   `json:"family"`
	Groups  []string `json:"groups"`
	Side    string   `json:"side"`
	Source  string   `json:"source"`
	Text    string   `json:"text"`
	Assumed bool     `json:"assumed"`
	Tiers   []struct {
		Name         string       `json:"name"`
		Ilvl         int          `json:"ilvl"`
		Ranges       [][2]float64 `json:"ranges"`
		WeightSource string       `json:"weightSource"`
		GameName     string       `json:"gameName"`
		GameTier     int          `json:"gameTier"`
		Essence      string       `json:"essence"`
	} `json:"tiers"`
}

func (r *tableJSON) step() Step {
	s := r.Step
	return Step{Currency: s.Currency, Strength: s.Strength, Omen: s.Omen, Variant: s.Variant, Name: s.Name, OmenName: s.OmenName}
}

// weighted says whether a currency's adds are weighted draws (whose denominators can be assumed).
func weighted(currency string) bool {
	switch currency {
	case "transmute", "augment", "regal", "exalt", "chaos", "desecrate":
		return true
	}
	return false
}

// build turns a table into a Distribution for this item and checks it. The Distribution and every
// slice in it are new: nothing handed out is shared with the cache.
func (it *Item) build(r *tableJSON, mods map[string]*modJSON) (*Distribution, error) {
	s := r.step()
	fail := func(sentinel error, format string, args ...any) (*Distribution, error) {
		return nil, &StepError{Step: s, Reason: fmt.Sprintf(format, args...), err: sentinel}
	}
	switch {
	case r.timeout != "":
		return fail(ErrTimeout, "%s", r.timeout)
	case r.Unknown != "":
		return fail(ErrUnknownStep, "%s", r.Unknown)
	case r.Error != "":
		return fail(ErrInconsistent, "the engine could not evaluate it: %s", r.Error)
	}
	d := &Distribution{Step: s, Exclusive: r.Exclusive, Offers: r.Offers, Note: r.Note, Assumed: s.Currency == "desecrate"}
	kinds := make([]weightKind, 0, len(r.Outcomes)) // each outcome's, in d.Outcomes' order before sorting
	for _, row := range r.Outcomes {
		o := Outcome{P: row.P, Removed: row.Removed}
		if row.Removed < -1 || row.Removed >= len(it.r.mods) {
			return fail(ErrInconsistent, "removes modifier %d of an item with %d", row.Removed, len(it.r.mods))
		}
		if row.Added == "" {
			if row.Tier != -1 {
				return fail(ErrInconsistent, "adds nothing at tier index %d", row.Tier)
			}
			d.Outcomes = append(d.Outcomes, o)
			kinds = append(kinds, weightPublished)
			continue
		}
		am := mods[row.Added]
		if am == nil {
			return fail(ErrInconsistent, "adds %s, which the engine does not describe", row.Added)
		}
		if row.Tier < 0 || row.Tier >= len(am.Tiers) {
			return fail(ErrInconsistent, "%s has no tier index %d", am.ModID, row.Tier)
		}
		t := am.Tiers[row.Tier]
		o.Added = &Roll{
			ModID: am.ModID, Family: am.Family, Groups: slices.Clone(am.Groups), Side: am.Side, Source: am.Source, Text: am.Text,
			Ranges: slices.Clone(t.Ranges), Tier: t.GameTier, TierName: t.GameName, Essence: t.Essence, ItemLevel: t.Ilvl,
			Assumed: am.Assumed || t.WeightSource != "" || am.Source == "desecrated", WeightSource: t.WeightSource,
		}
		if weighted(s.Currency) && o.Added.Assumed {
			d.Assumed = true
		}
		d.Outcomes = append(d.Outcomes, o)
		kinds = append(kinds, weightKindOf(am, t.WeightSource))
	}
	d.AssumedShare = assumedShare(s.Currency, d.Outcomes, kinds)
	if len(d.Outcomes) == 0 {
		return fail(ErrNoEffect, "the engine gives every outcome probability 0 on this item")
	}
	if err := it.check(d); err != nil {
		return fail(ErrInconsistent, "%v", err)
	}
	slices.SortStableFunc(d.Outcomes, compareOutcomes)
	return d, nil
}

// weightKind is where an added tier's weight comes from.
type weightKind int

const (
	weightPublished   weightKind = iota // poe2db's DropChance (or a step that adds nothing)
	weightInferred                      // inferred by upstream from another base or patch (weightSource "inferred:…")
	weightPlaceholder                   // a placeholder: the data carries 1 (weightSource "placeholder:…")
)

// weightKindOf classifies an added tier: its weightSource when it has one ("placeholder…", else
// inferred: "inferred…", and any other source, which the 1.0 data does not have); else inferred when
// upstream marks the modifier's weights assumed, or the modifier is from the desecrated pool (whose
// 2,500 upstream assumes); else published. Exactly the tiers Roll.Assumed marks are not published.
func weightKindOf(m *modJSON, source string) weightKind {
	switch {
	case strings.HasPrefix(source, "placeholder"):
		return weightPlaceholder
	case source != "" || m.Assumed || m.Source == "desecrated":
		return weightInferred
	}
	return weightPublished
}

// assumedShare is Distribution.AssumedShare (its comment states the definition). kinds[i] is
// outs[i]'s added tier's weightKind. Each share_r lies in [0, 1] (K_r ≤ N_r, and the inferred P is
// a part of the summed P), so their P-weighted mean does too; nothing is clamped.
func assumedShare(currency string, outs []Outcome, kinds []weightKind) float64 {
	switch {
	case currency == "desecrate":
		return 1
	case !weighted(currency):
		return 0
	}
	type draw struct {
		p, adds, inferred  float64 // P_r; summed P of the outcomes that add, and of those inferred
		added, placeholder map[string]bool
	}
	var order []int // removed indices in first-seen order, so the sums below run in a fixed order
	draws := map[int]*draw{}
	for i, o := range outs {
		d := draws[o.Removed]
		if d == nil {
			d = &draw{added: map[string]bool{}, placeholder: map[string]bool{}}
			draws[o.Removed] = d
			order = append(order, o.Removed)
		}
		d.p += o.P
		if o.Added == nil {
			continue
		}
		d.adds += o.P
		d.added[o.Added.ModID] = true
		switch kinds[i] {
		case weightInferred:
			d.inferred += o.P
		case weightPlaceholder:
			d.placeholder[o.Added.ModID] = true
		}
	}
	var weightedShares, total float64
	for _, r := range order {
		d := draws[r]
		total += d.p
		if len(d.added) == 0 || d.adds <= 0 {
			continue // this removal draws nothing: no weight rests on it
		}
		share := 1 - (1-float64(len(d.placeholder))/float64(len(d.added)))*(1-d.inferred/d.adds)
		weightedShares += d.p * share
	}
	if total <= 0 {
		return 0
	}
	return weightedShares / total
}

func compareOutcomes(a, b Outcome) int {
	if a.P != b.P {
		if a.P > b.P {
			return -1
		}
		return 1
	}
	if a.Removed != b.Removed {
		return a.Removed - b.Removed
	}
	var aa, ba string
	var al, bl int
	if a.Added != nil {
		aa, al = a.Added.ModID, a.Added.ItemLevel
	}
	if b.Added != nil {
		ba, bl = b.Added.ModID, b.Added.ItemLevel
	}
	if c := strings.Compare(aa, ba); c != 0 {
		return c
	}
	return al - bl
}

// sideCap is how many modifiers a side may hold after the step: a step that leaves the item Magic
// allows one; every other leaves it Rare, with the item's own limits.
func (it *Item) sideCap(currency, side string) int {
	if currency == "transmute" || currency == "augment" {
		return 1
	}
	if side == "prefix" {
		return it.r.maxPrefixes
	}
	return it.r.maxSuffixes
}

// The rules check holds every table to. Each is the engine's own rule or what the step itself
// promises; a table that breaks one is withheld, and the reason names the rule.
const (
	ruleProbability = "each P in (0, 1]"
	ruleSum         = "P sum to 1"
	ruleFractured   = "a fractured modifier stays"
	ruleItemLevel   = "item level"
	ruleGroup       = "one modifier per exclusion group"
	ruleFullSide    = "room on the side"
	ruleOmenSide    = "the omen's side"
	ruleShape       = "the step's kind"
)

// desecrationOffers is how many draws a bone offers (upstream's DESECRATION_OFFER_COUNT).
const desecrationOffers = 3

// omenSides is what a sided omen promises: the side its step adds to, or removes from.
var omenSides = map[string]struct{ adds, removes string }{
	"OmenofSinistralExaltation":      {adds: "prefix"},
	"OmenofDextralExaltation":        {adds: "suffix"},
	"OmenofSinistralNecromancy":      {adds: "prefix"},
	"OmenofDextralNecromancy":        {adds: "suffix"},
	"OmenofSinistralErasure":         {removes: "prefix"},
	"OmenofDextralErasure":           {removes: "suffix"},
	"OmenofSinistralAnnulment":       {removes: "prefix"},
	"OmenofDextralAnnulment":         {removes: "suffix"},
	"OmenofSinistralCrystallisation": {removes: "prefix"},
	"OmenofDextralCrystallisation":   {removes: "suffix"},
}

func broken(rule, format string, args ...any) error {
	return fmt.Errorf("breaks the rule %q: %s", rule, fmt.Sprintf(format, args...))
}

// check holds a table to the rules every outcome table must obey, against the item as it was read
// (an unexported copy, whatever the caller does to Item.Mods).
func (it *Item) check(d *Distribution) error {
	mods := it.r.mods
	desecration := d.Step.Currency == "desecrate"
	if desecration && (d.Exclusive || d.Offers != desecrationOffers) {
		return broken(ruleShape, "a desecration offers %d draws of one modifier each; this table is exclusive %v with %d offers", desecrationOffers, d.Exclusive, d.Offers)
	}
	if !desecration && (!d.Exclusive || d.Offers != 0) {
		return broken(ruleShape, "a %s ends in exactly one outcome; this table is exclusive %v with %d offers", d.Step.Currency, d.Exclusive, d.Offers)
	}
	promise := omenSides[d.Step.Omen]
	var sum float64
	for _, o := range d.Outcomes {
		if math.IsNaN(o.P) || !(o.P > 0) || o.P > 1+1e-12 {
			return broken(ruleProbability, "an outcome has probability %v", o.P)
		}
		sum += o.P
		stays := mods
		if o.Removed >= 0 {
			removed := mods[o.Removed]
			if removed.Fractured {
				return broken(ruleFractured, "removes the fractured %s", removed.ModID)
			}
			if promise.removes != "" && removed.Side != promise.removes {
				return broken(ruleOmenSide, "%s removes only a %s, and this outcome removes the %s %s", d.Step.OmenName, promise.removes, removed.Side, removed.ModID)
			}
			stays = slices.Delete(slices.Clone(mods), o.Removed, o.Removed+1)
		}
		a := o.Added
		if a == nil {
			continue
		}
		if promise.adds != "" && a.Side != promise.adds {
			return broken(ruleOmenSide, "%s adds only a %s, and this outcome adds the %s %s", d.Step.OmenName, promise.adds, a.Side, a.ModID)
		}
		if a.ItemLevel > it.r.level {
			return broken(ruleItemLevel, "adds %s at a tier that needs item level %d, on an item of level %d", a.ModID, a.ItemLevel, it.r.level)
		}
		onSide := 0
		for _, p := range stays {
			if p.Side == a.Side {
				onSide++
			}
			for _, g := range a.Groups {
				if slices.Contains(p.Groups, g) {
					return broken(ruleGroup, "adds %s beside %s, which shares its group %q", a.ModID, p.ModID, g)
				}
			}
		}
		if onSide >= it.sideCap(d.Step.Currency, a.Side) {
			return broken(ruleFullSide, "adds the %s %s to a side that holds %d already", a.Side, a.ModID, onSide)
		}
	}
	if math.Abs(sum-1) > 1e-9 {
		what := "outcomes"
		if desecration {
			what = "single-draw chances"
		}
		return broken(ruleSum, "its %s sum to %.12g, not 1: the engine leaves part of the step undefined", what, sum)
	}
	return nil
}
