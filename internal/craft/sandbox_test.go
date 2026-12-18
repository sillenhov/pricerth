package craft

import (
	"context"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"pricerth/internal/htc"
)

func TestSandboxMarks(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 0.1, true }})
	if err != nil {
		t.Fatal(err)
	}
	s := p.State()
	orig := brambleItem(t)
	lock := s.Affixes[0]
	keep := []string{targetID(lock.Side, lock.Text)}
	var first CraftAction
	for i, m := range p.it.Mods[3:5] {
		acts, err := p.MarkActions(ctx, s, keep)
		if err != nil {
			t.Fatal(err)
		}
		names := make(map[string]bool)
		var a CraftAction
		for _, x := range acts {
			if names[x.Name] {
				t.Fatal("duplicate action", x.Name)
			}
			names[x.Name] = true
			if x.Step.Currency != "forgemark" {
				continue
			}
			if x.Step.Variant == strconv.Itoa(lock.Header) || x.Step.Variant == strconv.Itoa(p.it.Mods[2].Header) {
				t.Fatal("locked or desecrated placement", x.Name)
			}
			if x.Step.Variant == strconv.Itoa(m.Header) && x.Step.Name == "Undying Hide" {
				a = x
			}
		}
		if a.Evidence != "Verified" || !a.Known || a.Cost != 0.1 {
			t.Fatal("missing material", a)
		}
		if i == 0 {
			first = a
			if _, err := p.Simulate(ctx, s, []string{targetID(m.Side, m.Text)}, a, -1, 0); err == nil {
				t.Fatal("overrode a new lock")
			}
		}
		next, e := p.Simulate(ctx, s, keep, a, -1, 1)
		if e != nil || len(s.Pending) != i || len(next.Pending) != i+1 || len(next.Affixes) != 5-i {
			t.Fatal(i, e, next.Pending)
		}
		s = next
	}
	if _, err = p.Simulate(ctx, s, keep, first, -1, 1); err == nil {
		t.Fatal("replayed consumed action")
	}
	stale := s
	stale.Pending = slices.Clone(s.Pending)
	stale.Pending[0].Floor++
	if _, err := p.MarkActions(ctx, stale, keep); err == nil {
		t.Fatal("accepted a modified pending grade")
	}
	if _, err = p.MarkActions(ctx, s, []string{targetID(p.it.Mods[3].Side, p.it.Mods[3].Text)}); err == nil {
		t.Fatal("retroactive lock allowed")
	}
	acts, err := p.MarkActions(ctx, s, keep)
	if err != nil || len(acts) == 0 {
		t.Fatal(err)
	}
	a := acts[0]
	if a.Step.Currency != "reforge" || a.Evidence != "Estimated" || !a.Known || a.Cost != 0 {
		t.Fatal("reforge charged again", a)
	}
	done, err := p.Simulate(ctx, s, keep, a, -1, 37)
	if err != nil || !done.Fractured() || len(done.Affixes) != 6 || len(done.Pending) != 0 || !reflect.DeepEqual(done.Affixes[0], lock) {
		t.Fatal("simulated reforge", err)
	}
	again, err := p.Simulate(ctx, s, keep, a, -1, 37)
	if err != nil || !reflect.DeepEqual(done, again) {
		t.Fatal("seed not reproducible", err)
	}
	if !reflect.DeepEqual(orig, p.in.Item) || len(s.Pending) != 2 {
		t.Fatal("edited original or pending item")
	}
	q, err := p.ForItem(ctx, done.Item)
	if err != nil || q.in.Engine != p.in.Engine || q.in.CurrencyCost == nil {
		t.Fatal("planner after fracture", err)
	}
	if after, e := q.MarkActions(ctx, done, keep); e != nil || len(after) > 0 {
		t.Fatal("marked after fracture", e)
	}
}

