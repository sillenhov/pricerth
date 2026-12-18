package ui

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

// TargetsFunc loads the current item's modifier pool on demand. Searching
// the pool is local, independent of the market and of the profit advisor.
type TargetsFunc func(context.Context, *price.Result) (TargetBackend, error)

type TargetBackend interface {
	Mods() []craft.TargetMod
	Limits() (prefixes, suffixes int)
	SolveWith(context.Context, []craft.Goal, []string, []string) (craft.TargetResult, error)
}

type targetState struct {
	searchSide                 string
	previewTab                 string
	outcomeBudget              float64
	rules                      craft.Constraints
	chosenRoute                *craft.TargetRoute
	keep, remove               []string
	allowLoss                  bool
	preferOdds                 bool
	compareEstimates, showRisk bool
	path                       []int // positions of the chosen outcomes, one per decision
	choiceStart                int
	backend                    TargetBackend
	mods                       []craft.TargetMod
	goals                      []craft.Goal
	query                      string
	editing                    string
	result                     craft.TargetResult
	loading, solving           bool
	problem                    string
	generation                 int
}

func (s *targetState) mod(id string) craft.TargetMod {
	for _, m := range s.mods {
		if m.ID == id {
			return m
		}
	}
	return craft.TargetMod{}
}

func (s *targetState) chosen(id string) (int, bool) {
	for _, g := range s.goals {
		if g.ID == id {
			return g.Tier, true
		}
	}
	return 0, false
}

func (s *targetState) slots(side string) (used, limit int) {
	if s.backend == nil {
		return
	}
	p, q := s.backend.Limits()
	limit = p
	if side == "suffix" {
		limit = q
	}
	for _, m := range s.mods {
		if m.Side == side && (m.Fractured || slices.Contains(s.keep, m.ID)) {
			used++
		}
	}
	for _, g := range s.goals {
		if s.mod(g.ID).Side == side {
			used++
		}
	}
	return
}

func (s *targetState) intent(id string) string {
	switch {
	case slices.Contains(s.keep, id):
		return "Keep"
	case slices.Contains(s.remove, id):
		return "Remove"
	}
	if _, ok := s.chosen(id); ok {
		return "Add"
	}
	return ""
}

func (s *targetState) selectedCount() int {
	return len(s.goals) + len(s.keep) + len(s.remove) + ruleCount(s.rules)
}

func (s *targetState) reset() {
	s.searchSide = ""
	s.outcomeBudget = 0
	s.startOver()
	s.rules = craft.Constraints{}
	s.goals = nil
	s.keep = nil
	s.remove = nil
	s.allowLoss = false
	s.editing = ""
	s.query = ""
}

// One intent per whole modifier. A removal takes no slot in the final
// item. Keep is stronger than asking for a matching roll of the same tier.
func (s *targetState) setIntent(id, action string) bool {
	m := s.mod(id)
	if m.ID == "" || m.Fractured {
		return false
	}
	old := s.intent(id)
	if action == old {
		action = ""
	}
	switch action {
	case "Keep", "Remove":
		if !m.Current {
			return false
		}
	case "Add":
		if old == "Keep" {
			return false // the player must explicitly release an exact lock
		}
	case "":
	default:
		return false
	}
	if (action == "Keep" || action == "Add") && old != "Keep" && old != "Add" {
		if n, limit := s.slots(m.Side); n >= limit {
			return false
		}
	}
	delete(s.rules.Minimum, id)
	s.editing = ""
	s.allowLoss = false
	s.goals = slices.DeleteFunc(s.goals, func(g craft.Goal) bool { return g.ID == id })
	s.keep = slices.DeleteFunc(s.keep, func(key string) bool { return key == id })
	s.remove = slices.DeleteFunc(s.remove, func(key string) bool { return key == id })
	switch action {
	case "Keep":
		s.keep = append(s.keep, id)
	case "Remove":
		s.remove = append(s.remove, id)
	case "Add":
		s.goals = append(s.goals, craft.Goal{ID: id})
	}
	return true
}

func (s *targetState) toggle(id string) bool {
	if s.intent(id) != "" {
		return s.setIntent(id, "")
	}
	if s.mod(id).Current {
		return s.setIntent(id, "Keep")
	}
	return s.setIntent(id, "Add")
}

