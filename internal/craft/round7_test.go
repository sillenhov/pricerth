package craft

import (
	"context"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// rightText is a hand-built step's right-hand text and tone against an item worth v0.
func rightText(s *Step, v0 float64) (string, int) {
	return renderer{a: &Advice{Now: Valuation{Divine: v0}}, money: money}.right(s)
}

// A step whose price is unknown loses whatever it costs when its computed gain before cost is
// not positive (a difference under 1e-9 × V0 counts as 0); the text is the computed min(EV − V0,
// 0).
func TestBeforeCostComputed(t *testing.T) {
	for _, c := range []struct {
		name    string
		ev, v0  float64
		want    Standing
		right   string
		tone    int
		debugNt string
	}{
		{"gains 0.024 before its cost, prints like now", 1.0237, 1, Unvalued, "price unknown", 0, "net not known (price unknown)"},
		{"gains 0.0004 before its cost", 0.3504, 0.35, Unvalued, "price unknown", 0, "net not known (price unknown)"},
		{"loses 0.003 before its cost", 0.347, 0.35, Loses, "−0.003 div before cost", -1, "net −0.003 div before cost (price unknown)"},
		{"worth exactly now", 0.35, 0.35, Loses, "0 div before cost", 0, "net 0 div before cost (price unknown)"},
		{"above now by less than 1e-9 × V0", 0.35 * (1 + 1e-12), 0.35, Loses, "0 div before cost", 0, "net 0 div before cost (price unknown)"},
		{"below now by less than 1e-9 × V0", 0.35 * (1 - 1e-12), 0.35, Loses, "0 div before cost", 0, "net 0 div before cost (price unknown)"},
		{"above now by more than 1e-9 × V0", 0.35 * (1 + 1e-8), 0.35, Unvalued, "price unknown", 0, "net not known (price unknown)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &Step{Kind: KindEssence, Engine: htc.Step{Name: "Perfect Essence of the Mind"}, Why: Valued, Odds: OddsExact}
			beforeCost(c.ev, c.v0)(s)
			if got := standing(s); got != c.want {
				t.Errorf("standing %v, want %v", got, c.want)
			}
			if right, tone := rightText(s, c.v0); right != c.right || tone != c.tone {
				t.Errorf("right %q (tone %d), want %q (tone %d)", right, tone, c.right, c.tone)
			}
			a := &Advice{Now: Valuation{Divine: c.v0}}
			if got := (renderer{a: a, money: money}).variantLine(s); !strings.Contains(got, ": "+c.debugNt+", ") {
				t.Errorf("--debug %q lacks %q", got, c.debugNt)
			}
		})
	}
}

// tooClose is a Divine Orb against an item worth 100 div: net +1.1 div, sampling error 0.6 div,
// guarded net +0.05 div.
func tooClose() *Step {
	s := valued(KindDivine, "Divine Orb", "", 1.1, 0)
	s.Cost, s.EV, s.Gain, s.SE, s.Guarded, s.Count, s.v0 = 1, 102.1, 2.1, 0.6, 0.05, DivineSamples, 100
	return s
}

const closeLine = "The average is +1.1 div over 200 sample rerolls, give or take 1.2 div: too close to call."