func TestSandboxActions(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: item(t, "ring_dire_nail.txt"), Engine: engine(t)})
	if err != nil {
		t.Fatal(err)
	}
	s := p.State()
	acts, err := p.Actions(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	find := func(currency string) CraftAction {
		i := slices.IndexFunc(acts, func(a CraftAction) bool {
			return a.Step.Currency == currency && a.Step.Strength == "" && a.Step.Omen == ""
		})
		if i < 0 {
			t.Fatal(currency)
		}
		return acts[i]
	}
	a := find("exalt")
	next, err := p.Simulate(ctx, s, nil, a, -1, 42)
	if err != nil || len(next.Affixes) != len(s.Affixes)+1 {
		t.Fatal("weighted result", err)
	}
	q, err := p.ForItem(ctx, next.Item)
	if err != nil || !reflect.DeepEqual(next, q.State()) {
		t.Fatal("rebuilt planner no longer matches the frame", err)
	}
	marks, err := q.MarkActions(ctx, next, nil)
	if err != nil || len(marks) == 0 || marks[0].Known {
		t.Fatal("unquoted material was lost or treated as free", err)
	}
	pending, err := q.Simulate(ctx, next, nil, marks[0], -1, 5)
	if err != nil {
		t.Fatal("mark after an ordinary roll", err)
	}
	if _, err = q.Simulate(ctx, pending, nil, a, 0, 5); err == nil {
		t.Fatal("ordinary roll allowed on pending item")
	}
	same, err := p.Simulate(ctx, s, nil, a, -1, 42)
	if err != nil || !reflect.DeepEqual(next, same) {
		t.Fatal("determinism", err)
	}
	expected, err := p.Preview(a, 1)
	if err != nil {
		t.Fatal(err)
	}
	manual, err := p.Simulate(ctx, s, nil, a, 1, 86)
	if err != nil || len(expected.Mods) != len(manual.Item.Mods) || manual.Affixes[len(manual.Affixes)-1].Tier != a.Outcomes[1].Added.Tier || manual.Affixes[len(manual.Affixes)-1].ModID != a.Outcomes[1].Added.ModID {
		t.Fatal("manual outcome", err)
	}
	if _, err = p.Simulate(ctx, next, nil, a, 0, 1); err == nil {
		t.Fatal("stale state")
	}
	if _, err = p.Simulate(ctx, s, nil, a, len(a.Outcomes), 1); err == nil {
		t.Fatal("out of range")
	}
	a.Outcomes = a.Outcomes[:1]
	if _, err = p.Simulate(ctx, s, nil, a, 0, 1); err == nil {
		t.Fatal("partial table")
	}
	m := s.Affixes[0]
	if _, err = p.Simulate(ctx, s, []string{targetID(m.Side, m.Text)}, find("annul"), 1, 1); err == nil {
		t.Fatal("unsafe step")
	}
	i := slices.IndexFunc(acts, func(a CraftAction) bool { return a.Offers > 1 })
	if i < 0 {
		t.Fatal("no multi-offer")
	}
	if _, err = p.Simulate(ctx, s, nil, acts[i], -1, 1); err == nil {
		t.Fatal("automatically drew a multi-offer")
	}
	if _, err = p.Simulate(ctx, s, nil, acts[i], 0, 1); err != nil {
		t.Fatal("manual offer", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = p.Simulate(cancelled, s, nil, a, -1, 1); err != context.Canceled {
		t.Fatal("cancel", err)
	}
}

func TestSandboxDraw(t *testing.T) {
	rng := rand.New(rand.NewPCG(45, 99))
	table := []htc.Outcome{{P: 0}, {P: .1}, {P: .9}}
	if sandboxDraw(rng, table[:2]) != -1 {
		t.Fatal("partial probabilities")
	}
	hits := 0
	for range 10000 {
		switch sandboxDraw(rng, table) {
		case 1:
			hits++
		case 2:
		default:
			t.Fatal("invalid weight")
		}
	}
	if hits < 875 || hits > 1125 {
		t.Fatal(hits)
	}
}
