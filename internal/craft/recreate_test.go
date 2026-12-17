package craft

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

func recipeTiara(t *testing.T) *TargetPlanner {
	t.Helper()
	p, err := NewTargetPlanner(context.Background(), Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	recipeES        = "prefix|#% increased Energy Shield"
	recipeLightning = "suffix|+#% to Lightning Resistance"
	recipeFlat      = "prefix|+# to maximum Energy Shield"
)

func TestRecipeCopy(t *testing.T) {
	p := recipeTiara(t)
	g, err := p.Recipe(nil)
	if err != nil || !slices.Equal(g.Add, []Goal{{recipeES, 1}, {recipeLightning, 2}}) {
		t.Fatal(g, err)
	}
	blank := p.Blank()
	if blank.BaseType != "Ancestral Tiara" || blank.ItemLevel != 82 || blank.Rarity != parser.RarityNormal || blank.Class != "Helmets" || len(blank.Mods) > 0 {
		t.Fatal(blank)
	}
	source := GoalSet{Keep: []string{recipeES}, LockedRolls: map[string]string{recipeES: p.mods[recipeES].CurrentText}, Add: []Goal{{recipeFlat, 2}}, Remove: []string{recipeLightning}, Rules: Constraints{Minimum: map[string]float64{recipeES: 94}, Avoid: []string{"other"}, Prefer: []Goal{{"bonus", 3}}, Any: []Goal{{"alt", 1}}, FreePrefixes: 1, FreeSuffixes: 2}}
	r, err := p.Recipe(&source)
	if err != nil || len(r.LockedRolls)+len(r.Keep)+len(r.Remove) != 0 || !slices.Equal(r.Add, []Goal{{recipeFlat, 2}, {recipeES, 1}}) || !slices.Equal(r.Rules.Avoid, []string{"other", recipeLightning}) || r.Rules.FreePrefixes != 1 || r.Rules.FreeSuffixes != 2 {
		t.Fatal(r, err)
	}
	r.Rules.Minimum[recipeES] = 13
	r.Rules.Any[0].Tier = 2
	r.Rules.Prefer[0].Tier = 1
	r.Rules.Avoid[0] = "changed"
	r.Add[0].Tier = 1
	if source.Rules.Minimum[recipeES] != 94 || source.Rules.Any[0].Tier != 1 || source.Rules.Prefer[0].Tier != 3 || source.Rules.Avoid[0] != "other" || source.Add[0].Tier != 2 || len(source.LockedRolls) != 1 {
		t.Fatal("mutated original goals")
	}
}

func TestRecreateBase(t *testing.T) {
	p := recipeTiara(t)
	ctx := context.Background()
	g, err := p.Recipe(nil)
	if err != nil {
		t.Fatal(err)
	}
	already, err := p.Recreate(ctx, g, p.in.Item, Economics{Initial: 1, Budget: 1})
	if err != nil || !already.Result.Complete || already.Found || len(already.Goals.Keep) != 2 || len(already.Goals.Add) > 0 {
		t.Fatal("complete", err, already.Result.Message)
	}
	start, err := p.Recreate(ctx, g, p.Blank(), Economics{Initial: 1, Budget: 3})
	if err != nil || !start.Found || !start.Best.Verified || start.Best.Route.MaxCost > 2 || !strings.Contains(start.Best.Route.Steps[0], "Transmutation") {
		t.Fatal("from white", err, start.Result.Message, start.Best.Route)
	}
	if !reflect.DeepEqual(g.Add, []Goal{{recipeES, 1}, {recipeLightning, 2}}) {
		t.Fatal("changed recipe", g)
	}
	for _, b := range []float64{0.5, 1, 2.9} {
		blocked, e := p.Recreate(ctx, g, p.Blank(), Economics{Initial: 1, Budget: b})
		if e != nil || blocked.Found || blocked.Result.Complete || blocked.Result.Message == "" {
			t.Fatal("overspent purchase cap", b, e, blocked.Result.Message)
		}
	}
}

func TestRecreateMagic(t *testing.T) {
	p := recipeTiara(t)
	ctx := context.Background()
	g := GoalSet{Add: []Goal{{recipeES, 1}, {recipeFlat, 1}}, Rules: Constraints{Minimum: map[string]float64{recipeES: 96}}}
	x, err := p.Recreate(ctx, g, p.in.Item, Economics{Initial: 1, Budget: 2})
	if err != nil || !x.Found || !x.Best.Verified || x.Best.Route.Loss != 0 || !slices.Equal(x.Goals.Keep, []string{recipeES}) || x.Goals.LockedRolls[recipeES] == "" {
		t.Fatal("magic", err, x.Result.Message, x.Goals, x.Best.Route)
	}
	g.Add = g.Add[:1]
	g.Rules.Minimum[recipeES] = 97
	x, err = p.Recreate(ctx, g, p.in.Item, Economics{Initial: 1, Budget: 1})
	if err != nil || x.Result.Complete || len(x.Goals.Keep) > 0 || x.Found {
		t.Fatal("locked below floor", err, x.Goals, x.Result.Message)
	}
	g = GoalSet{Rules: Constraints{Any: []Goal{{recipeES, 1}, {recipeLightning, 2}}, Minimum: map[string]float64{recipeES: 97, recipeLightning: 37}}}
	x, err = p.Recreate(ctx, g, p.in.Item, Economics{})
	if err != nil || !x.Result.Complete || !slices.Equal(x.Goals.Keep, []string{recipeLightning}) || len(g.Rules.Minimum) != 2 {
		t.Fatal("alternative lock", err, x.Goals, x.Result.Message)
	}
}

func TestRecreateBramble(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: brambleItem(t), Engine: engine(t)})
	if err != nil {
		t.Fatal(err)
	}
	g, err := p.Recipe(nil)
	if err != nil || len(g.Add) != 6 {
		t.Fatal(g, err)
	}
	if b := p.Blank(); b.BaseType != "Assassin Garb" || b.ItemLevel != 80 || b.Quality != 0 || b.RuneSockets != 0 || len(b.Properties) > 0 || len(b.Mods) > 0 {
		t.Fatal("kept enhancements", b)
	}
	x, err := p.Recreate(ctx, g, p.in.Item, Economics{})
	if err != nil || !x.Result.Complete || len(x.Goals.Keep) != 6 {
		t.Fatal("checked body", x.Goals, err, x.Result.Message)
	}
}

func TestRecreateUnavailable(t *testing.T) {
	p := recipeTiara(t)
	g := GoalSet{Add: []Goal{{"suffix|Unavailable", 1}}}
	ctx := context.Background()
	x, err := p.Recreate(ctx, g, p.Blank(), Economics{})
	if err != nil || x.Result.Message == "" || x.Result.Complete || x.Found {
		t.Fatal("missing modifier", x.Result.Message, err)
	}
	if _, err := p.Recreate(ctx, g, p.Blank(), Economics{Initial: -1}); err == nil {
		t.Fatal("negative purchase")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Recreate(cancelled, g, p.Blank(), Economics{}); err != context.Canceled {
		t.Fatal("cancellation", err)
	}
	g = GoalSet{Keep: []string{recipeES}, LockedRolls: map[string]string{recipeES: "changed"}}
	if _, err := p.Recipe(&g); err == nil {
		t.Fatal("stale saved lock")
	}
}
