package price

import (
	"math"
	"os"
	"testing"

	"pricerth/internal/modvalue"
)

// Learn a bounded log-price correction from previous listings. The inputs
// are known at check time. The target's own ask and fate never enter them.
// This is an offline experiment. Runtime estimates do not train on user data.
type marketExample struct {
	x        [7]float64
	residual float64
	gone     bool
	pool     int
	e        poolEstimate
}

func example(e poolEstimate, ask float64, gone bool, pool int) marketExample {
	x := [7]float64{1, math.Log10(1 + e.Support), math.Log10(e.Q3 / e.Q1), math.Log10(e.Q1 / e.Value), e.Slope, math.Log10(e.Value), float64(e.Like) / float64(e.N)}
	return marketExample{x, math.Log10(ask / e.Value), gone, pool, e}
}

// Cyclic coordinate descent for ridge regression. Penalise deviations
// from the existing estimate, particularly with small training sets.
func trainCorrection(train []marketExample) [7]float64 {
	var b [7]float64
	errors := make([]float64, len(train))
	for i, r := range train {
		errors[i] = r.residual
	}
	for range 40 {
		for j := range b {
			num, den := 0., float64(len(train))*.15
			for i, t := range train {
				x := t.x[j]
				num += x * (errors[i] + b[j]*x)
				den += x * x
			}
			if den == 0 {
				continue
			}
			next := num / den
			for i, t := range train {
				errors[i] -= (next - b[j]) * t.x[j]
			}
			b[j] = next
		}
	}
	return b
}

func predictCorrection(b [7]float64, r marketExample) float64 {
	if r.e.Basis != BasisSimilar {
		return 0
	}
	var z float64
	for j, x := range r.x {
		z += b[j] * x
	}
	return max(-.15, min(.15, z))
}

// Hold out the entire search pool and any pool sharing even one of its
// listings. This prevents a target from leaking in as a peer of a training row.
func trainingRows(rows []marketExample, pools []calibPool, hold int) []marketExample {
	ids := map[string]bool{}
	for _, l := range pools[hold].members {
		ids[l.ID] = true
	}
	blocked := map[int]bool{hold: true}
	for i, p := range pools {
		for _, l := range p.members {
			if ids[l.ID] {
				blocked[i] = true
				break
			}
		}
	}
	var train []marketExample
	for _, r := range rows {
		if r.gone && !blocked[r.pool] {
			train = append(train, r)
		}
	}
	return train
}

func TestMarketModelNoLeakage(t *testing.T) {
	pools := []calibPool{{members: []calibListing{{ID: "a"}}}, {members: []calibListing{{ID: "a"}, {ID: "b"}}}, {members: []calibListing{{ID: "c"}}}}
	rows := []marketExample{{pool: 0, gone: true}, {pool: 1, gone: true}, {pool: 2}, {pool: 2, gone: true, residual: 1, x: [7]float64{1}, e: poolEstimate{Basis: BasisSimilar}}}
	train := trainingRows(rows, pools, 0)
	if len(train) != 1 || train[0].pool != 2 || !train[0].gone {
		t.Fatal(train)
	}
	b := trainCorrection(train)
	if predictCorrection(b, train[0]) != .15 || predictCorrection(b, rows[0]) != 0 || trainCorrection(nil) != [7]float64{} {
		t.Fatal(b)
	}
}

type marketScore struct {
	n, within, unchanged, over, under int
	err                               float64
}

func (s *marketScore) add(gone bool, d float64) {
	if gone {
		s.n++
		s.err += math.Abs(d)
		if math.Abs(d) <= math.Log10(2) {
			s.within++
		}
		if d > math.Log10(2) {
			s.under++
		}
	} else {
		s.unchanged++
		if d < -math.Log10(2) {
			s.over++
		}
	}
}
func TestEvaluateMarketModel(t *testing.T) {
	dir := os.Getenv("PRICERTH_CALIB_DIR")
	if dir == "" {
		t.Skip("set PRICERTH_CALIB_DIR to a recorded sample")
	}
	pools := loadCalibPools(t, dir)
	byName := map[string]int{}
	for i, p := range pools {
		byName[p.name] = i
	}
	var rows []marketExample
	missing := 0
	calibCasePools(pools, modvalue.DefaultOpenSlotValue, func(p calibPool, y int, fate string, ls []Listing) {
		e := estimatePoolWith(ls, p.class, poolNow, defaultParams())
		if e.Value <= 0 {
			missing++
			return
		}
		rows = append(rows, example(e, p.members[y].Divine, fate == "sold", byName[p.name]))
	})
	if len(rows) == 0 {
		t.Fatal("no examples")
	}
	fits := make([][7]float64, len(pools))
	for i := range pools {
		fits[i] = trainCorrection(trainingRows(rows, pools, i))
	}
	scores := map[string]*marketScore{}
	for _, r := range rows {
		for _, name := range []string{"baseline", "ridge", "before " + string(r.e.OriginalConfidence), "after " + string(r.e.Confidence)} {
			if scores[name] == nil {
				scores[name] = &marketScore{}
			}
			d := r.residual
			if name == "ridge" {
				d -= predictCorrection(fits[r.pool], r)
			}
			scores[name].add(r.gone, d)
		}
	}
	t.Logf("%d held-out pools, %d estimates, %d missing. Disappeared listings are a proxy only.", len(pools), len(rows), missing)
	for _, name := range []string{"baseline", "ridge", "before high", "after high", "before medium", "after medium", "before low", "after low"} {
		if s := scores[name]; s != nil {
			t.Logf("%-14s gone: within 2x %d/%d, log10 MAE %.4f, below half %d. Unchanged: over twice ask %d/%d", name, s.within, s.n, s.err/float64(max(1, s.n)), s.under, s.over, s.unchanged)
		}
	}
}