func (s *targetState) setTier(id string, tier int) bool {
	m := s.mod(id)
	if m.ID == "" || m.Fractured || tier < 0 || tier != 0 && !slices.Contains(m.Tiers, tier) {
		return false
	}
	if _, ok := s.chosen(id); !ok && !s.setIntent(id, "Add") {
		return false
	}
	for i, g := range s.goals {
		if g.ID == id {
			s.editing = ""
			s.allowLoss = false
			s.goals[i].Tier = tier
			return true
		}
	}
	return false
}

// Choosing a minimum creates a tier goal, including when that modifier
// is already on the item. A Keep lock can only be cleared explicitly.
func (s *targetState) canTier(m craft.TargetMod) bool {
	if m.ID == "" || m.Fractured || len(m.Tiers) == 0 {
		return false
	}
	switch s.intent(m.ID) {
	case "Keep", "Remove":
		return false
	case "Add":
		return true
	}
	used, limit := s.slots(m.Side)
	return used < limit
}

func (s *targetState) toggleTier(m craft.TargetMod) {
	if s.editing == m.ID || !s.canTier(m) {
		s.editing = ""
	} else {
		s.editing = m.ID
	}
}

const tierHelp = "T3+ means T3, T2 or T1. T1 is best."

func tierButtonName(tier int) string {
	if tier == 0 {
		return "Min tier"
	}
	return "Min " + tierName(tier)
}

func tierOptions(m craft.TargetMod) []int {
	return append([]int{0}, m.Tiers...)
}

func tierRange(m craft.TargetMod, tier int) string {
	if tier == 0 {
		return "Accept any roll"
	}
	if text := m.TierText[tier]; text != "" {
		return strings.ReplaceAll(text, "\n", " / ")
	}
	return "Roll range unavailable"
}

func tierName(t int) string {
	switch t {
	case 0:
		return "Any tier"
	case 1:
		return "T1"
	}
	return "T" + strconv.Itoa(t) + "+"
}

func targetLabel(m craft.TargetMod, tier int, chosen bool) string {
	text := m.Label()
	if m.Current && m.CurrentText != "" && !chosen {
		text = m.CurrentText
	}
	if chosen && tier > 0 && m.TierText[tier] != "" {
		text = m.TierText[tier]
	}
	return strings.ReplaceAll(text, "\n", " / ")
}

var targetAliases = map[string]string{
	"es": "energy shield", "eva": "evasion", "ev": "evasion", "hp": "life", "ms": "movement speed", "as": "attack speed",
	"aspd": "attack speed", "castspeed": "cast speed", "crit": "critical", "dmg": "damage", "phys": "physical", "light": "lightning",
	"dex": "dexterity", "int": "intelligence", "str": "strength", "attr": "attributes", "allres": "all elemental resistances",
	"res": "resist", "resists": "resist", "rar": "rarity", "rarityfind": "rarity", "ele": "elemental", "spd": "speed", "arm": "armour", "armor": "armour",
}