// A Divine Orb whose net is above 0 but not above twice its sampling error is too close to call:
// a row that could not be valued, first in its group, whose details end with the sentence that
// says so.
func TestRenderTooCloseToCall(t *testing.T) {
	divine := tooClose()
	unknown := &Step{Kind: KindChaos, Engine: htc.Step{Name: "Chaos Orb"}, Why: Valued, Odds: OddsExact, Uses: []Use{{Name: "Chaos Orb"}}}
	beforeCost(100.5, 100)(unknown)
	annul := valued(KindAnnul, "Orb of Annulment", "", -0.02, 0)
	annul.Cost, annul.EV, annul.Gain, annul.Guarded, annul.v0 = 0.02, 100, 0, -0.02, 100
	for _, s := range []*Step{divine, unknown, annul} {
		s.Standing = standing(s)
	}
	if divine.Standing != Unvalued || qualifies(divine) {
		t.Fatalf("Divine Orb under %v, qualifies %v; want Could not be valued and not the verdict", divine.Standing, qualifies(divine))
	}
	rows, v := verdictOf([]*Step{unknown, annul, divine})
	if v.ID != VNoValuedGain || !slices.Equal(rows, []*Step{divine, unknown, annul}) {
		t.Errorf("verdict %d, order %q; want V8, the Divine Orb first under Could not be valued", v.ID,
			[]string{Title(rows[0], ""), Title(rows[1], ""), Title(rows[2], "")})
	}
	a := &Advice{Final: true, Verdict: v, Steps: rows, Now: Valuation{Divine: 100, Confidence: Medium}, Patch: "1.0.0"}
	lines := Render(a, money)
	if lines[0].Text != verdictNoValuedProfit {
		t.Errorf("verdict %q, want %q", lines[0].Text, verdictNoValuedProfit)
	}
	row, heading := rowLine(t, lines, "Divine Orb")
	if heading != "Could not be valued" || row.Right != "too close to call" || row.Gain != 0 {
		t.Errorf("Divine Orb %q (tone %d) under %q; want \"too close to call\" (tone 0) under Could not be valued", row.Right, row.Gain, heading)
	}
	if len(row.Details) == 0 || row.Details[len(row.Details)-1] != closeLine || slices.Contains(row.Details, "Valued over 200 sample rerolls.") {
		t.Errorf("Divine Orb details %q; want them to end with %q and no plain samples line", row.Details, closeLine)
	}
	// The Divine Orb is the only row that does not lose: "…that could be valued…" (today's V7 said "no step").
	if _, v := verdictOf([]*Step{annul, divine}); v.ID != VNoValuedGain {
		t.Errorf("losses and a Divine Orb too close to call: verdict %d, want V8", v.ID)
	}

	// A sampled step that loses stays under Loses with the net it prints, and keeps the plain samples line.
	loss := tooClose()
	loss.Net, loss.Guarded = -0.5, -0.8
	loss.Standing = standing(loss)
	row, heading = rowLine(t, Render(&Advice{Final: true, Verdict: Verdict{ID: VNoGain}, Steps: []*Step{loss}, Now: a.Now, Patch: "1.0.0"}, money), "Divine Orb")
	if loss.Standing != Loses || heading != "Loses on average" || row.Right != "−0.5 div" || !slices.Contains(row.Details, "Valued over 200 sample rerolls.") {
		t.Errorf("a sampled loss: %v, %q under %q, details %q", loss.Standing, row.Right, heading, row.Details)
	}
	// Above twice its error it is a gain.
	gain := tooClose()
	gain.Net, gain.Guarded = 1.3, 0.2
	if standing(gain) != Gains || !qualifies(gain) {
		t.Errorf("net 1.3 above 2·SE 1.2: standing %v, qualifies %v; want Gains, true", standing(gain), qualifies(gain))
	}
}

// divineCase values the Dire Nail at v0; a Divine reroll at v0 + c + b·(Σ − Σ0), Σ the sum of
// its rolls; anything else at v0/2.
func divineCase(p *parser.Item, v0, b, c float64) func(*parser.Item) Valuation {
	digits := regexp.MustCompile(`[0-9]+(\.[0-9]+)?`)
	templates := func(x *parser.Item) []string {
		var out []string
		for _, m := range x.Mods {
			out = append(out, digits.ReplaceAllString(m.Text, "#"))
		}
		slices.Sort(out)
		return out
	}
	rollSum := func(x *parser.Item) float64 {
		s := 0.0
		for _, m := range x.Mods {
			for _, v := range m.Values {
				s += v
			}
		}
		return s
	}
	self, s0, t0 := memoKey(p), rollSum(p), templates(p)
	return func(it *parser.Item) Valuation {
		x := v0 / 2
		switch {
		case memoKey(it) == self:
			x = v0
		case slices.Equal(templates(it), t0):
			x = v0 + c + b*(rollSum(it)-s0)
		default:
			return Valuation{Divine: x, Low: v0 / 4, High: v0, Confidence: Medium, Listings: 20}
		}
		return Valuation{Divine: x, Low: x, High: x, Confidence: Medium, Listings: 20}
	}
}

