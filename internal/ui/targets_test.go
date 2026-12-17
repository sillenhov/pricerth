package ui

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

type fakeTargetPool struct{}

func (fakeTargetPool) Limits() (int, int) { return 2, 2 }
func (fakeTargetPool) Mods() []craft.TargetMod {
	return []craft.TargetMod{
		{ID: "es", Side: "prefix", Text: "#% increased Energy Shield", Current: true, CurrentTier: 3, CurrentText: "88% increased Energy Shield", Tiers: []int{1, 2, 3}, TierText: map[int]string{1: "100–120% increased Energy Shield"}},
		{ID: "hp", Side: "prefix", Text: "+# to maximum Life"},
		{ID: "mana", Side: "prefix", Text: "+# to maximum Mana", Current: true, Fractured: true},
		{ID: "dex", Side: "suffix", Text: "+# to Dexterity", Current: true},
		{ID: "fire", Side: "suffix", Text: "+#% to Fire Resistance", Tiers: []int{2, 3}},
		{ID: "hybrid", Side: "suffix", Text: "+#% to Fire Resistance · +#% to Cold Resistance"},
	}
}
func (fakeTargetPool) SolveWith(context.Context, []craft.Goal, []string, []string) (craft.TargetResult, error) {
	panic("bad engine result")
}
func targetFixture() *targetState {
	p := fakeTargetPool{}
	return &targetState{backend: p, mods: p.Mods()}
}

func TestTargetSearch(t *testing.T) {
	s := targetFixture()
	for _, tc := range []struct{ q, side, id string }{
		{"fier res", "suffix", "fire"}, {"FIRE resist", "suffix", "fire"}, {"cold res", "suffix", "hybrid"},
		{"dex", "suffix", "dex"}, {"es", "prefix", "es"}, {"88 shield", "prefix", "es"}, {"hp", "prefix", "hp"},
		{"energy shild", "prefix", "es"}, {"fire", "prefix", ""}, {"es", "suffix", ""}, {"zzzzz", "suffix", ""},
	} {
		s.query = tc.q
		matches := s.matches(tc.side)
		if tc.id == "" && len(matches) == 0 {
			continue
		}
		if len(matches) == 0 || matches[0].ID != tc.id {
			t.Errorf("%s on %s gave %v", tc.q, tc.side, matches)
		}
	}
	s.preview([]string{"es", "-dex", "fire res"})
	if s.intent("es") != "Keep" || s.intent("dex") != "Remove" || s.intent("fire") != "Add" || s.query != "" {
		t.Fatalf("demo selection %+v", s)
	}
	s.query = "fire res"
	if got := s.matches("suffix"); len(got) != 1 || got[0].ID != "hybrid" {
		t.Fatal("selected modifier duplicated", got)
	}
	if targetLabel(s.mod("fire"), 0, true) != "Fire Resistance" || !strings.Contains(targetLabel(s.mod("es"), 1, true), "100–120") {
		t.Fatal("missing readable roll labels")
	}
}

func TestTargetIntents(t *testing.T) {
	s := targetFixture()
	for _, action := range []string{"Keep", "Add", "Remove"} {
		if s.setIntent("mana", action) {
			t.Fatalf("fractured mod accepted %s", action)
		}
	}
	if s.setIntent("fire", "Keep") || s.setIntent("fire", "Remove") || s.setTier("fire", 1) || s.setIntent("other", "Add") {
		t.Fatal("accepted invalid request")
	}
	if !s.setIntent("es", "Keep") || s.setIntent("hp", "Add") {
		t.Fatal("fracture and lock must occupy two slots")
	}
	if !s.setIntent("es", "Remove") || !s.setIntent("hp", "Add") || s.intent("es") != "Remove" || s.setIntent("es", "Keep") {
		t.Fatal("removal does not consume a final slot")
	}
	if n, m := s.slots("prefix"); n != 2 || m != 2 || s.selectedCount() != 2 {
		t.Fatalf("slots %d of %d", n, m)
	}
	if !s.toggle("hp") || !s.setTier("es", 1) || s.intent("es") != "Add" || s.selectedCount() != 1 || s.protectable() {
		t.Fatal("upgrade should replace the removal")
	}
	if !s.setTier("es", 3) || !s.protectable() {
		t.Fatal("current tier protection missing")
	}
	s.result.Routes = []craft.TargetRoute{{Loss: .2}, {Loss: 0}}
	if r := s.routes(); len(r) != 1 || r[0].Loss != 0 {
		t.Fatal("unsafe tier option")
	}
	s.allowLoss = true
	if len(s.routes()) != 2 || !s.setIntent("es", "Keep") || s.allowLoss || len(s.goals) > 0 || s.selectedCount() != 1 {
		t.Fatal("switching to exact lock")
	}
	if !s.setIntent("es", "Keep") || s.selectedCount() != 0 {
		t.Fatal("click again to clear")
	}
	s.preview([]string{"-dex", "life"})
	s.query = "foo"
	s.reset()
	if s.query != "" || s.selectedCount() != 0 {
		t.Fatal("reset")
	}
}