func targetWords(t string) []string {
	return strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// Rank exact words and prefixes ahead of a skipped character or a
// transposition. Short queries stay strict so "es" doesn't match "resists".
func wordScore(token, word string) int {
	if token == word {
		return 100
	}
	if strings.HasPrefix(word, token) {
		return 85
	}
	if len(token) < 3 {
		return 0
	}
	if strings.Contains(word, token) {
		return 68
	}
	if len(token) >= 4 && absLength(len(token)-len(word)) <= 1 && editOne(token, word) {
		return 62
	}
	if len(token) > len(word) {
		return 0
	}
	n := 0
	for i := 0; i < len(word); i++ {
		if token[n] == word[i] {
			n++
			if n == len(token) {
				return 40
			}
		}
	}
	return 0
}

func absLength(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// The game text is English. Match one insertion, deletion, substitution
// or adjacent swap without allocating an edit-distance matrix per word.
func editOne(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if i == len(a) {
		return true
	}
	if len(a) < len(b) {
		return a[i:] == b[i+1:]
	}
	if a[i+1:] == b[i+1:] {
		return true
	}
	return i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] && a[i+2:] == b[i+2:]
}

func targetTerms(query string) []string {
	var terms []string
	for _, s := range targetWords(query) {
		if alias, ok := targetAliases[s]; ok {
			terms = append(terms, strings.Fields(alias)...)
		} else {
			terms = append(terms, s)
		}
	}
	return terms
}

func targetScore(m craft.TargetMod, terms []string) int {
	if len(terms) == 0 {
		return 1
	}
	words := targetWords(m.Text + " " + m.CurrentText)
	score := 0
	for _, token := range terms {
		best := 0
		for _, word := range words {
			best = max(best, wordScore(token, word))
		}
		if best == 0 {
			return 0
		}
		score += best
	}
	return score
}

func (s *targetState) matches(side string) []craft.TargetMod {
	if s.searchSide != "" && side != s.searchSide {
		return nil
	}
	terms := targetTerms(s.query)
	scores := make(map[string]int, len(s.mods))
	var out []craft.TargetMod
	for _, m := range s.mods {
		if m.Side != side {
			continue
		}
		if s.intent(m.ID) != "" {
			continue
		}
		n := targetScore(m, terms)
		if n == 0 {
			continue
		}
		scores[m.ID] = n
		out = append(out, m)
	}
	slices.SortStableFunc(out, func(a, b craft.TargetMod) int {
		if d := scores[b.ID] - scores[a.ID]; d != 0 {
			return d
		}
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		if len(terms) > 0 && len(a.Text) != len(b.Text) {
			return len(a.Text) - len(b.Text)
		}
		return strings.Compare(a.Text, b.Text)
	})
	return out
}

func targetChance(v float64) string {
	switch {
	case v < 0 || v > 1 || math.IsNaN(v):
		return "Unknown"
	case v == 0:
		return "0%"
	case v == 1:
		return "100%"
	case v < .0001:
		return "<0.01%"
	case v > .999:
		return ">99.9%"
	case v < .01:
		return strconv.FormatFloat(v*100, 'f', 2, 64) + "%"
	}
	return strconv.FormatFloat(v*100, 'f', 1, 64) + "%"
}

// Include the reciprocal for rare outcomes. Rounding a long chain of
// small probabilities to a percentage can hide orders of magnitude.
func targetOdds(v float64) string {
	if v <= 0 || v >= .1 || !finite(v) {
		return targetChance(v)
	}
	if v < 1e-8 {
		return "1 in " + strconv.FormatFloat(1/v, 'g', 3, 64)
	}
	n := "1 in " + count(int(math.Round(1/v)))
	if v < .0001 {
		return n
	}
	return targetChance(v) + "  ·  " + n
}

func targetGuide(r craft.TargetRoute) string {
	if interactiveRoute(r) {
		return "Up to " + count(r.Depth) + " steps. Stop when all goals match. Recheck on a miss."
	}
	if r.Depth > 1 {
		return "Continue only on a match. Recheck the item on a miss."
	}
	return ""
}

// A stale completion must never put the odds of an old goal selection in
// front of the current list. Use a generation even when work is cancelled.
func (s *targetState) begin() (int, []craft.Goal) {
	s.generation++
	s.startOver()
	s.problem = ""
	s.solving = s.selectedCount() > 0 && s.backend != nil
	s.result = craft.TargetResult{}
	return s.generation, slices.Clone(s.goals)
}

func (s *targetState) finish(id int, result craft.TargetResult, err error) bool {
	if id != s.generation {
		return false
	}
	s.solving = false
	if err != nil {
		s.problem = err.Error()
		return true
	}
	s.result = result
	s.preferOdds = true
	s.compareEstimates = false
	return true
}

func (s *targetState) preview(queries []string) {
	for _, q := range queries {
		if strings.TrimSpace(q) == "" {
			continue
		}
		remove := strings.HasPrefix(q, "-")
		term, tier, _ := strings.Cut(strings.TrimPrefix(q, "-"), "@")
		s.query = term
		p := s.matches("prefix")
		u := s.matches("suffix")
		if len(p) == 0 && len(u) == 0 {
			continue
		}
		terms := targetTerms(s.query)
		var item craft.TargetMod
		if len(p) == 0 || len(u) > 0 && targetScore(u[0], terms) > targetScore(p[0], terms) {
			item = u[0]
		} else {
			item = p[0]
		}
		if remove {
			s.setIntent(item.ID, "Remove")
		} else if t, err := strconv.Atoi(tier); err == nil {
			s.setTier(item.ID, t)
		} else {
			s.toggle(item.ID)
		}
	}
	s.query = ""
}

func (vm *viewModel) targetCost(divine float64) string {
	if !finite(divine) || divine < 0 {
		return "Unknown"
	}
	// Budget fields use divine throughout these pages. Switching to a
	// plan or the compact popup restores the player's display unit.
	if vm.desk.open {
		switch vm.desk.page {
		case "Goals", "Compare", "Recreate":
			if n := fmtNum(divine, sigQuoted); n != "–" {
				return n + " div"
			}
			return sessionAmount(divine)
		}
	}
	rates := vm.rates()
	a, ok := rates.FromDivine(divine, vm.Unit)
	if !ok {
		a = price.Amount{Value: divine, Unit: price.UnitDivine}
	}
	if a.Value >= 1e12 {
		return strconv.FormatFloat(divine, 'g', 3, 64) + " div"
	}
	return toMoney(a, sigQuoted, rates).String()
}

func loadTargets(ctx context.Context, f TargetsFunc, res *price.Result) (p TargetBackend, err error) {
	defer func() {
		if recover() != nil {
			p = nil
			err = errors.New("Could not read the modifier pool for this item.")
		}
	}()
	return f(ctx, res)
}

func solveTargets(ctx context.Context, p TargetBackend, goals []craft.Goal, keep, remove []string) (result craft.TargetResult, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("Could not estimate this combination. Try another modifier.")
		}
	}()
	return p.SolveWith(ctx, goals, keep, remove)
}