// V0 100 div, the Divine Orb nets +1.1 div with a sampling error of 0.6 div and a guarded net
// above 0.
func TestAdviseDivineTooClose(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	const v0 = 100.0
	// The first run measures the rerolls' Σ − Σ0; the second scales them to SE 0.6 and EV − V0 2.1.
	a := advise(t, Inputs{Item: p, Value: &fake{value: divineCase(p, v0, 1, 0), costs: direCosts}})
	d := stepOf(a, KindDivine, "", "")
	if d == nil || len(d.Outcomes) != DivineSamples {
		t.Fatalf("no Divine Orb with %d samples: %+v", DivineSamples, d)
	}
	m, ss := 0.0, 0.0
	for _, o := range d.Outcomes {
		m += (o.Value.Divine - v0) / DivineSamples
	}
	for _, o := range d.Outcomes {
		ss += (o.Value.Divine - v0 - m) * (o.Value.Divine - v0 - m)
	}
	sd := math.Sqrt(ss / DivineSamples)
	b := 0.6 * math.Sqrt(DivineSamples-1) / sd
	a = advise(t, Inputs{Item: p, Value: &fake{value: divineCase(p, v0, b, 2.1-b*m), costs: direCosts}})
	d = stepOf(a, KindDivine, "", "")
	if !near(d.Net, 1.1) || !near(d.SE, 0.6) || display(d.Guarded) <= 0 {
		t.Fatalf("Divine Orb net %v, SE %v, guarded %v: the case needs +1.1, 0.6 and a guarded net above 0", d.Net, d.SE, d.Guarded)
	}
	lines := Render(a, money)
	row, heading := rowLine(t, lines, "Divine Orb")
	if d.Standing != Unvalued || heading != "Could not be valued" || row.Right != "too close to call" || a.Verdict.ID == VBest && first(t, a) == d {
		t.Errorf("Divine Orb %v, %q under %q, verdict %+v:\n%s", d.Standing, row.Right, heading, a.Verdict, visible(lines))
	}
	if row.Details[len(row.Details)-1] != closeLine {
		t.Errorf("details %q", row.Details)
	}
}

// amount is the signed amount a right-hand text starts with ("+0.05 div", "−0.003 div before cost",
// "0 div before cost"); false when it starts with none.
func amount(right string) (float64, bool) {
	f, _, _ := strings.Cut(right, " ")
	v, err := strconv.ParseFloat(strings.Replace(strings.TrimPrefix(f, "+"), minus, "-", 1), 64)
	return v, err == nil
}

// I2's property (20,000 random panels): the best step is the one an independent oracle picks; no
// row under "Loses on average" prints a "+"; the numbers printed under "Profitable" and "Loses"
// are in order; a panel whose only row that does not lose is too close to call says "…no step
// that could be valued…".
func TestVerdictProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	pick := func(xs []float64) float64 { return xs[rng.IntN(len(xs))] }
	nets := []float64{-1, -0.2, -1e-10, 0, 1e-10, 2e-9, 0.004, 0.05, 0.12, 0.25, 0.26, 0.2600001, 0.3, 1.1, 2, math.NaN()}
	ses := []float64{0, 0.13, 0.6, 0.05, 0.125}
	us := []float64{0, 0.05, 0.1, 0.1049, 0.105, 0.1051, 0.11, 0.34, math.NaN()}
	kinds := []Kind{KindExalt, KindChaos, KindAnnul, KindEssence, KindDivine, KindDesecrate, KindReforge, KindLight}
	odds := []Odds{OddsExact, OddsExact, OddsExact, OddsRough}
	v0s := []float64{0.35, 1, 7.84, 100}
	closeOnly := 0
	for iter := range 20000 {
		var rows []*Step
		for i := range 1 + rng.IntN(6) {
			k := kinds[rng.IntN(len(kinds))]
			s := &Step{Kind: k, Engine: htc.Step{Name: fmt.Sprintf("S%d", i)}, Why: Valued, Odds: odds[rng.IntN(len(odds))]}
			switch k {
			case KindDesecrate:
				s.Odds = OddsOffers
			case KindReforge:
				s.Odds = OddsNone
			}
			if rng.IntN(8) == 0 {
				s.Why = NoTradeStat
			}
			s.v0 = v0s[rng.IntN(len(v0s))]
			s.CostKnown = k == KindDivine || rng.IntN(4) != 0
			if s.CostKnown {
				s.Cost = []float64{0.01, 0.07, 1, 5}[rng.IntN(4)]
				if k == KindDivine {
					s.Cost = 1
				}
			}
			gain := pick(nets) + s.Cost
			if rng.IntN(5) == 0 {
				gain = pick(nets) // around 0 before the cost
			}
			s.EV, s.Gain, s.Net = s.v0+gain, gain, gain
			if s.CostKnown {
				s.Net = gain - s.Cost
			}
			s.Guarded = s.Net - pick([]float64{-0.1, 0, 0.001, 0.05, 0.3, 1})
			if rng.IntN(10) == 0 {
				s.Guarded = math.NaN()
			}
			s.Unvalued = pick(us)
			if k == KindDivine {
				s.SE = pick(ses)
				s.Unconfirmed = rng.IntN(3) == 0
			}
			s.Standing = standing(s)
			rows = append(rows, s)
		}
		v, closeRows, others, losses := checkVerdictPanel(t, fmt.Sprintf("iter %d", iter), rows)
		if closeRows > 0 && others == 0 && losses > 0 && v.ID != VBest {
			closeOnly++
		}
	}
	if closeOnly == 0 {
		t.Error("no panel whose only row that does not lose is too close to call")
	}
}

