package ui

import (
	"context"
	"errors"
	"math"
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
