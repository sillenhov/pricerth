package price

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/modvalue"
)

// Calibration of the estimator on recorded pools whose listings were
// fetched again later (leave one out). Skipped unless PRICERTH_CALIB_DIR names
// the data: manifest.json ([{file, class}]), the pool dumps (Mine,
// Attempts[].Listings[]) and alive.json ({id: {alive, amount, currency}}).
// The table goes to the file PRICERTH_CALIB_OUT, else to the test log.
//
// For every listing Y that sold (gone on the re-fetch) or is stuck (alive at
// the same price and listed ≥ 6 h): Y's item is the user's item and the other
// listings of its pool are the pool; x = log10(estimate / Y's price). Sold is
// right when x ≥ −0.02, stuck when x ≤ +0.02; a gross miss is sold with
// x < −0.301 or stuck with x > +0.301.

const (
	calibStuckAge = 6 // hours: an unchanged listing at least this old is stuck
	calibRight    = 0.02
	calibGross    = 0.301
	calibWorst    = 20
)

type calibListing struct {
	ID       string
	Amount   float64
	Currency string
	Divine   float64
	AgeHours float64
	Item     *ItemSummary
}

type calibPool struct {
	name, class string
	members     []calibListing
	fates       []string // "sold", "stuck" or "" (skipped), by member
}

// calibVariant is the open slot weight and the estimator's parameters; the
// roles are the built-in ones.
type calibVariant struct {
	name   string
	slot   float64
	params estParams
}

// calibCase is one estimate of a sold or stuck listing.
type calibCase struct {
	pool, class, fate string
	price, age        float64 // the member's own price (divine) and age (hours)
	est, x            float64
	support           float64
	conf              Confidence // the estimate's confidence, stuck rule included
	supportConf       Confidence // from support alone (before the stuck rule)
	stuck             bool       // the stuck rule fired
	basis             Basis      // what the estimate claims (similar, above: "over", below: "under")
	heavy             []calibHeavy
}

// calibHeavy is one of the listings with the largest weight.
type calibHeavy struct{ price, d, p, age float64 }

func TestCalibration(t *testing.T) {
	dir := os.Getenv("PRICERTH_CALIB_DIR")
	if dir == "" {
		t.Skip("PRICERTH_CALIB_DIR not set")
	}
	pools := loadCalibPools(t, dir)
	var out strings.Builder
	fmt.Fprintf(&out, "Calibration on %s: leave one out over %d pools\n", dir, len(pools))
	fmt.Fprintf(&out, "sold right: x >= -%.2f; stuck right: x <= +%.2f; gross: sold x < -%.3f or stuck x > +%.3f (x = log10 estimate/price)\n",
		calibRight, calibRight, calibGross, calibGross)
	fmt.Fprintf(&out, "roles: built-in (mana regeneration minor); confidence: low < %.1f <= medium < %.1f <= high by support, "+
		"then the stuck rule lowers medium to low (the \"conf\" lines); the \"gross\" lines split the confidence from support alone "+
		"by whether the stuck rule fired\n\n", SupportMid, SupportDense)
	for _, p := range pools {
		var sold, stuck int
		for _, f := range p.fates {
			switch f {
			case "sold":
				sold++
			case "stuck":
				stuck++
			}
		}
		fmt.Fprintf(&out, "pool %-50s %-13s members %3d sold %2d stuck %2d\n", p.name, p.class, len(p.members), sold, stuck)
	}
	out.WriteString("\n")

	var final []calibCase
	for _, v := range calibVariants() {
		cases, none := runCalibVariant(pools, v)
		writeCalibVariant(&out, v, cases, none)
		if v.name == "final" {
			final = cases
		}
	}
	writeCalibThin(&out, pools, calibVariants()[0])
	writeCalibSpread(&out, pools)
	writeCalibWorst(&out, "final", final)
	if path := os.Getenv("PRICERTH_CALIB_OUT"); path != "" {
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("calibration table written to %s", path)
		return
	}
	t.Log("\n" + out.String())
}