// checkVerdictPanel runs I2's property on one panel of rows (TestVerdictProperty): the best step is the
// oracle's; no row under "Loses on average" prints a "+"; the amounts under "Profitable" and "Loses" are
// in order; a panel without a best step whose only rows that do not lose are too close to call is V8. It
// returns the verdict and the rows counted: too close to call, others not under Loses, under Loses.
func checkVerdictPanel(t *testing.T, label string, rows []*Step) (v Verdict, closeRows, others, losses int) {
	t.Helper()
	out, v := verdictOf(slices.Clone(rows))

	// The oracle for the best step (Revision 6 rule 2, M1, M6), independent of the code's helpers.
	ok := func(s *Step) bool {
		switch {
		case s.Why != Valued || !s.CostKnown || !(s.Cost > 0) || s.Kind == KindDesecrate || s.Kind == KindReforge,
			s.Odds != OddsExact || s.Unconfirmed,
			math.IsNaN(s.Unvalued) || math.Round(s.Unvalued*100) > 10,
			math.IsNaN(s.Net) || display(s.Net) <= 0 || math.IsNaN(s.Guarded) || display(s.Guarded) <= 0,
			s.SE > 0 && !(s.Net > 2*s.SE):
			return false
		}
		return true
	}
	var want *Step
	for _, s := range rows {
		if ok(s) && (want == nil || display(s.Net) > display(want.Net) || display(s.Net) == display(want.Net) && displayCost(s.Cost) < displayCost(want.Cost)) {
			want = s
		}
	}
	var got *Step
	if v.ID == VBest {
		got = out[0]
	}
	if (want == nil) != (got == nil) || want != nil && display(want.Net) != display(got.Net) {
		t.Fatalf("%s: verdict step %+v, oracle %+v", label, got, want)
	}

	a := &Advice{Final: true, Verdict: v, Steps: out, Now: Valuation{Divine: 1, Confidence: Medium}, Patch: "1.0.0"}
	heading, last, closeRows, others, losses := "", math.Inf(1), 0, 0, 0
	for _, l := range Render(a, money) {
		if l.Kind == LineHeading {
			heading, last = l.Text, math.Inf(1)
			continue
		}
		if l.Kind != LineStep {
			continue
		}
		switch {
		case l.Right == "too close to call":
			closeRows++
		case heading == headingLoses:
			losses++
		default:
			others++
		}
		if heading != headingLoses && heading != headingProfitable && heading != headingAlsoProfitable {
			continue
		}
		x, isAmount := amount(l.Right)
		switch {
		case !isAmount:
			t.Fatalf("%s: %q under %q is no amount", label, l.Right, heading)
		case heading == headingLoses && strings.HasPrefix(l.Right, "+"):
			t.Fatalf("%s: %q under %q", label, l.Right, heading)
		case x > last:
			t.Fatalf("%s: %q after %v under %q", label, l.Right, last, heading)
		}
		last = x
	}
	// A best step is the verdict whatever the other rows are: V8 is asked only without one.
	if closeRows > 0 && others == 0 && losses > 0 && v.ID != VBest && v.ID != VNoValuedGain {
		t.Fatalf("%s: the only rows that do not lose are too close to call; verdict %d, want V8", label, v.ID)
	}
	return v, closeRows, others, losses
}

// canWiden is a thin-or-wide modelled Valuer that says whether Widen would send a search.
type canWiden struct {
	modelled
	can   bool
	asked *int
}

func (c canWiden) CanWiden() bool {
	*c.asked++
	return c.can
}

