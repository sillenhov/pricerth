package craft

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// ---- a thin pool is widened before anything is valued (spec Revision 7) ------------------

var (
	thinModel = ValueModel{Slope: 0.15, Listings: 10, Fitted: 0.08, HasFit: true, Now: 0.35}
	wideModel = ValueModel{Slope: 0.61, Listings: 37, Fitted: 0.67, HasFit: true, Now: 0.35}
)

// widening is a fake whose Widen sends one search that adds 27 listings and turns the thin model into
// the wide one.
func widening(t *testing.T) (modelled, *fake) {
	t.Helper()
	f := &fake{value: lowFire(0.95), costs: direCosts}
	model := thinModel
	f.widen = func(context.Context, func(time.Duration)) (int, []string, error) {
		model = wideModel
		return 27, []string{"without +158 total maximum Mana: 37 listings, 27 added"}, nil
	}
	return modelled{f, func() ValueModel { return model }}, f
}

// Widen runs once, before the first valuation; the progress line shows while it runs, before any
// valuing line; what it sent is in --debug's searches, and the value model is the one after it.
func TestAdviseWidenFirst(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	v, f := widening(t)
	var statuses []string
	a := advise(t, Inputs{Item: p, Value: v, Widen: true, Report: func(s string, _ *Advice) { statuses = append(statuses, s) }})
	if f.widened != 1 || f.before != 0 || f.sawItem() == 0 {
		t.Errorf("Widen called %d times after %d valuations (%d in all); want once, before any", f.widened, f.before, f.sawItem())
	}
	w := slices.Index(statuses, statusWidening)
	first := slices.IndexFunc(statuses, func(s string) bool { return strings.HasPrefix(s, "Valuing outcomes") })
	if w < 0 || first < w || strings.Count(strings.Join(statuses, "\n"), statusWidening) != 1 {
		t.Errorf("statuses %q: want %q once, before the first valuing line", statuses, statusWidening)
	}
	if !slices.Equal(a.Searches, []string{"without +158 total maximum Mana: 37 listings, 27 added"}) {
		t.Errorf("searches %q", a.Searches)
	}
	if a.Model == nil || *a.Model != wideModel {
		t.Errorf("value model %+v, want the widened one %+v", a.Model, wideModel)
	}
	if !a.Final || f.searched != 0 {
		t.Errorf("Final %v, %d targeted searches; want true, 0", a.Final, f.searched)
	}
	d := debugText(t, a)
	if !strings.Contains(d, "--- searches ---\nwithout +158 total maximum Mana: 37 listings, 27 added") {
		t.Errorf("--debug has no search line:\n%s", d)
	}
}

// Widen false (offline, and the tests' default): Widen is not called and nothing says it was.
func TestAdviseWidenNotCalled(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	v, f := widening(t)
	var statuses []string
	a := advise(t, Inputs{Item: p, Value: v, Report: func(s string, _ *Advice) { statuses = append(statuses, s) }})
	if f.widened != 0 || slices.Contains(statuses, statusWidening) || len(a.Searches) != 0 || *a.Model != thinModel {
		t.Errorf("%d Widen calls, statuses %q, searches %q, model %+v; want none and the thin model", f.widened, statuses, a.Searches, a.Model)
	}
	if d := debugText(t, a); !strings.Contains(d, "--- searches ---\nnone") {
		t.Errorf("--debug:\n%s", d)
	}
}