// calibVariants compares the shipped constants with each candidate and combinations of outlier
// removal, bounded correction, the slope floor and surplus weight.
func calibVariants() []calibVariant {
	round1 := defaultParams()
	round1.MaxCorrection, round1.FreshAge, round1.FreshFactor, round1.SlopeMin, round1.SurplusWeight = 0, 0, 0, 0.5, 1
	// The historical baselines run on their rounds' estimator: no A2 and the single-listing
	// quantile, whatever defaultParams ships.
	round1.BetterMargin, round1.InterpolatedQuantile = 0, false
	round1.SlopeThin = 1 // before revision 5 (spec 9.5): the variants of rounds 1 and 2 as they were
	variant := func(name string, set ...func(*estParams)) calibVariant {
		p := round1
		for _, s := range set {
			s(&p)
		}
		return calibVariant{name: name, slot: modvalue.DefaultOpenSlotValue, params: p}
	}
	d1 := func(p *estParams) { p.FreshAge, p.FreshFactor = time.Hour, 0.5 }
	d2 := func(c float64) func(*estParams) { return func(p *estParams) { p.MaxCorrection = c } }
	d3 := func(p *estParams) { p.SlopeMin = 0 }
	sw := func(w float64) func(*estParams) { return func(p *estParams) { p.SurplusWeight = w } }
	vs := []calibVariant{{name: "final", slot: modvalue.DefaultOpenSlotValue, params: defaultParams()}}
	// The rules A2 (a clearly better listing bounds the estimate), A3 (a long-unsold close
	// listing bounds it at stuckCapFactor × its adjusted ask) and A4 (the bandwidth follows the
	// nearest listing), each alone on the estimator without them, and together.
	r11 := defaultParams()
	r11.BetterMargin, r11.StuckCapFactor, r11.AdaptiveBandwidth = 0, 0, false
	r11.InterpolatedQuantile = false
	r12 := func(name string, a2, a3, a4 bool) calibVariant {
		p := r11
		if a2 {
			p.BetterMargin = BetterMargin
		}
		if a3 {
			p.StuckCapFactor = stuckCapFactor
		}
		p.AdaptiveBandwidth = a4
		return calibVariant{name: name, slot: modvalue.DefaultOpenSlotValue, params: p}
	}
	vs = append(vs, r12("r12 none (round 11)", false, false, false), r12("r12 A2 better bound", true, false, false),
		r12("r12 A3 stuck cap", false, true, false), r12("r12 A4 bandwidth", false, false, true),
		r12("r12 A2+A3", true, true, false), r12("r12 A2+A4", true, false, true), r12("r12 A3+A4", false, true, true),
		r12("r12 A2+A3+A4", true, true, true))
	// The estimate from the one listing whose cumulative weight reaches the quantile, or
	// interpolated between the two around it; each on the shipped constants otherwise.
	for _, on := range []bool{false, true} {
		p := defaultParams()
		p.InterpolatedQuantile = on
		name := "r13 single listing"
		if on {
			name = "r13 interpolated quantile"
		}
		vs = append(vs, calibVariant{name: name, slot: modvalue.DefaultOpenSlotValue, params: p})
	}
	vs = append(vs, variant("round 1"), variant("D1 fresh", d1))
	for _, c := range []float64{0.2, 0.3, 0.5, 0.7} {
		vs = append(vs, variant(fmt.Sprintf("D2 max %.1f", c), d2(c)))
	}
	vs = append(vs, variant("D3 floor 0", d3), variant("D1 + D2 0.3", d1, d2(0.3)), variant("D2 0.3 + D3", d2(0.3), d3),
		variant("D1 + D2 0.3 + D3", d1, d2(0.3), d3))
	for _, w := range []float64{1.0, 0.7, 0.5} {
		vs = append(vs, variant(fmt.Sprintf("D2 0.3 + D3, surplus %.1f", w), d2(0.3), d3, sw(w)))
	}
	for _, w := range []float64{0.7, 0.5} {
		vs = append(vs, variant(fmt.Sprintf("D1 + D2 0.3 + D3, surplus %.1f", w), d1, d2(0.3), d3, sw(w)))
	}
	return vs
}

