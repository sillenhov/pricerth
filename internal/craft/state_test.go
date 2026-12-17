package craft

import (
	"context"
	"pricerth/internal/htc"
	"strings"
	"testing"
)

func TestStateMarks(t *testing.T) {
	p := brambleItem(t)
	it, err := engine(t).Read(p)
	if err != nil {
		t.Fatal(err)
	}
	s := Inspect(p, it)
	for _, m := range s.Affixes {
		if _, err := s.Mark(m.Header, "Incurable Hide", map[int]bool{m.Header: true}); err == nil {
			t.Error("marked hard lock")
		}
		if m.Desecrated && MarkEvidence(m) != "Reported" {
			t.Error("incorrect desecration evidence")
		}
	}
	a, err := s.Mark(it.Mods[3].Header, "Bloodvial of Eldra", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Mark(it.Mods[4].Header, "Bloodvial of Eldra", nil); err == nil {
		t.Fatal("second Bloodmark")
	}
	b, err := a.Mark(it.Mods[0].Header, "Undying Hide", nil)
	if err != nil || len(b.Pending) != 2 || len(b.Affixes) != 4 || len(s.Affixes) != 6 || len(Inspect(b.Item, nil).Pending) != 2 || b.Pending[1].Floor != 50 {
		t.Fatal("mark transition", err, b.Pending)
	}
	if _, err := b.Mark(it.Mods[0].Header, "Undying Hide", nil); err == nil {
		t.Error("duplicate")
	}
	if len(b.Guidance()) != 1 || !strings.Contains(b.Guidance()[0].Steps[0], "other intended") {
		t.Fatal(b.Guidance())
	}
	for _, example := range []string{"belt_ghoul_harness.txt", "amulet_hypnotic_collar.txt"} {
		a := advise(t, Inputs{Item: item(t, example), Engine: engine(t)})
		if len(a.Strategies) == 0 {
			t.Fatal(example)
		}
		if strings.HasPrefix(example, "belt") && a.Strategies[0].Evidence != "Reported" {
			t.Fatal(example)
		}
	}
}
func TestFiveFractures(t *testing.T) {
	raw := strings.ReplaceAll(strings.ReplaceAll(itemText(t, "ring_skull_whorl.txt"), "{ Prefix Modifier", "{ Fractured Prefix Modifier"), "{ Suffix Modifier", "{ Fractured Suffix Modifier")
	raw = strings.Split(raw, "{ Desecrated Suffix Modifier")[0] + "{ Suffix Modifier \"of the Jaguar\" (Tier: 2) — Attribute }\n+28(28-30) to Dexterity\n--------\nFractured Item\n"
	p := parse(t, raw)
	in := Inputs{Item: p, Engine: engine(t)}
	tp, err := NewTargetPlanner(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range tp.choices {
		if a.step.Currency == "chaos" && a.step.Omen == "" && a.step.Strength == "" {
			for _, o := range a.outcomes {
				n++
				if o.Removed != 5 {
					t.Fatal("removed a fracture")
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no Chaos outcomes")
	}
	s := Inspect(p, tp.it)
	if _, err := s.Mark(tp.it.Mods[5].Header, "Eternal Gold", nil); err == nil {
		t.Fatal("marked after fracture")
	}
	if len(s.Guidance()) != 1 || s.Guidance()[0].Evidence != "Verified" {
		t.Fatal("missing last slot")
	}
}
func TestActionTransition(t *testing.T) {
	ctx := context.Background()
	tp, err := NewTargetPlanner(ctx, Inputs{Item: brambleItem(t), Engine: engine(t)})
	if err != nil {
		t.Fatal(err)
	}
	s := tp.State()
	for _, i := range []int{3, 4} {
		s, err = s.Mark(tp.it.Mods[i].Header, "Undying Hide", nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	done, err := tp.Reforge(s, func(_ []htc.Outcome) int { return 0 })
	if err != nil || len(done.Affixes) != 6 || len(done.Pending) != 0 || !done.Fractured() {
		t.Fatal(err)
	}
	actions, err := tp.Actions(ctx, []string{targetID(tp.it.Mods[3].Side, tp.it.Mods[3].Text)})
	if err != nil || len(actions) == 0 {
		t.Fatal("no actions", err)
	}
	for _, a := range actions {
		for _, o := range a.Outcomes {
			if o.Removed == 3 {
				t.Fatal("lost lock")
			}
		}
	}
	if _, err := tp.Preview(actions[0], 0); err != nil {
		t.Fatal(err)
	}
}