// A current goal protects the selected stats at the requested tier.
// A fresh roll in that tier can still have different numeric values.
func (s *targetState) protectable() bool {
	for _, g := range s.goals {
		m := s.mod(g.ID)
		if m.Current && !m.Fractured && (g.Tier == 0 || m.CurrentTier > 0 && m.CurrentTier <= g.Tier) {
			return true
		}
	}
	return false
}

var priorities = [2]string{"Lowest cost per success", "Highest chance"}

func (s *targetState) availableRoutes() []craft.TargetRoute {
	all := s.result.Routes
	if !s.compareEstimates {
		all = slices.DeleteFunc(slices.Clone(all), func(r craft.TargetRoute) bool { return r.Estimated })
	}
	if !s.allowLoss && s.protectable() {
		all = slices.DeleteFunc(slices.Clone(all), func(r craft.TargetRoute) bool { return r.Loss > 0 })
	}
	return all
}

func bestOdds(routes []craft.TargetRoute) int {
	best := 0
	for i, r := range routes {
		if r.Known == routes[0].Known && r.Chance > routes[best].Chance {
			best = i
		}
	}
	return best
}

func (s *targetState) routes() []craft.TargetRoute {
	all := s.availableRoutes()
	if s.chosenRoute != nil {
		if j := slices.IndexFunc(all, func(r craft.TargetRoute) bool { return reflect.DeepEqual(r, *s.chosenRoute) }); j > 0 {
			all = slices.Clone(all)
			copy(all[1:j+1], all[:j])
			all[0] = *s.chosenRoute
		}
	} else if s.preferOdds {
		if idx := bestOdds(all); idx != 0 {
			all = slices.Clone(all)
			winner := all[idx]
			copy(all[1:idx+1], all[:idx])
			all[0] = winner
		}
	}
	return all[:min(len(all), 8)]
}

func interactiveRoute(r craft.TargetRoute) bool {
	return len(r.Steps) == len(r.Choices) && slices.ContainsFunc(r.Choices, func(choices []craft.TargetChoice) bool {
		return len(choices) > 1
	})
}

const choicesPerPage = 6

// Each shown step keeps its index into StepCosts. Its number counts
// actions on this path, excluding steps from mutually exclusive branches.
type shownStep struct {
	index, number            int
	text, condition          string
	selected                 bool
	choices                  []craft.TargetChoice
	choiceStart, choiceTotal int
}