func loadCalibPools(t *testing.T, dir string) []calibPool {
	t.Helper()
	var manifest []struct{ File, Class string }
	readCalibJSON(t, filepath.Join(dir, "manifest.json"), &manifest)
	var alive map[string]struct {
		Alive    bool
		Amount   float64
		Currency string
	}
	readCalibJSON(t, filepath.Join(dir, "alive.json"), &alive)
	var pools []calibPool
	for _, m := range manifest {
		var dump struct {
			Attempts []struct{ Listings []calibListing }
		}
		readCalibJSON(t, filepath.Join(dir, m.File), &dump)
		p := calibPool{name: strings.TrimSuffix(strings.TrimSuffix(m.File, ".json"), ".dump"), class: m.Class}
		seen := map[string]bool{}
		for _, a := range dump.Attempts {
			for _, l := range a.Listings {
				if l.Item == nil || l.Divine <= 0 || seen[l.ID] {
					continue
				}
				seen[l.ID] = true
				p.members = append(p.members, l)
				fate := ""
				if r, ok := alive[l.ID]; ok {
					switch {
					case !r.Alive:
						fate = "sold"
					case r.Amount != l.Amount || normalizeCurrency(r.Currency) != normalizeCurrency(l.Currency):
					case l.AgeHours >= calibStuckAge:
						fate = "stuck"
					}
				}
				p.fates = append(p.fates, fate)
			}
		}
		pools = append(pools, p)
	}
	return pools
}

