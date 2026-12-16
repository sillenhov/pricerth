package price

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/modvalue"
)

// The interpolated weighted quantile.

// interpolatedQuantile places each listing at the middle of its weight
// (p_i = (C_{i−1} + w_i/2) / W, sorted by value) and interpolates between
// the two neighbours of q; below the first position it is the first, above
// the last the last.
func TestInterpolatedQuantile(t *testing.T) {
	vs := []float64{3, 0, 2, 1} // sorted: 0 (at 1), 1 (at 3), 2 (at 2), 3 (at 0)
	ws := []float64{1, 1, 1, 1} // positions 0.125, 0.375, 0.625, 0.875
	for _, c := range []struct {
		q      float64
		lo, hi int
		frac   float64
	}{
		{0.05, 1, 1, 0},      // below the first position
		{0.125, 1, 1, 0},     // on it
		{0.25, 1, 3, 0.5},    // halfway between 0 and 1
		{0.375, 3, 3, 0},     // exactly on a position: that listing
		{0.5, 3, 2, 0.5},     // halfway between 1 and 2
		{0.6, 3, 2, 0.9},     // nearer the upper one; Sets stays the lower
		{0.95, 0, 0, 0},      // above the last
		{0.875, 0, 0, 0},     // on the last
		{0.0, 1, 1, 0},       // q = 0
		{1.0, 0, 0, 0},       // q = 1
		{0.20, 1, 3, 0.3},    // 0.125 + 0.3 × 0.25
		{0.8125, 2, 0, 0.75}, // between 2 and 3
	} {
		lo, hi, frac := interpolatedQuantile(vs, ws, c.q)
		if lo != c.lo || hi != c.hi || math.Abs(frac-c.frac) > 1e-9 {
			t.Errorf("q %.4f: %d %d %.4f, want %d %d %.4f", c.q, lo, hi, frac, c.lo, c.hi, c.frac)
		}
	}
	// Unequal weights: a heavy cheap listing holds most of the mass, so the
	// next position is far to the right of it.
	lo, hi, frac := interpolatedQuantile([]float64{0, 1, 2}, []float64{0.45, 0.01, 1}, 0.2)
	// W 1.46; positions 0.154, 0.312, 0.661: q 0.2 is 0.29 of the way to the second
	if lo != 0 || hi != 1 || math.Abs(frac-(0.2-0.225/1.46)/((0.455/1.46)-(0.225/1.46))) > 1e-9 {
		t.Errorf("heavy cheap listing: %d %d %.4f", lo, hi, frac)
	}
	// A listing without weight (a fresh outlier set aside) has no position:
	// it is never a neighbour.
	if lo, hi, frac := interpolatedQuantile([]float64{-2, 1, 2}, []float64{0, 1, 1}, 0.2); lo != 1 || hi != 1 || frac != 0 {
		t.Errorf("zero weight below: %d %d %.4f, want 1 1 0", lo, hi, frac)
	}
	if lo, hi, frac := interpolatedQuantile([]float64{1, 1.5, 2}, []float64{1, 0, 1}, 0.5); lo != 0 || hi != 2 || math.Abs(frac-0.5) > 1e-9 {
		t.Errorf("zero weight between: %d %d %.4f, want 0 2 0.5", lo, hi, frac)
	}
	// Equal values interpolate to that value; one listing is itself.
	if lo, hi, _ := interpolatedQuantile([]float64{5}, []float64{0.3}, 0.4); lo != 0 || hi != 0 {
		t.Errorf("one listing: %d %d", lo, hi)
	}
}

// qRow is one listing of a recorded live pool: its ask (divine), deficit,
// surplus, listing-only units, units and age (hours).
type qRow struct{ divine, d, p, extra, units, age float64 }

func qPool(now time.Time, rows []qRow) []Listing {
	var ls []Listing
	for _, r := range rows {
		ls = append(ls, Listing{Amount: r.divine, Currency: "divine", Divine: r.divine, Status: ListingUsed,
			Indexed: now.Add(-time.Duration(r.age * float64(time.Hour))),
			Cmp:     &Comparison{Deficit: r.d, Surplus: r.p, Score: r.p - r.d, ListingOnly: r.extra, Units: r.units}})
	}
	return ls
}