// The progress line shows for a thin pool, the test Widen applies itself: a pool that is not
// thin shows nothing (Widen is still asked, and sends nothing); a thin one shows it, rate-limit
// waits after it. A Valuer that cannot say whether a search can be sent (no CanWiden) shows it
// for a thin pool even when Widen then sends nothing; TestAdviseWidenCanWiden is the Valuer that
// can say.
func TestAdviseWidenProgress(t *testing.T) {
	if testing.Short() {
		t.Skip("several full advices; slow under -race")
	}
	p := item(t, "ring_dire_nail.txt")
	for _, c := range []struct {
		name   string
		model  ValueModel
		added  int
		tried  []string
		waited bool
		line   bool
	}{
		{"wide pool, nothing sent", wideModel, 0, nil, false, false},
		{"thin pool, a search adds listings", thinModel, 4, []string{"near: 4 listings, 4 added"}, false, true},
		{"thin pool, a search adds none", thinModel, 0, []string{"near: 0 listings, 0 added"}, false, true},
		{"thin pool, nothing sent, no CanWiden", thinModel, 0, nil, false, true},
		{"no fitted slope, wait then a search", ValueModel{Slope: 0.15, Listings: 20, Now: 0.35}, 9, []string{"near: 9 listings, 9 added"}, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{value: lowFire(0.95), costs: direCosts}
			f.widen = func(_ context.Context, wait func(time.Duration)) (int, []string, error) {
				if c.waited {
					wait(2500 * time.Millisecond)
				}
				return c.added, c.tried, nil
			}
			var statuses []string
			advise(t, Inputs{Item: p, Value: modelled{f, func() ValueModel { return c.model }}, Widen: true,
				Report: func(s string, _ *Advice) { statuses = append(statuses, s) }})
			if got := slices.Contains(statuses, statusWidening); got != c.line || f.widened != 1 {
				t.Errorf("statuses %q (%d Widen calls): widening line %v, want %v", statuses, f.widened, got, c.line)
			}
			if c.waited {
				w := slices.Index(statuses, statusWidening)
				if w < 0 || w+1 >= len(statuses) || statuses[w+1] != fmt.Sprintf(statusWaiting, 3) {
					t.Errorf("statuses %q: want the rate-limit wait right after the widening line", statuses)
				}
			}
		})
	}
}

// An error from Widen is not the advice's: the advice is the one without widening, and --debug says why.
func TestAdviseWidenError(t *testing.T) {
	if testing.Short() {
		t.Skip("several full advices; slow under -race")
	}
	p := item(t, "ring_dire_nail.txt")
	plain := advise(t, Inputs{Item: p, Value: &fake{value: lowFire(0.95), costs: direCosts}})
	f := &fake{value: lowFire(0.95), costs: direCosts}
	f.widen = func(context.Context, func(time.Duration)) (int, []string, error) {
		return 0, nil, errors.New("trade search: 503 Service Unavailable")
	}
	a := advise(t, Inputs{Item: p, Value: f, Widen: true})
	if a.Verdict != plain.Verdict || visible(Render(a, money)) != visible(Render(plain, money)) {
		t.Errorf("with a failing Widen:\n%s\nwithout:\n%s", visible(Render(a, money)), visible(Render(plain, money)))
	}
	if !slices.Equal(a.Searches, []string{"widening stopped: trade search: 503 Service Unavailable"}) {
		t.Errorf("searches %q", a.Searches)
	}
	if d := debugText(t, a); !strings.Contains(d, "--- searches ---\nwidening stopped: trade search: 503 Service Unavailable") {
		t.Errorf("--debug:\n%s", d)
	}
	// A search that was sent before the error is listed too.
	g := &fake{value: lowFire(0.95), costs: direCosts}
	g.widen = func(context.Context, func(time.Duration)) (int, []string, error) {
		return 0, []string{"near: 0 listings, 0 added"}, errors.New("trade search: 429 Too Many Requests")
	}
	if b := advise(t, Inputs{Item: p, Value: g, Widen: true}); !slices.Equal(b.Searches, []string{"near: 0 listings, 0 added", "widening stopped: trade search: 429 Too Many Requests"}) {
		t.Errorf("searches %q", b.Searches)
	}
}

// Closing the panel cancels a running widening search: Advise ends with the context's error and values
// nothing.
func TestAdviseWidenCancel(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fake{value: lowFire(0.95), costs: direCosts}
	started := make(chan struct{})
	f.widen = func(ctx context.Context, _ func(time.Duration)) (int, []string, error) {
		close(started)
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-time.After(10 * time.Second):
			return 0, nil, errors.New("not cancelled")
		}
	}
	go func() {
		<-started
		cancel()
	}()
	var after []string
	a, err := Advise(ctx, Inputs{Item: p, Engine: engine(t), Value: f, Widen: true, Report: func(s string, _ *Advice) {
		if ctx.Err() != nil {
			after = append(after, s)
		}
	}})
	if !errors.Is(err, context.Canceled) || a != nil {
		t.Fatalf("Advise = %v, %v; want nil, context.Canceled", a, err)
	}
	if f.sawItem() != 0 || len(after) != 0 {
		t.Errorf("%d valuations, statuses after the cancel %q; want none", f.sawItem(), after)
	}
}

// debugText is a's --debug output.
func debugText(t *testing.T, a *Advice) string {
	t.Helper()
	var b strings.Builder
	if err := Debug(&b, a, money); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