func TestTargetMinimumTier(t *testing.T) {
	s := targetFixture()
	s.query = "fier res"
	fire := s.matches("suffix")[0]
	if !s.canTier(fire) || !slices.Equal(tierOptions(fire), []int{0, 2, 3}) {
		t.Fatal("search must offer exactly the available tiers plus any")
	}
	s.toggleTier(fire)
	if s.editing != "fire" || s.selectedCount() != 0 || s.setTier("fire", 1) {
		t.Fatal("inspecting roll ranges should not add a goal")
	}
	if !s.setTier("fire", 3) || s.editing != "" || !s.canTier(fire) {
		t.Fatal("choosing a tier in search should create an editable goal")
	}
	if tier, ok := s.chosen("fire"); !ok || tier != 3 || tierButtonName(tier) != "Min T3+" {
		t.Fatal("missing chosen threshold")
	}
	if !s.setTier("fire", 0) || s.selectedCount() != 1 || s.intent("fire") != "Add" {
		t.Fatal("Any tier must update an existing goal")
	}
	es := s.mod("es")
	if !s.canTier(es) || tierButtonName(0) != "Min tier" || !strings.Contains(tierRange(es, 1), "100–120") ||
		!strings.Contains(tierHelp, "T3, T2 or T1") || tierRange(es, 2) != "Roll range unavailable" {
		t.Fatal("tier controls should explain visible thresholds and roll ranges")
	}
	s.toggleTier(es)
	if s.editing != "es" || !s.setIntent("es", "Keep") || s.editing != "" {
		t.Fatal("locking a modifier should close its tier chooser")
	}
	s.toggleTier(es)
	if s.editing != "" || s.canTier(es) || s.setTier("es", 1) || s.setTier("es", 0) || s.intent("es") != "Keep" {
		t.Fatal("a minimum tier must never silently replace an exact lock")
	}
	if s.canTier(s.mod("mana")) || s.canTier(s.mod("hp")) {
		t.Fatal("locked or untiered mod has tier controls")
	}
	if !s.setIntent("es", "Keep") || !s.setIntent("hp", "Add") || s.canTier(es) {
		t.Fatal("a new tier goal requires a free planned slot")
	}
}

func TestTargetPending(t *testing.T) {
	s := targetFixture()
	s.setTier("fire", 2)
	old, goals := s.begin()
	s.setTier("fire", 3)
	next, _ := s.begin()
	if goals[0].Tier != 2 || s.finish(old, craft.TargetResult{Complete: true}, nil) || !s.solving || s.result.Complete {
		t.Fatal("stale answer or mutable goals")
	}
	if !s.finish(next, craft.TargetResult{}, errors.New("timeout")) || s.solving || s.problem != "timeout" {
		t.Fatal("missing error")
	}
	s.reset()
	s.begin()
	if s.solving || s.problem != "" {
		t.Fatal("cleared solver")
	}
	if _, err := solveTargets(context.Background(), s.backend, nil, nil, nil); err == nil {
		t.Fatal("panic not converted to error")
	}
	if _, err := loadTargets(context.Background(), func(context.Context, *price.Result) (TargetBackend, error) { panic("bad") }, nil); err == nil {
		t.Fatal("load panic not handled")
	}
}
func TestTargetPanel(t *testing.T) {
	for _, key := range []uint{'p', 'P'} {
		cmd, _ := ordinaryKey(key)
		if panelFor(cmd) != panelTargets {
			t.Fatal("missing P")
		}
	}
	vm := final(&price.Result{})
	vm.crafts = true
	if vm.togglePanel(panelTargets) {
		t.Fatal("opened unavailable plan")
	}
	vm.targets = true
	if !strings.Contains(vm.keyLines()[0].Cells[0], "P plan") {
		t.Fatal("missing Plan key legend")
	}
	if !strings.Contains(actionKeys(vm.actions()), "P Plan") || !vm.togglePanel(panelTargets) || vm.Panel != panelTargets {
		t.Fatal("Plan unavailable without market price")
	}
	for n, want := range map[float64]string{0: "0%", 1: "100%", .99997: ">99.9%", .000001: "<0.01%", .004: "0.40%", -.1: "Unknown", .51234: "51.2%"} {
		if got := targetChance(n); got != want {
			t.Errorf("chance %g: %q", n, got)
		}
	}
	if targetChance(math.NaN()) != "Unknown" || vm.targetCost(math.NaN()) != "Unknown" {
		t.Fatal("invalid estimates")
	}
}

