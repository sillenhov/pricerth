package craft

import (
	"context"
	"math"
	"strings"
	"testing"

	"pricerth/internal/htc"
)

func TestRecoverySingleMutableSlot(t *testing.T) {
	for _, tc := range []struct {
		name        string
		open, sided bool
		chaos, adds int
		maxAddCost  float64
	}{
		{"five fractures", false, false, 5, 4, 2},
		{"open suffix", true, false, 0, 4, 1.7},
		{"locked prefixes", false, true, 4, 3, 1.8},
		{"open suffix and locked prefixes", true, true, 0, 4, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Split(itemText(t, "ring_skull_whorl.txt"), "{ Desecrated Suffix Modifier")[0]
			raw = strings.ReplaceAll(raw, "{ Suffix Modifier", "{ Fractured Suffix Modifier")
			if !tc.sided {
				raw = strings.ReplaceAll(raw, "{ Prefix Modifier", "{ Fractured Prefix Modifier")
			}
			if !tc.open {
				raw += "{ Suffix Modifier \"of the Jaguar\" (Tier: 2) — Attribute }\n+28(28-30) to Dexterity\n"
			}
			raw += "--------\nFractured Item\n"
			prices := map[string]float64{
				"Chaos Orb": .4, "Orb of Annulment": .3, "Exalted Orb": .2,
				"Omen of Dextral Erasure": .1, "Omen of Dextral Annulment": .1,
			}
			p, err := NewTargetPlanner(context.Background(), Inputs{
				Item: parse(t, raw), Engine: engine(t), BudgetDivine: 2,
				CurrencyCost: func(_ context.Context, n string) (float64, bool) { c, ok := prices[n]; return c, ok },
			})
			if err != nil {
				t.Fatal(err)
			}
			goal := Goal{ID: "suffix|+#% to Fire Resistance", Tier: 2}
			var keep, remove []string
			for _, m := range p.Mods() {
				if m.Current && !m.Fractured {
					if m.Side == "suffix" {
						remove = append(remove, m.ID)
					} else {
						keep = append(keep, m.ID)
					}
				}
			}
			result := solveActions(t, p, []Goal{goal}, keep, remove)
			count := 2
			if tc.open {
				count = 1
			}
			if len(result.Recovery) != count {
				t.Fatalf("got %d methods, expected %d: %+v", len(result.Recovery), count, result.Recovery)
			}
			// Compare to the real single-roll engine table. The filled ring
			// leaves the same pool after either a Chaos or a guaranteed annul.
			var hit float64
			for _, a := range p.choices {
				if a.step.Strength != "" {
					continue
				}
				if tc.open {
					if a.step.Currency != "exalt" || a.step.Omen != "" {
						continue
					}
				} else if a.step.Currency != "chaos" || !tc.sided && a.step.Omen != "" || tc.sided && a.step.OmenName != "Omen of Dextral Erasure" {
					continue
				}
				for _, o := range a.outcomes {
					if r := o.Added; r != nil && targetID(r.Side, r.Text) == goal.ID && r.Tier > 0 && r.Tier <= goal.Tier {
						hit += o.P
					}
				}
			}
			if hit <= 0 || hit >= 1 {
				t.Fatal("missing test roll", hit)
			}
			for _, option := range result.Recovery {
				n, cost := tc.adds, tc.maxAddCost
				if strings.HasPrefix(option.Title, "Chaos") {
					n, cost = tc.chaos, 2
				}
				want := 1 - math.Pow(1-hit, float64(n))
				if !option.OddsKnown || !option.Known || option.Evidence != "Estimated" ||
					math.Abs(option.Cost-cost) > eps || math.Abs(option.Chance-want) > eps {
					t.Fatalf("want %d rolls at %g, cost %g, got %+v", n, hit, cost, option)
				}
				text := strings.Join(option.Steps, " ")
				if strings.Contains(text, "Dextral") != tc.sided || !strings.Contains(text, "Stop") || !strings.Contains(text, "T2") {
					t.Fatalf("unsafe or unclear instructions %q", text)
				}
			}
		})
	}
}

func TestRecoveryGeometricBudget(t *testing.T) {
	t1 := retryTrial{hit: .25, first: .1, repeat: .1, known: true, method: "Chaos"}
	t2 := retryTrial{hit: .42, first: .2, repeat: .2, known: true, method: "Chaos"}
	r := recoveryChoices([]retryTrial{t1, t2}, .3)
	if len(r) != 1 || math.Abs(r[0].Cost-.3) > eps || math.Abs(r[0].Chance-(1-math.Pow(.75, 3))) > eps ||
		!strings.Contains(r[0].Detail, "50%") || !strings.Contains(r[0].Detail, "90%") {
		t.Fatalf("float boundary or thresholds %+v", r)
	}
	if got := recoveryChoices([]retryTrial{t1}, .19); len(got) > 0 {
		t.Fatal("one affordable roll cannot fund recovery", got)
	}
	if got := recoveryChoices([]retryTrial{t1, t2}, 0); len(got) != 1 || !strings.Contains(got[0].Title, "10-roll example") ||
		math.Abs(got[0].Chance-(1-math.Pow(.58, 10))) > eps {
		t.Fatal("missing uncapped example", got)
	}
	t1.known = false
	if got := recoveryChoices([]retryTrial{t1}, 2); len(got) != 1 || got[0].Known || got[0].OddsKnown || got[0].Evidence != "Unsupported" {
		t.Fatal("missing quote became a free retry", got)
	}
	t2.hit = 1e-14
	if got := recoveryChoices([]retryTrial{t2}, 0); len(got) != 1 || math.Abs(got[0].Chance-1e-13) > 1e-25 {
		t.Fatal("rare odds lost precision", got)
	}
}

func TestRecoveryRejectsUnsafeMiss(t *testing.T) {
	mods := []htc.Placed{{Text: "Keep", Side: "prefix"}, {Text: "Old", Side: "suffix"}}
	s := targetSet{goals: []Goal{{ID: "suffix|Fire"}}, masks: map[string]uint{"suffix|Fire": 1}, keep: map[string]bool{"prefix|Keep": true}, want: 1, all: 1}
	a := targetAction{step: htc.Step{Currency: "chaos"}, outcomes: []htc.Outcome{
		{Removed: 1, Added: &htc.Roll{Side: "suffix", Text: "Fire"}, P: .2},
		{Removed: 1, Added: &htc.Roll{Side: "prefix", Text: "Miss"}, P: .8},
	}}
	if _, ok := retrySlot(mods, a, s); ok {
		t.Fatal("plain Chaos could touch a second mutable modifier")
	}
	removal{side: "suffix"}.omen(&a.step, "Erasure")
	if hit, _ := retryRoll(s, mods, a, 1, "suffix"); hit != 0 {
		t.Fatal("a miss on the other side cannot be recovered with the same omen")
	}
	s.keep["suffix|Old"] = true
	if _, ok := retrySlot(mods, a, s); ok {
		t.Fatal("removed an exact lock")
	}
	delete(s.keep, "suffix|Old")
	a.step.Omen = omenWhittling
	if _, ok := retrySlot(mods, a, s); ok {
		t.Fatal("Whittling cannot guarantee the same target after a miss")
	}
}