func readCalibJSON(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// cloneSummary copies s deep enough for asLive to change the copy.
func cloneSummary(s *ItemSummary) *ItemSummary {
	c := *s
	c.Mods = slices.Clone(s.Mods)
	c.Props = slices.Clone(s.Props)
	return &c
}

// runCalibVariant estimates every sold or stuck listing of the pools under v;
// none counts the ones without an estimate.
func runCalibVariant(pools []calibPool, v calibVariant) (cases []calibCase, none int) {
	calibCasePools(pools, v.slot, func(p calibPool, y int, fate string, ls []Listing) {
		e := estimatePoolWith(ls, p.class, poolNow, v.params)
		if e.Value <= 0 {
			none++
			return
		}
		price := p.members[y].Divine
		cases = append(cases, calibCase{pool: p.name, class: p.class, fate: fate, price: price, age: p.members[y].AgeHours,
			est: e.Value, x: math.Log10(e.Value / price), support: e.Support, conf: e.Confidence,
			supportConf: supportConfidence(e.Support, v.params), stuck: e.Stuck >= 0, basis: e.Basis, heavy: heaviest(ls, 3)})
	})
	return cases, none
}

// calibCasePools calls f with each sold or stuck member y of every pool and
// the pool it is estimated from: the other members compared with it, with
// the roles at open slot weight slot.
func calibCasePools(pools []calibPool, slot float64, f func(p calibPool, y int, fate string, ls []Listing)) {
	rules, _ := modvalue.NewFromLists(modvalue.Lists{OpenSlotValue: slot})
	for _, p := range pools {
		theirs := make([]*ItemSummary, len(p.members))
		for i, m := range p.members {
			theirs[i] = cloneSummary(m.Item)
			asLive(theirs[i], p.class, rules, false)
		}
		for y, fate := range p.fates {
			if fate == "" {
				continue
			}
			mine := cloneSummary(p.members[y].Item)
			asLive(mine, p.class, rules, true)
			var ls []Listing
			for j, m := range p.members {
				if j == y {
					continue
				}
				c := compareIn(p.class, mine, theirs[j])
				ls = append(ls, Listing{ID: m.ID, Amount: m.Amount, Currency: m.Currency, Divine: m.Divine,
					Indexed: poolNow.Add(-time.Duration(m.AgeHours * float64(time.Hour))), Item: theirs[j], Cmp: &c})
			}
			f(p, y, fate, ls)
		}
	}
}

// writeCalibSpread is the one-listing spread of every case's pool, the single-listing quantile
// against the interpolated one.
func writeCalibSpread(out *strings.Builder, pools []calibPool) {
	var rows []spreadRow
	calibCasePools(pools, modvalue.DefaultOpenSlotValue, func(p calibPool, _ int, _ string, ls []Listing) {
		if r, ok := spreadOf(ls, p.class, poolNow); ok {
			rows = append(rows, r)
		}
	})
	writeSpreadTable(out, "every sold or stuck member's pool", rows)
}

// heaviest is the n pooled listings with the largest weight (the smallest
// D + P): price, D, P and age.
func heaviest(ls []Listing, n int) []calibHeavy {
	var hs []calibHeavy
	for _, l := range ls {
		if inPool(l) {
			hs = append(hs, calibHeavy{price: l.Divine, d: l.Cmp.Deficit, p: l.Cmp.Surplus, age: poolNow.Sub(l.Indexed).Hours()})
		}
	}
	slices.SortStableFunc(hs, func(a, b calibHeavy) int {
		wa, wb := a.d+a.p, b.d+b.p
		switch {
		case wa < wb:
			return -1
		case wa > wb:
			return 1
		}
		return 0
	})
	return hs[:min(n, len(hs))]
}

func (c calibCase) right() bool {
	if c.fate == "sold" {
		return c.x >= -calibRight
	}
	return c.x <= calibRight
}

func (c calibCase) gross() bool {
	if c.fate == "sold" {
		return c.x < -calibGross
	}
	return c.x > calibGross
}

// claimRight and claimGross score c by what the estimate claims: an estimate of basis "above"
// says "over X", so an item that sold for more is right and no gross miss; one of basis "below"
// says "under X", so an item stuck at an ask below X contradicts nothing (it is worth less than
// its ask, which is less than X). Otherwise as right and gross.
func (c calibCase) claimRight() bool {
	switch {
	case c.basis == BasisAbove && c.fate == "sold" && c.x < 0, c.basis == BasisBelow && c.fate == "stuck" && c.x > 0:
		return true
	}
	return c.right()
}

func (c calibCase) claimGross() bool {
	return !c.claimRight() && c.gross()
}

// miss is how far c is off in its wrong direction (0 when right).
func (c calibCase) miss() float64 {
	if c.fate == "sold" {
		return max(0, -c.x)
	}
	return max(0, c.x)
}

// calibSummary is "sold n right% median | stuck n right% median | gross n %".
func calibSummary(cases []calibCase) string {
	return calibSummaryBy(cases, calibCase.right, calibCase.gross)
}

// calibClaimSummary is calibSummary scored by what the estimates claim.
func calibClaimSummary(cases []calibCase) string {
	return calibSummaryBy(cases, calibCase.claimRight, calibCase.claimGross)
}

// calibSummaryBy is calibSummary with right and gross judged by the given
// functions.
func calibSummaryBy(cases []calibCase, isRight, isGross func(calibCase) bool) string {
	part := func(fate string) string {
		var n, right int
		var ratios []float64
		for _, c := range cases {
			if c.fate != fate {
				continue
			}
			n++
			if isRight(c) {
				right++
			}
			ratios = append(ratios, c.est/c.price)
		}
		if n == 0 {
			return fmt.Sprintf("%-5s n %3d %20s", fate, 0, "")
		}
		slices.Sort(ratios)
		return fmt.Sprintf("%-5s n %3d right %5.1f%% med %6.2fx", fate, n, 100*float64(right)/float64(n), median(ratios))
	}
	gross := 0
	for _, c := range cases {
		if isGross(c) {
			gross++
		}
	}
	pct := 0.0
	if len(cases) > 0 {
		pct = 100 * float64(gross) / float64(len(cases))
	}
	return fmt.Sprintf("%s | %s | gross %3d %5.1f%%", part("sold"), part("stuck"), gross, pct)
}

// writeCalibAccuracy writes what the README's accuracy sentences rest on: how many listings were
// followed, the sold listings' median estimate/price and share within 2× (all, then per
// confidence), and per confidence the gross misses by kind: sold listings whose estimate is
// below half their price, and unsold listings whose estimate is above twice their ask.
func writeCalibAccuracy(out *strings.Builder, cases []calibCase, none int) {
	var sold, stuck int
	var ratios []float64
	for _, c := range cases {
		if c.fate == "sold" {
			sold++
			ratios = append(ratios, c.est/c.price)
		} else {
			stuck++
		}
	}
	fmt.Fprintf(out, "  followed: %d listings with an estimate (sold %d, stuck %d), no estimate %d\n", len(cases), sold, stuck, none)
	within := func(conf Confidence) (n, of int) {
		for _, c := range cases {
			if c.fate == "sold" && (conf == "" || c.conf == conf) {
				of++
				if math.Abs(c.x) <= math.Log10(2)+1e-12 {
					n++
				}
			}
		}
		return n, of
	}
	slices.Sort(ratios)
	med, n, of := 0.0, 0, 0
	if len(ratios) > 0 {
		med = median(ratios)
	}
	n, of = within("")
	pct := 0.0
	if of > 0 {
		pct = 100 * float64(n) / float64(of)
	}
	fmt.Fprintf(out, "  sold: median estimate/price %.2fx; within 2x of the estimate: %d of %d (%.1f%%)", med, n, of, pct)
	for i, conf := range []Confidence{ConfidenceHigh, ConfidenceMedium, ConfidenceLow} {
		n, of := within(conf)
		sep := ", "
		if i == 0 {
			sep = "; "
		}
		fmt.Fprintf(out, "%s%s %d of %d", sep, conf, n, of)
	}
	out.WriteString("\n")
	for _, conf := range []Confidence{ConfidenceHigh, ConfidenceMedium, ConfidenceLow} {
		count := map[string][2]int{}
		for _, c := range cases {
			if c.conf != conf {
				continue
			}
			k := count[c.fate]
			k[1]++
			if c.gross() {
				k[0]++
			}
			count[c.fate] = k
		}
		fmt.Fprintf(out, "  gross %s: sold %d of %d, stuck %d of %d\n", conf, count["sold"][0], count["sold"][1], count["stuck"][0], count["stuck"][1])
	}
}

func writeCalibVariant(out *strings.Builder, v calibVariant, cases []calibCase, none int) {
	p := v.params
	fmt.Fprintf(out, "== %s (slot %.1f; quantile %.2f / %.2f from S %.1f / %.2f from S %.1f; max correction %.1f; slope floor %.1f; "+
		"thin slope %.2f; fresh %s × %.1f; surplus weight %.1f; no estimate: %d)\n", v.name, v.slot,
		p.QuantileThin, p.QuantileMid, p.QuantileSupportMid, p.QuantileDense, p.QuantileSupportDense,
		p.MaxCorrection, p.SlopeMin, p.SlopeThin, p.FreshAge, p.FreshFactor, p.SurplusWeight, none)
	fmt.Fprintf(out, "  %-14s %s\n", "all", calibSummary(cases))
	fmt.Fprintf(out, "  %-14s %s\n", "all by claim", calibClaimSummary(cases))
	filter := func(keep func(calibCase) bool) []calibCase {
		var cs []calibCase
		for _, c := range cases {
			if keep(c) {
				cs = append(cs, c)
			}
		}
		return cs
	}
	for _, b := range []Basis{BasisSimilar, BasisAbove, BasisBelow} {
		cs := filter(func(c calibCase) bool { return c.basis == b })
		fmt.Fprintf(out, "  %-14s %s\n", "basis "+string(b), calibSummary(cs))
		fmt.Fprintf(out, "  %-14s %s\n", "  by claim", calibClaimSummary(cs))
	}
	ages := []struct {
		name     string
		low, top float64
	}{{"sold age 0-1 h", 0, 1}, {"sold age 1-3 h", 1, 3}, {"sold age 3-8 h", 3, 8}, {"sold age 8-24 h", 8, 24}, {"sold age >24 h", 24, math.Inf(1)}}
	for _, b := range ages {
		fmt.Fprintf(out, "  %-14s %s\n", b.name, calibSummary(filter(func(c calibCase) bool { return c.fate == "sold" && c.age >= b.low && c.age < b.top })))
	}
	if v.name == "final" || strings.HasPrefix(v.name, "r12 ") || strings.HasPrefix(v.name, "r13 ") {
		sold := filter(func(c calibCase) bool { return c.fate == "sold" })
		within := func(f float64) string {
			n := 0
			for _, c := range sold {
				if math.Abs(c.x) <= math.Log10(f)+1e-12 {
					n++
				}
			}
			if len(sold) == 0 {
				return "n 0"
			}
			return fmt.Sprintf("%d of %d (%.1f%%)", n, len(sold), 100*float64(n)/float64(len(sold)))
		}
		fmt.Fprintf(out, "  %-14s within 1.5x of the estimate: %s; within 2x: %s\n", "sold price", within(1.5), within(2))
	}
	if v.name == "final" {
		writeCalibAccuracy(out, cases, none)
	}
	for _, conf := range []Confidence{ConfidenceHigh, ConfidenceMedium, ConfidenceLow} {
		fmt.Fprintf(out, "  %-14s %s\n", "conf "+string(conf), calibSummary(filter(func(c calibCase) bool { return c.conf == conf })))
	}
	bands := []struct {
		name     string
		low, top float64
	}{{"S <1.5", 0, 1.5}, {"S 1.5-3", 1.5, 3}, {"S 3-6", 3, 6}, {"S >=6", 6, math.Inf(1)}}
	for _, b := range bands {
		fmt.Fprintf(out, "  %-14s %s\n", b.name, calibSummary(filter(func(c calibCase) bool { return c.support >= b.low && c.support < b.top })))
	}
	prices := []struct {
		name     string
		low, top float64
	}{{"price <=0.02", 0, 0.02}, {"price 0.02-0.5", 0.02, 0.5}, {"price >0.5", 0.5, math.Inf(1)}}
	for _, b := range prices {
		fmt.Fprintf(out, "  %-14s %s\n", b.name, calibSummary(filter(func(c calibCase) bool { return c.price > b.low && c.price <= b.top })))
	}
	var classes []string
	for _, c := range cases {
		if !slices.Contains(classes, c.class) {
			classes = append(classes, c.class)
		}
	}
	slices.Sort(classes)
	for _, class := range classes {
		fmt.Fprintf(out, "  %-14s %s\n", class, calibSummary(filter(func(c calibCase) bool { return c.class == class })))
	}
	for _, conf := range []Confidence{ConfidenceHigh, ConfidenceMedium, ConfidenceLow} {
		rate := func(stuck bool) string {
			cs := filter(func(c calibCase) bool { return c.supportConf == conf && c.stuck == stuck })
			gross := 0
			for _, c := range cs {
				if c.gross() {
					gross++
				}
			}
			if len(cs) == 0 {
				return "n   0"
			}
			return fmt.Sprintf("n %3d gross %3d %5.1f%%", len(cs), gross, 100*float64(gross)/float64(len(cs)))
		}
		fmt.Fprintf(out, "  %-14s stuck rule fired: %-24s not fired: %s\n", "gross "+string(conf), rate(true), rate(false))
	}
	out.WriteString("\n")
}

func writeCalibWorst(out *strings.Builder, name string, cases []calibCase) {
	cs := slices.Clone(cases)
	slices.SortStableFunc(cs, func(a, b calibCase) int {
		switch {
		case a.miss() > b.miss():
			return -1
		case a.miss() < b.miss():
			return 1
		}
		return 0
	})
	fmt.Fprintf(out, "== worst misses, %s\n", name)
	for _, c := range cs[:min(calibWorst, len(cs))] {
		if c.miss() == 0 {
			break
		}
		var heavy []string
		for _, h := range c.heavy {
			heavy = append(heavy, fmt.Sprintf("%.4f D %.2f P %.2f %.0f h", h.price, h.d, h.p, h.age))
		}
		fmt.Fprintf(out, "  %-44s %-13s %-5s price %8.4f age %5.1f h est/price %7.2fx S %5.2f %-6s | heaviest: %s\n", c.pool, c.class,
			c.fate, c.price, c.age, c.est/c.price, c.support, c.conf, strings.Join(heavy, "; "))
	}
	out.WriteString("\n")
}

// Thin pools (spec 9.5): every member with a known fate priced from only k
// other members of its pool that can price it (comparable, priced), chosen
// three ways.
var (
	calibThinKs    = []int{3, 5, 7}
	calibThinFar   = 1.0 // "far": the nearest among those with D + P above this
	calibThinSeed  = [2]uint64{9, 5}
	calibThinSlope = []float64{1.0, 0.5, 0.1} // SlopeThin variants beside the shipped one
)

// calibThinPicks are the three ways to choose k of a member's pool (its other
// members, compared with it): nearest in value distance D + P; at random;
// nearest among those farther than calibThinFar. Ties keep the pool's order.
func calibThinPicks() []struct {
	name string
	pick func(ls []Listing, k int, rng *rand.Rand) []Listing
} {
	dist := func(l Listing) float64 { return l.Cmp.Deficit + l.Cmp.Surplus }
	nearest := func(ls []Listing, k int) []Listing {
		ls = slices.Clone(ls)
		slices.SortStableFunc(ls, func(a, b Listing) int { return cmp.Compare(dist(a), dist(b)) })
		return ls[:min(k, len(ls))]
	}
	return []struct {
		name string
		pick func(ls []Listing, k int, rng *rand.Rand) []Listing
	}{
		{"nearest", func(ls []Listing, k int, _ *rand.Rand) []Listing { return nearest(ls, k) }},
		{"random", func(ls []Listing, k int, rng *rand.Rand) []Listing {
			ls = slices.Clone(ls)
			rng.Shuffle(len(ls), func(i, j int) { ls[i], ls[j] = ls[j], ls[i] })
			return ls[:min(k, len(ls))]
		}},
		{"far", func(ls []Listing, k int, _ *rand.Rand) []Listing {
			return nearest(slices.DeleteFunc(slices.Clone(ls), func(l Listing) bool { return dist(l) <= calibThinFar }), k)
		}},
	}
}

// writeCalibThin prints the thin-pool cells for the shipped constants (base)
// and for SlopeThin at calibThinSlope: one line per cell (pick × k), then
// per variant the gross misses over the nine cells, under (sold) and over
// (stuck). The members are compared once, with base's open-slot weight; the
// random choice is drawn once per member and k and shared by the variants.
func writeCalibThin(out *strings.Builder, pools []calibPool, base calibVariant) {
	type cell struct {
		pick string
		k    int
	}
	variants := []calibVariant{base}
	for _, b := range calibThinSlope {
		v := base
		v.name = fmt.Sprintf("thin slope %.2f", b)
		v.params.SlopeThin = b
		variants = append(variants, v)
	}
	picks := calibThinPicks()
	cases := make([]map[cell][]calibCase, len(variants))
	none := make([]map[cell]int, len(variants))
	for i := range variants {
		cases[i], none[i] = map[cell][]calibCase{}, map[cell]int{}
	}
	rng := rand.New(rand.NewPCG(calibThinSeed[0], calibThinSeed[1]))
	rules, _ := modvalue.NewFromLists(modvalue.Lists{OpenSlotValue: base.slot})
	for _, p := range pools {
		theirs := make([]*ItemSummary, len(p.members))
		for i, m := range p.members {
			theirs[i] = cloneSummary(m.Item)
			asLive(theirs[i], p.class, rules, false)
		}
		for y, fate := range p.fates {
			if fate == "" {
				continue
			}
			mine := cloneSummary(p.members[y].Item)
			asLive(mine, p.class, rules, true)
			var ls []Listing // the members that can price it: comparable, priced
			for j, m := range p.members {
				if j == y {
					continue
				}
				c := compareIn(p.class, mine, theirs[j])
				l := Listing{ID: m.ID, Amount: m.Amount, Currency: m.Currency, Divine: m.Divine,
					Indexed: poolNow.Add(-time.Duration(m.AgeHours * float64(time.Hour))), Item: theirs[j], Cmp: &c}
				if inPool(l) {
					ls = append(ls, l)
				}
			}
			price := p.members[y].Divine
			for _, pk := range picks {
				for _, k := range calibThinKs {
					sub := pk.pick(ls, k, rng)
					at := cell{pk.name, k}
					for i, v := range variants {
						e := estimatePoolWith(slices.Clone(sub), p.class, poolNow, v.params)
						if e.Value <= 0 {
							none[i][at]++
							continue
						}
						cases[i][at] = append(cases[i][at], calibCase{pool: p.name, class: p.class, fate: fate, price: price,
							age: p.members[y].AgeHours, est: e.Value, x: math.Log10(e.Value / price), support: e.Support,
							conf: e.Confidence, supportConf: supportConfidence(e.Support, v.params), stuck: e.Stuck >= 0, basis: e.Basis})
					}
				}
			}
		}
	}
	fmt.Fprintf(out, "== thin pools: each member priced from k other members of its pool, chosen nearest in D + P, at random "+
		"(PCG seed %d, %d), or nearest among those with D + P > %.1f\n", calibThinSeed[0], calibThinSeed[1], calibThinFar)
	for i, v := range variants {
		fmt.Fprintf(out, "-- %s (thin slope %.2f)\n", v.name, v.params.SlopeThin)
		var under, over, claimUnder, claimOver, n, missing int
		for _, pk := range picks {
			for _, k := range calibThinKs {
				at := cell{pk.name, k}
				cs := cases[i][at]
				fmt.Fprintf(out, "  %-14s %s | no estimate %d\n", fmt.Sprintf("%s k=%d", pk.name, k), calibSummary(cs), none[i][at])
				n += len(cs)
				missing += none[i][at]
				for _, c := range cs {
					sold := c.fate == "sold"
					if c.gross() && sold {
						under++
					} else if c.gross() {
						over++
					}
					if c.claimGross() && sold {
						claimUnder++
					} else if c.claimGross() {
						claimOver++
					}
				}
			}
		}
		share := func(g int) float64 {
			if n == 0 {
				return 0
			}
			return 100 * float64(g) / float64(n)
		}
		fmt.Fprintf(out, "  %-14s gross under %d, over %d, together %d of %d estimates (%.1f%%); no estimate %d\n",
			"total", under, over, under+over, n, share(under+over), missing)
		fmt.Fprintf(out, "  %-14s gross under %d, over %d, together %d (%.1f%%)\n",
			"total by claim", claimUnder, claimOver, claimUnder+claimOver, share(claimUnder+claimOver))
	}
	out.WriteString("\n")
}