func TestTargetPlanChoices(t *testing.T) {
	p := fakeTargetPool{}
	s := targetState{backend: p, mods: p.Mods()}
	s.preview([]string{"es@1"})
	if got, ok := s.chosen("es"); !ok || got != 1 {
		t.Fatal("preview lost T1")
	}
	a := craft.TargetRoute{Known: true, Chance: .001, Depth: 2, Steps: []string{"Regal Orb", "Exalted Orb"}}
	b := craft.TargetRoute{Known: true, Chance: .015, Depth: 2, Steps: []string{"Perfect Regal Orb\nIf you roll life → 3\nIf you roll fire → 2", "Use a Life essence", "Roll fire"}, Choices: [][]craft.TargetChoice{{{When: "roll life", Next: 3}, {When: "roll fire", Next: 2}}, nil, nil}}
	s.result.Routes = []craft.TargetRoute{a, b, {Chance: .8, Known: false}}
	if bestOdds(s.availableRoutes()) != 1 || s.routes()[0].Chance != a.Chance || len(s.steps(a)) != 2 {
		t.Fatal("default order")
	}
	s.preferOdds = true
	if s.routes()[0].Chance != b.Chance || s.result.Routes[0].Chance != a.Chance {
		t.Fatal("best priced chance should not reorder stored routes")
	}
	first := s.steps(b)
	if len(first) != 1 || first[0].text != "Perfect Regal Orb" || len(first[0].choices) != 2 || choiceText(first[0].choices[0]) != "If you roll life  →" {
		t.Fatalf("step %+v", first)
	}
	s.choose(0)
	next := s.steps(b)
	if len(next) != 2 || next[0].text != "Perfect Regal Orb" || !next[0].selected || len(next[0].choices) != 0 ||
		!strings.Contains(next[0].condition, "roll life") || next[1].text != "Roll fire" || next[1].number != 2 || next[1].index != 2 {
		t.Fatalf("branch %+v", next)
	}
	s.back()
	if len(s.path) > 0 || s.steps(b)[0].index != 0 {
		t.Fatal("back")
	}
	s.path = []int{2}
	s.begin()
	if len(s.path) > 0 {
		t.Fatal("new goals must clear the old branch")
	}
}

