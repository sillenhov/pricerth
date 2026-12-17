package craft

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestResumeRecovery(t *testing.T) {
	p, err := NewTargetPlanner(t.Context(), Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{Keep: []string{"prefix|#% increased Energy Shield"}, Remove: []string{"suffix|+#% to Lightning Resistance"}, Add: []Goal{{"prefix|+# to maximum Energy Shield", 1}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var work SearchWork
	j := &SearchJournal{OnLayer: func(n int) {
		if n == 4 {
			cancel()
		}
	}, Save: func(w SearchWork) error { work = w; return nil }}
	if _, err := p.ContinueTrials(ctx, g, 10, 12, j); !errors.Is(err, context.Canceled) || len(work.Layers) != 4 {
		t.Fatal(err, len(work.Layers))
	}
	got, err := p.ContinueTrials(t.Context(), g, 10, 12, &SearchJournal{Saved: work})
	if err != nil || got.Resumed != 4 || got.Ordinary == nil {
		t.Fatal(err, got.Resumed)
	}
	got.Resumed = 0
	full, err := p.ExploreTrials(t.Context(), g, 10, 12)
	if err != nil || !reflect.DeepEqual(got, full) {
		t.Fatalf("resumed and fresh results differ %+v %+v", got.Ordinary, full.Ordinary)
	}
	wrong, err := p.ContinueTrials(t.Context(), g, 7, 12, &SearchJournal{Saved: work})
	if err != nil || wrong.Resumed != 0 {
		t.Fatal(err, wrong.Resumed)
	}
}