// The live evidence (tune/eval_t15pre and eval_t17pre, a ring that sold at
// 0.28 div): the same pool but for three listings read 0.63 div, then
// 1.73 div, because the single-listing quantile stepped over the 0.78-div
// listing (weight 0.011) to the 2-div ones.
var (
	morbidHold1 = []qRow{
		{0.3727, .65, .24, 0, 3.15, 8.8}, {0.7764, .52, 1.61, 1.50, 4.95, 4.4},
		{2, .30, 1.06, .60, 4.58, 10.7}, {2, .30, .85, 0, 4.22, 4.1}, {2, .60, .45, .35, 3.65, 30.2},
		{2, .52, .55, 0, 3.73, 2.3}, {3, .36, 1.08, .60, 4.58, 19.8}, {3, .38, 1.02, .40, 4.60, 13.1},
		{3, .34, .67, 0, 4.15, 20.2}, {4, .60, .79, .42, 3.30, 12.3},
	}
	morbidHold2 = []qRow{
		{0.3784, .65, .24, 0, 3.15, 8.8}, {0.7884, .52, 1.61, 1.50, 4.95, 4.4},
		{2, .52, .55, 0, 3.73, 2.3}, {2, .30, .85, 0, 4.22, 4.1}, {2, .60, .45, .35, 3.65, 30.2},
		{3, .38, 1.02, .40, 4.60, 13.1}, {3, .36, 1.08, .60, 4.58, 19.8}, {4, .60, .79, .42, 3.30, 12.4},
		{8, .36, .17, 0, 4.22, 2.3},
	}
)

func TestInterpolatedQuantileMorbidHold(t *testing.T) {
	single, interp := defaultParams(), defaultParams()
	single.InterpolatedQuantile, interp.InterpolatedQuantile = false, true
	est := func(rows []qRow, p estParams) poolEstimate {
		return estimatePoolWith(qPool(poolNow, rows), "Rings", poolNow, p)
	}
	// The single-listing rule reproduces the jump.
	a, b := est(morbidHold1, single), est(morbidHold2, single)
	if math.Abs(a.Value/0.6275-1) > 0.05 || math.Abs(b.Value/1.726-1) > 0.05 {
		t.Errorf("single listing: %.4f → %.4f div, want about 0.63 → 1.73", a.Value, b.Value)
	}
	// The interpolated rule moves by much less.
	a, b = est(morbidHold1, interp), est(morbidHold2, interp)
	t.Logf("interpolated: %.4f [%.4f–%.4f] → %.4f [%.4f–%.4f] div", a.Value, a.Low, a.High, b.Value, b.Low, b.High)
	if r := math.Max(a.Value, b.Value) / math.Min(a.Value, b.Value); r > 1.5 || a.Value <= 0 {
		t.Errorf("interpolated: %.4f → %.4f div (%.2f×), want within 1.5×", a.Value, b.Value, r)
	}
	for _, e := range []poolEstimate{a, b} {
		if e.Low > e.Value || e.High < e.Value || e.Sets < 0 {
			t.Errorf("range %.4f–%.4f around %.4f, sets %d", e.Low, e.High, e.Value, e.Sets)
		}
	}
	// One listing more or less (each removed in turn) moves it by less
	// than the single-listing rule does.
	if s, si := poolSpread(qPool(poolNow, morbidHold1), "Rings", poolNow, single), poolSpread(qPool(poolNow, morbidHold1), "Rings", poolNow, interp); si >= s {
		t.Errorf("one-listing spread: interpolated %.2f×, single listing %.2f×", si, s)
	}
}