func TestTargetBranchHistory(t *testing.T) {
	s := targetFixture()
	s.setIntent("es", "Keep")
	r := craft.TargetRoute{
		Depth: 5, Known: true,
		Steps: []string{
			"Regal\nIf you roll life → 2",
			"Exalt\nStop if all goals match.\nIf you roll dexterity → 3\nIf you roll strength → 4",
			"Other branch",
			"Use essence\nGo to step 5.",
			"Annul\nIf you lose life → 6\nIf you lose strength → 6",
			"Exalt again",
		},
		StepCosts: []float64{1, 2, 100, 4, 8, 16},
		Choices: [][]craft.TargetChoice{
			{{When: "roll life", Next: 2}},
			{{When: "roll dexterity", Next: 3}, {When: "roll strength", Next: 4}},
			nil,
			{{Next: 5}},
			{{When: "lose life", Next: 6}, {When: "lose strength", Next: 6}},
			nil,
		},
	}
	initial := s.steps(r)
	if len(initial) != 2 || initial[0].text != "Regal" || initial[0].condition != "Continue only if you roll life." ||
		initial[0].selected || initial[1].text != "Exalt\nStop if all goals match." || len(initial[1].choices) != 2 {
		t.Fatalf("expected full lead-in to first decision: %+v", initial)
	}
	s.choose(1)
	middle := s.steps(r)
	if len(middle) != 4 || !middle[1].selected || !strings.Contains(middle[1].condition, "roll strength") ||
		middle[2].index != 3 || middle[2].number != 3 || middle[2].text != "Use essence" || len(middle[3].choices) != 2 {
		t.Fatalf("missing intermediate history: %+v", middle)
	}
	s.choose(1)
	final := s.steps(r)
	if len(final) != 5 || final[4].text != "Exalt again" || !strings.Contains(final[3].condition, "lose strength") {
		t.Fatalf("two outcomes with the same destination must stay distinct: %+v", final)
	}
	if cost, known := stepsCost(r, final); !known || cost != 31 {
		t.Fatalf("wrong path cost %v (%t)", cost, known)
	}
	s.back()
	if got := s.steps(r); len(got) != 4 || len(got[3].choices) != 2 || len(s.path) != 1 {
		t.Fatalf("Back should restore the most recent decision: %+v", got)
	}
	s.startOver()
	if len(s.path) != 0 || len(s.steps(r)) != 2 || s.intent("es") != "Keep" {
		t.Fatal("Start over must restart only the route")
	}
	r.StepCosts = r.StepCosts[:2]
	if _, ok := stepsCost(r, final); ok {
		t.Fatal("incomplete cost treated as zero")
	}
	r.Known = false
	if _, ok := stepsCost(r, initial); ok {
		t.Fatal("unknown cost treated as priced")
	}
}

func TestTargetChoicePages(t *testing.T) {
	s := targetFixture()
	r := craft.TargetRoute{Depth: 2, Steps: []string{"Roll", "Finish"}, Choices: make([][]craft.TargetChoice, 2)}
	for i := range choicesPerPage + 1 {
		r.Choices[0] = append(r.Choices[0], craft.TargetChoice{When: "roll " + strconv.Itoa(i), Next: 2})
	}
	first := s.steps(r)
	if !interactiveRoute(r) || len(first) != 1 || len(first[0].choices) != choicesPerPage || first[0].choiceTotal != choicesPerPage+1 {
		t.Fatalf("unbounded choices: %+v", first)
	}
	s.pageChoices(1)
	last := s.steps(r)[0]
	if last.choiceStart != choicesPerPage || len(last.choices) != 1 {
		t.Fatalf("last page: %+v", last)
	}
	s.choose(0)
	if got := s.steps(r); len(got) != 2 || !strings.Contains(got[0].condition, last.choices[0].When) {
		t.Fatalf("bad page offset: %+v", got)
	}
	s.back()
	if s.steps(r)[0].choiceStart != choicesPerPage {
		t.Fatal("Back should return to the selected page")
	}
	s.startOver()
	if s.steps(r)[0].choiceStart != 0 {
		t.Fatal("Start over should return to the first outcome")
	}
}

func TestTargetLinearGraph(t *testing.T) {
	s := targetFixture()
	r := craft.TargetRoute{
		Depth:   2,
		Steps:   []string{"Annul\nIf you lose fire → 2", "Exalt"},
		Choices: [][]craft.TargetChoice{{{When: "lose fire", Next: 2}}, nil},
	}
	if got := s.steps(r); interactiveRoute(r) || len(got) != 2 || got[0].text != "Annul" || got[0].condition != "Continue only if you lose fire." {
		t.Fatalf("show every action and condition without a click: %+v", got)
	}
	for _, invalid := range []int{0, 1, 3} {
		r.Choices[0][0].Next = invalid
		if len(s.steps(r)) != 1 {
			t.Fatal("a bad link must stop the plan")
		}
	}
}

func TestTargetOdds(t *testing.T) {
	for chance, want := range map[float64]string{0: "0%", 1: "100%", .002: "0.20%  ·  1 in 500", 1e-6: "1 in 1,000,000", 1e-10: "1 in 1e+10"} {
		if got := targetOdds(chance); got != want {
			t.Errorf("%g: %q, want %q", chance, got, want)
		}
	}
}