// m1: the widening line shows only when the pool is thin and a search can be sent; Widen is still
// called (it sends nothing).
func TestAdviseWidenCanWiden(t *testing.T) {
	if testing.Short() {
		t.Skip("three advices; TestWidenChecked checks the widening line without the engine (round 8, m-7)")
	}
	p := item(t, "ring_dire_nail.txt")
	for _, c := range []struct {
		name  string
		model ValueModel
		can   bool
		line  bool
	}{
		{"thin pool, nothing can be sent", thinModel, false, false},
		{"thin pool, a search can be sent", thinModel, true, true},
		{"wide pool", wideModel, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{value: lowFire(0.95), costs: direCosts}
			asked := 0
			v := canWiden{modelled{f, func() ValueModel { return c.model }}, c.can, &asked}
			var statuses []string
			advise(t, Inputs{Item: p, Value: v, Widen: true, Report: func(s string, _ *Advice) { statuses = append(statuses, s) }})
			if got := slices.Contains(statuses, statusWidening); got != c.line || f.widened != 1 {
				t.Errorf("statuses %q (%d Widen calls, CanWiden asked %d times): widening line %v, want %v", statuses, f.widened, asked, got, c.line)
			}
		})
	}
}

// m3: a search Widen did not send is listed as it is given ("near: not sent: {reason}").
func TestAdviseWidenNotSentListed(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	f := &fake{value: lowFire(0.95), costs: direCosts}
	f.widen = func(context.Context, func(time.Duration)) (int, []string, error) {
		return 0, []string{"near: not sent: rate limit 14 s"}, nil
	}
	a := advise(t, Inputs{Item: p, Value: f, Widen: true})
	if !slices.Equal(a.Searches, []string{"near: not sent: rate limit 14 s"}) {
		t.Errorf("searches %q", a.Searches)
	}
	if d := debugText(t, a); !strings.Contains(d, "--- searches ---\nnear: not sent: rate limit 14 s\n") {
		t.Errorf("--debug:\n%s", d)
	}
}

// m4: every chance is worked out on the computed values: ahead when x > V0 + C, worth more when x > V0,
// behind when x < V0, each with a tolerance of 1e-9 × V0; an outcome worth exactly now is neither.
func TestChancesComputed(t *testing.T) {
	h := &parser.Item{}
	outs := []prepared{
		{p: 0.1, hyp: h, key: "a"},                                   // exactly now
		{p: 0.1, hyp: h, key: "b"},                                   // now, within the tolerance
		{p: 0.1, hyp: h, key: "c", added: "+5% to Cold Resistance"},  // above now, not above now plus the cost
		{p: 0.4, hyp: h, key: "d", added: "+40% to Fire Resistance"}, // above now plus the cost, prints like now
		{p: 0.2, hyp: h, key: "e"},                                   // below now, prints like now
		{p: 0.1, hyp: h, key: "f"},                                   // below now
	}
	vals := []Valuation{}
	for _, x := range []float64{1, 1 + 1e-12, 1.005, 1.045, 0.999, 0.5} {
		vals = append(vals, Valuation{Divine: x, Low: x, High: x, Confidence: Medium})
	}
	now := Valuation{Divine: 1, Low: 1, High: 1, Confidence: Medium}
	known := evaluate(&variant{kind: KindChaos, odds: OddsExact, costKnown: true, cost: 0.01, outs: outs}, vals, now, false)
	if !near(known.Ahead, 0.4) || !near(known.Behind, 0.3) || known.Likely == nil || !near(known.Likely.P, 0.4) {
		t.Errorf("cost 0.01: ahead %v, behind %v, likely %+v; want 0.4, 0.3 and the +40%% outcome at 0.4", known.Ahead, known.Behind, known.Likely)
	}
	unknown := evaluate(&variant{kind: KindChaos, odds: OddsExact, outs: outs}, vals, now, false)
	if !near(unknown.Ahead, 0.5) || !near(unknown.Behind, 0.3) {
		t.Errorf("cost unknown: worth more %v, behind %v; want 0.5, 0.3", unknown.Ahead, unknown.Behind)
	}
	a := &Advice{Final: true, Verdict: Verdict{ID: VNoneValued}, Patch: "1.0.0", Now: now, Steps: []*Step{known}}
	known.Engine, known.Standing = htc.Step{Name: "Chaos Orb"}, Unvalued
	row, _ := rowLine(t, Render(a, money), "Chaos Orb")
	for _, want := range []string{"Chance of a profit\t40%", "Chance it ends worth less\t30%"} {
		if !slices.Contains(row.Details, want) {
			t.Errorf("details %q lack %q", row.Details, want)
		}
	}
	if slices.Contains(row.Details, noOutcomeProfit) {
		t.Errorf("details %q say %q", row.Details, noOutcomeProfit)
	}
}