// poolSpread is the pool's one-listing spread: the largest ratio between
// two estimates of the pool with one of its listings removed (each in
// turn); 0 with fewer than 4 pooled listings or an estimate of 0.
func poolSpread(ls []Listing, class string, now time.Time, p estParams) float64 {
	var at []int
	for i, l := range ls {
		if inPool(l) {
			at = append(at, i)
		}
	}
	if len(at) < 4 {
		return 0
	}
	lo, hi := math.Inf(1), 0.0
	for _, k := range at {
		rest := slices.Delete(slices.Clone(ls), k, k+1)
		v := estimatePoolWith(rest, class, now, p).Value
		if v <= 0 {
			return 0
		}
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	return hi / lo
}

// spreadRow is one pool's one-listing spread under the single-listing
// quantile and the interpolated one, by the full pool's confidence.
type spreadRow struct {
	conf           Confidence
	single, interp float64
}

// spreadOf is the pool's spreadRow; false with fewer than 4 pooled
// listings or without an estimate.
func spreadOf(ls []Listing, class string, now time.Time) (spreadRow, bool) {
	single, interp := defaultParams(), defaultParams()
	single.InterpolatedQuantile, interp.InterpolatedQuantile = false, true
	e := estimatePoolWith(slices.Clone(ls), class, now, single)
	a, b := poolSpread(ls, class, now, single), poolSpread(ls, class, now, interp)
	if e.Value <= 0 || a == 0 || b == 0 {
		return spreadRow{}, false
	}
	return spreadRow{conf: e.Confidence, single: a, interp: b}, true
}

// writeSpreadTable writes the median and the 90th percentile (linear
// interpolation) of the spreads, in all and by confidence.
func writeSpreadTable(out *strings.Builder, title string, rows []spreadRow) {
	fmt.Fprintf(out, "\n== one-listing spread (round 13, Part Q), %s: the largest ratio between two estimates of a pool "+
		"with one listing removed; pools with >= 4 pooled listings\n", title)
	fmt.Fprintf(out, "  %-7s %4s | %-21s | %-21s | %s\n", "conf", "n", "single listing med/p90", "interpolated med/p90", "pools wider / narrower")
	for _, conf := range []Confidence{"", ConfidenceHigh, ConfidenceMedium, ConfidenceLow} {
		var a, b []float64
		wider, narrower := 0, 0
		for _, r := range rows {
			if conf != "" && r.conf != conf {
				continue
			}
			a, b = append(a, r.single), append(b, r.interp)
			switch {
			case r.interp > r.single*(1+1e-9):
				wider++
			case r.interp < r.single*(1-1e-9):
				narrower++
			}
		}
		name := string(conf)
		if conf == "" {
			name = "all"
		}
		if len(a) == 0 {
			fmt.Fprintf(out, "  %-7s %4d |\n", name, 0)
			continue
		}
		slices.Sort(a)
		slices.Sort(b)
		fmt.Fprintf(out, "  %-7s %4d | %8.2fx %10.2fx | %8.2fx %10.2fx | %d / %d\n", name, len(a),
			median(a), quantile(a, 0.9), median(b), quantile(b, 0.9), wider, narrower)
	}
}

// TestPoolSpread measures the one-listing spread on the recorded pools of
// testdata (pools, weapon_pools, compared_pools) and, with
// PRICERTH_LIVE_EVAL (comma-separated --json result files of the live runs,
// one result a line), on the pools of those results ("compared"; no item
// details: one slope; now = the newest listing's index time + 1 h). The
// table goes to PRICERTH_SPREAD_OUT when set.
func TestPoolSpread(t *testing.T) {
	var out strings.Builder
	var rows []spreadRow
	add := func(name string, ls []Listing, class string, now time.Time) {
		r, ok := spreadOf(ls, class, now)
		if !ok {
			return
		}
		rows = append(rows, r)
		fmt.Fprintf(&out, "  %-40s %-6s single %6.2fx interpolated %6.2fx\n", name, r.conf, r.single, r.interp)
	}
	out.WriteString("recorded pools (testdata):\n")
	for _, name := range poolNames {
		class, mine, ls := loadPool(t, filepath.Join("testdata", "pools", name+".json"))
		for i := range ls {
			c := compareIn(class, mine, ls[i].Item)
			ls[i].Cmp = &c
		}
		add(name, ls, class, poolNow)
	}
	matcher := snapshotStats(t)
	entries, err := os.ReadDir(filepath.Join("testdata", "weapon_pools"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range entries {
		name, ok := strings.CutSuffix(f.Name(), ".pool.json")
		if !ok {
			continue
		}
		class, _, ls := loadPool(t, filepath.Join("testdata", "weapon_pools", f.Name()))
		mine := mineSummaryWith(weaponPoolItem(t, name), matcher, modvalue.Default())
		for i := range ls {
			c := compareIn(class, mine, ls[i].Item)
			ls[i].Cmp = &c
		}
		add(name, ls, class, poolNow)
	}
	compared, err := os.ReadDir(filepath.Join("testdata", "compared_pools"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range compared {
		name := strings.TrimSuffix(f.Name(), ".json")
		cp, ls := loadComparedPool(t, name)
		add(name, ls, cp.Class, cp.Now)
	}
	writeSpreadTable(&out, "recorded pools (testdata)", rows)
	// A measurement only: the table is produced for every recorded pool; which rule is better is
	// spec 9.12's, not this test's.
	if len(rows) != 14 || !strings.Contains(out.String(), "single listing med/p90") {
		t.Errorf("%d recorded pools in the spread table, want 14", len(rows))
	}

	if files := os.Getenv("PRICERTH_LIVE_EVAL"); files != "" {
		var live []spreadRow
		for _, path := range strings.Split(files, ",") {
			live = append(live, liveSpreads(t, path)...)
		}
		writeSpreadTable(&out, "pools of the live runs ("+files+")", live)
		writeSpreadTable(&out, "all of the above", append(slices.Clone(rows), live...))
	}
	if path := os.Getenv("PRICERTH_SPREAD_OUT"); path != "" {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("\n" + out.String())
}

// liveSpreads is the spreadRow of every result in a --json result file
// (one a line) whose pool has at least 4 listings. Listing ids are not read.
func liveSpreads(t *testing.T, path string) []spreadRow {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []spreadRow
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var rec struct {
			Result struct {
				Item     struct{ Class string }
				Compared []struct {
					Divine, Deficit, Surplus, Extra, Units float64
					Status                                 string
					Indexed                                time.Time
				}
			}
		}
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
		var ls []Listing
		var now time.Time
		for _, c := range rec.Result.Compared {
			ls = append(ls, Listing{Amount: c.Divine, Currency: "divine", Divine: c.Divine, Status: ListingStatus(c.Status), Indexed: c.Indexed,
				Cmp: &Comparison{Deficit: c.Deficit, Surplus: c.Surplus, Score: c.Surplus - c.Deficit, ListingOnly: c.Extra, Units: c.Units}})
			if c.Indexed.After(now) {
				now = c.Indexed
			}
		}
		if r, ok := spreadOf(ls, rec.Result.Item.Class, now.Add(time.Hour)); ok {
			rows = append(rows, r)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return rows
}

// The reason the interpolated quantile is a variant that is off. A listing's position is the
// middle of its weight, so the cheapest listing sits near 0 however small its weight: one
// listing like yours at 10 div and a far one (D = 3, weight e⁻⁹) at 0.1 div read 0.95 div
// interpolated. The shipped step rule reads 10.
func TestInterpolatedQuantileWeightlessAnchor(t *testing.T) {
	ls := func() []Listing { return []Listing{cl(10, 0, 0, 3*time.Hour), cl(0.1, 3, 0, 3*time.Hour)} }
	if e := pool(ls()); e.Value != 10 || e.Sets != 0 {
		t.Errorf("shipped: %.4f div, sets %d; want 10 from the listing like yours", e.Value, e.Sets)
	}
	if e := withParams(ls(), func(p *estParams) { p.InterpolatedQuantile = true }); e.Value >= 1 {
		t.Errorf("interpolated variant: %.4f div; want below 1 (the far listing anchors it)", e.Value)
	}
}