// Walk only the path the player is reading. A single continuation needs
// no click, but its roll condition still has to appear before the action.
// Several outcomes can lead to the same action, so remember the choice
// itself rather than just the destination.
func (s *targetState) steps(r craft.TargetRoute) []shownStep {
	var out []shownStep
	path := s.path
	for i := 0; i < len(r.Steps); {
		out = append(out, shownStep{index: i, number: len(out) + 1, text: r.Steps[i]})
		step := &out[len(out)-1]
		if len(r.Choices) == 0 {
			// Direct recipes already contain any conditions as plain text.
			i++
			continue
		}
		if i >= len(r.Choices) || len(r.Choices[i]) == 0 {
			break
		}
		step.text, _, _ = strings.Cut(step.text, "\nIf you ")
		step.text, _, _ = strings.Cut(step.text, "\nGo to step ")
		choices := r.Choices[i]
		if r.Depth > 0 && len(out) >= r.Depth {
			break
		}
		pick := 0
		if len(choices) > 1 {
			if len(path) == 0 || path[0] < 0 || path[0] >= len(choices) {
				start := s.choiceStart
				if start < 0 || start >= len(choices) {
					start = 0
				}
				step.choiceStart, step.choiceTotal = start, len(choices)
				step.choices = choices[start:min(start+choicesPerPage, len(choices))]
				break
			}
			pick, path = path[0], path[1:]
			step.selected = true
		}
		next := choices[pick]
		if next.Next <= i+1 || next.Next > len(r.Steps) {
			break
		}
		if next.When != "" {
			step.condition = "Continue only if you " + next.When + "."
			if step.selected {
				step.condition = "Selected outcome · You " + next.When + "."
			}
		}
		i = next.Next - 1
	}
	return out
}

func stepsCost(r craft.TargetRoute, steps []shownStep) (float64, bool) {
	if !r.Known || len(steps) == 0 {
		return 0, false
	}
	var sum float64
	for _, step := range steps {
		if step.index < 0 || step.index >= len(r.StepCosts) {
			return 0, false
		}
		cost := r.StepCosts[step.index]
		if !finite(cost) || cost < 0 {
			return 0, false
		}
		sum += cost
	}
	return sum, finite(sum)
}

func choiceText(c craft.TargetChoice) string {
	if c.When == "" {
		return "Next step →"
	}
	return "If you " + c.When + "  →"
}

func (s *targetState) pageChoices(delta int) {
	s.choiceStart = max(0, s.choiceStart+delta*choicesPerPage)
}

func (s *targetState) choose(i int) {
	s.path = append(s.path, s.choiceStart+i)
	s.choiceStart = 0
}

func (s *targetState) back() {
	if len(s.path) > 0 {
		s.choiceStart = s.path[len(s.path)-1] / choicesPerPage * choicesPerPage
		s.path = s.path[:len(s.path)-1]
	}
}

func (s *targetState) startOver() {
	s.chosenRoute = nil
	s.path = nil
	s.choiceStart = 0
}

func (s *targetState) hasEstimates() bool {
	return slices.ContainsFunc(s.result.Routes, func(r craft.TargetRoute) bool { return r.Estimated })
}
func (s *targetState) noSafeMessage() string {
	if s.hasEstimates() && !s.compareEstimates {
		return "No verified route for these goals. Compare estimated rolls to see uncertain options."
	}
	return "Every route could lose an existing tier. Choose Allow tier loss to see those routes. Keep locks always apply."
}
func (vm *viewModel) riskFacts(r craft.TargetRoute) [][2]string {
	risk := r.Risk(craft.Economics{})
	if !risk.Known || r.Chance >= 1 || r.Chance <= 0 {
		return nil
	}
	title := "Currency for "
	if risk.Conservative {
		title = "Reserve for "
	}
	return [][2]string{{title + "50% chance", vm.targetCost(risk.Median)}, {title + "90% chance", vm.targetCost(risk.P90)}}
}

const riskNote = "Assumes identical fresh bases. Base costs excluded. A reserve allows the most expensive branch every time."