// V0 1.0 div, every outcome that swaps a modifier 1.045 div, the Chaos Orb 0.01 div. The best
// step prints the computed share of the outcomes that make a profit.
func TestAdviseChanceOfProfitComputed(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	self, n := memoKey(p), len(p.Mods)
	val := func(it *parser.Item) Valuation {
		x := 0.5
		switch {
		case memoKey(it) == self:
			x = 1
		case len(it.Mods) == n:
			x = 1.045
		}
		return Valuation{Divine: x, Low: x, High: x, Confidence: Medium, Listings: 20}
	}
	costs := maps.Clone(direCosts)
	costs["Chaos Orb"] = 0.01
	a := advise(t, Inputs{Item: p, Value: &fake{value: val, costs: costs}})
	s := first(t, a)
	ahead := 0.0
	for _, o := range s.Outcomes {
		if o.Value.Divine == 1.045 {
			ahead += o.P
		}
	}
	if a.Verdict.ID != VBest || s.Kind != KindChaos || ahead < 0.9 || !near(s.Ahead, ahead) {
		t.Fatalf("verdict %+v, %s: ahead %v, the swaps %v; want a Chaos Orb as the best step, ahead at the swaps' share", a.Verdict, Title(s, ""), s.Ahead, ahead)
	}
	lines := Render(a, money)
	block := lines[:slices.IndexFunc(lines, func(l Line) bool { return l.Kind == LineHeading })] // the best step's lines
	// The share is 0.9676: pinned as printed.
	if !slices.ContainsFunc(block, func(l Line) bool { return l.Text == "Chance of a profit" && l.Right == "97%" }) || panelHas(block, noOutcomeProfit) {
		t.Errorf("want \"Chance of a profit 97%%\" and no %q in the best step's lines:\n%s", noOutcomeProfit, visible(lines))
	}
}

// m5: a share within 1e-9 of 1 prints 100%, one within 1e-9 of 0 prints 0%.
func TestPercentClamp(t *testing.T) {
	for _, c := range []struct {
		v    float64
		want string
	}{
		{0.9999999999999991, "100%"}, {1 + 1e-12, "100%"}, {1 - 2e-9, "over 99%"}, {0.995, "over 99%"},
		{1e-12, "0%"}, {-1e-12, "0%"}, {2e-9, "under 1%"}, {0.5, "50%"},
	} {
		if got, _ := pct(c.v); got != c.want {
			t.Errorf("pct(%v) = %q, want %q", c.v, got, c.want)
		}
	}
	// The case S2: every Exalted Orb outcome below now sums to
	// 0.9999999999999991.
	p := item(t, "ring_dire_nail.txt")
	self := memoKey(p)
	val := func(it *parser.Item) Valuation {
		if memoKey(it) == self {
			return Valuation{Divine: 0.35, Low: 0.35, High: 0.35, Confidence: Medium, Listings: 10}
		}
		return Valuation{Divine: 0.2, Low: 0.1, High: 0.3, Confidence: Medium, Listings: 10}
	}
	a := advise(t, Inputs{Item: p, Value: &fake{value: val, costs: direCosts}})
	row, _ := rowLine(t, Render(a, money), "Exalted Orb")
	if !slices.Contains(row.Details, "Chance it ends worth less\t100%") {
		t.Errorf("Exalted Orb details %q", row.Details)
	}
}

// m6: no "±" in --debug for a sampling error below 1e-9 × |EV| (every sample the same).
func TestDebugNoTinyError(t *testing.T) {
	s := valued(KindDivine, "Divine Orb", "", -1, Loses)
	s.Cost, s.EV, s.Gain, s.SE, s.Guarded, s.v0 = 1, 0.35, 0, 9e-17, -1, 0.35
	a := &Advice{Final: true, Verdict: Verdict{ID: VNoGain}, Patch: "1.0.0", Now: Valuation{Divine: 0.35, Confidence: Medium}, Steps: []*Step{s}}
	if d := debugText(t, a); !strings.Contains(d, "Divine Orb: net −1 div, ahead") || strings.Contains(d, "±") {
		t.Errorf("--debug:\n%s", d)
	}
	s.SE = 0.13
	if d := debugText(t, a); !strings.Contains(d, "Divine Orb: net −1 div ±0.13 div, ahead") {
		t.Errorf("--debug with a real error:\n%s", d)
	}
}
