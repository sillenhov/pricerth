package craft

import (
	"cmp"
	"math"
	"slices"

	"pricerth/internal/htc"
)

// display is v rounded to 2 significant digits, as the panel prints values and nets (numfmt's
// SigEstimate): comparisons use it, so a difference the panel cannot show does not count (spec §6.3).
// Floating-point noise below 1e-9 is 0.
func display(v float64) float64 { return sig(v, 2) }

// displayCost is a cost rounded as the panel prints costs (3 significant digits, numfmt's SigQuoted).
func displayCost(v float64) float64 { return sig(v, 3) }

func sig(v float64, digits int) float64 {
	if math.Abs(v) < 1e-9 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(digits)-math.Floor(math.Log10(math.Abs(v)))-1)
	return math.Round(v*p) / p
}

const (
	// highShare is the share of the influence (p × |v − V0|) that outcomes of a confidence must carry
	// for the step to have that confidence (§6.3).
	highShare = 0.9
	// maxUnvalued is the largest share of unvalued outcomes a step may have and still be the verdict
	// (§6.5 condition 3), compared as printed (withinUnvalued).
	maxUnvalued = 0.10
	// topShare: the top value is the one result in twenty reaches (§6.3).
	topShare = 0.05
	eps      = 1e-12
)

// PriceGuard is the share of the gain at the low values the guarded net keeps (Revision 6 rule 1): the
// gain if buyers pay half as much per modifier and the item is worth half the estimate.
const PriceGuard = 0.5

// relTol is the tolerance of every comparison with the item's worth now: a difference smaller
// than relTol × V0 in size counts as 0, so an outcome worth what the item is worth now, up to
// rounding in the sums, is neither ahead nor behind.
const relTol = 1e-9

// above reports x > ref, ref being V0 or V0 plus a cost, on the computed values: by more than relTol × V0.
func above(x, ref, v0 float64) bool { return x-ref > relTol*math.Abs(v0) }

// below reports x < ref on the computed values: by more than relTol × V0.
func below(x, ref, v0 float64) bool { return ref-x > relTol*math.Abs(v0) }

// RoughShare is the largest share of a step's draw that may rest on weights that are not
// published (htc.Distribution.AssumedShare) while its odds still count as exact: a share within
// 1e-9 of it is exact; above that, a share that is not a number, or a table the engine does not
// call exclusive makes the odds rough. With a share s unknown, each chance and the estimated
// profit can be off by about s of themselves.
const RoughShare = 0.20

// whyOf is why an outcome is not valued, or Valued.
func whyOf(o prepared, v Valuation) Why {
	switch {
	case o.hyp == nil:
		return TextNotKnown
	case v.Unpriced != Valued:
		return v.Unpriced
	case v.Confidence == NoConfidence:
		return NoPrice
	}
	return Valued
}

// evaluate is a variant's step with its numbers, from its outcomes' valuations (vals, aligned with
// v.outs) and V0. noPrice: there is no Valuer (V14). Every call makes a new Step.
func evaluate(v *variant, vals []Valuation, v0 Valuation, noPrice bool) *Step {
	s := &Step{
		Kind: v.kind, Engine: v.step, Uses: slices.Clone(v.uses), Cost: v.cost, CostKnown: v.costKnown, Odds: v.odds,
		AssumedShare: v.assumed,
		FullSide:     v.fullSide, Unconfirmed: v.unconfirmed, TierUnknown: v.tierUnknown, Count: len(v.outs), Mods: v.mods,
		Material: v.material, Marks: slices.Clone(v.marks), Materials: slices.Clone(v.materials),
	}
	switch {
	case v.timeout:
		s.Why, s.Odds = TookTooLong, OddsNone // no table, so no chances are known
		return s
	case v.kind == KindReforge:
		return s
	case noPrice:
		s.Why = NoPrice
		for _, o := range v.outs {
			s.Outcomes = append(s.Outcomes, Outcome{P: o.p, Removed: o.removed, Added: o.added, Roll: o.roll, Why: NoPrice})
		}
		return s
	case v.why != Valued:
		s.Why = v.why
		return s
	}

	lowest := math.Inf(1)
	whyP := map[Why]float64{}
	valued := make([]bool, len(v.outs))
	for i, o := range v.outs {
		why := whyOf(o, vals[i])
		s.Outcomes = append(s.Outcomes, Outcome{P: o.p, Removed: o.removed, Added: o.added, Roll: o.roll, Value: vals[i], Why: why})
		if why != Valued {
			whyP[why] += o.p
			continue
		}
		valued[i] = true
		lowest = min(lowest, vals[i].Divine)
	}
	if math.IsInf(lowest, 1) {
		s.Why = mostLikely(whyP)
		return s
	}
	c := 0.0
	if s.CostKnown {
		c = s.Cost
	}
	// Every chance is worked out on the computed values, never on printed ones: ahead when x >
	// V0 + C ("worth more" when the cost is not known, C 0), behind when x < V0.
	now := v0.Divine
	ahead := func(x float64) bool { return above(x, now+c, now) }
	// An unvalued outcome counts at the lowest valued result, capped at V0 so it can never add gain.
	standIn := min(lowest, v0.Divine)
	value := func(i int) float64 {
		if valued[i] {
			return vals[i].Divine
		}
		return standIn
	}
	// low is an outcome's value in EV_low (§6.3, Revision 6 rule 1): every valued outcome at its
	// Low (never above its value), whatever its confidence; an unvalued one at the lowest Low,
	// never above V0.
	lowestLow := math.Inf(1)
	for i := range v.outs {
		if valued[i] {
			lowestLow = min(lowestLow, vals[i].Low, vals[i].Divine)
		}
	}
	low := func(i int) float64 {
		if !valued[i] {
			return min(lowestLow, v0.Divine)
		}
		return min(vals[i].Low, vals[i].Divine)
	}

	// The step's confidence follows the outcomes that move its value: each valued outcome counts
	// by its influence p × |v − V0|, the quantity the searches rank by. Outcomes that cannot be
	// valued do not enter (U has its own limit); when nothing changes the value, V0's. It is for
	// --debug only (Revision 6 rule 6).
	var total, high, medium float64
	for i, o := range v.outs {
		if !valued[i] {
			s.Unvalued += o.p
			continue
		}
		w := o.p * math.Abs(vals[i].Divine-v0.Divine)
		total += w
		if vals[i].Confidence >= High {
			high += w
		}
		if vals[i].Confidence >= Medium {
			medium += w
		}
	}
	switch {
	case total <= eps:
		s.Confidence = max(v0.Confidence, Low)
	case high/total >= highShare-eps:
		s.Confidence = High
	case medium/total >= highShare-eps:
		s.Confidence = Medium
	default:
		s.Confidence = Low
	}

	if v.kind == KindDesecrate {
		s.AtLeast, s.Offers = offers(v, vals, valued, ahead)
		return s
	}

	evLow := 0.0
	for i, o := range v.outs {
		x := value(i)
		s.EV += o.p * x
		evLow += o.p * low(i)
		switch {
		case ahead(x):
			if valued[i] { // a stand-in is never a gain (B4)
				s.Ahead += o.p
			}
		case below(x, now, now):
			s.Behind += o.p
			if valued[i] && o.trash {
				s.Filler += o.p
			}
		}
	}
	s.v0 = v0.Divine
	s.Gain = s.EV - v0.Divine
	s.Net = s.Gain - c
	s.Guarded = PriceGuard*(evLow-v0.Divine) - c // Revision 6 rule 1
	if v.kind == KindDivine {
		s.SE = sampleError(v, value, s.EV)
	}
	s.Top = top(v, vals, valued)
	if v.kind != KindDivine {
		s.Likely = likely(v, vals, valued, ahead)
	}
	return s
}

// sampleError is the standard error of a sampled EV (the Divine Orb's rerolls, each of chance
// 1/n): √(Σ p (x − EV)² / (n − 1)), the sample's standard deviation over √n. Rounding noise
// (every sample the same) is not an error: below relTol × |EV| it is 0.
func sampleError(v *variant, value func(int) float64, ev float64) float64 {
	n := len(v.outs)
	if n < 2 {
		return 0
	}
	ss := 0.0
	for i, o := range v.outs {
		d := value(i) - ev
		ss += o.p * d * d
	}
	if se := math.Sqrt(ss / float64(n-1)); realError(se, ev) {
		return se
	}
	return 0
}

// realError: se is a real sampling error of ev, not rounding noise: positive and at least relTol
// × |ev|.
func realError(se, ev float64) bool { return se > 0 && se >= relTol*math.Abs(ev) }

// mostLikely is the reason that carries the most chance.
func mostLikely(whyP map[Why]float64) Why {
	best, bestP := NoTradeStat, -1.0
	for w := TextNotKnown; w <= TookTooLong; w++ {
		if p, ok := whyP[w]; ok && p > bestP {
			best, bestP = w, p
		}
	}
	return best
}

// top is the value one result in twenty reaches: the largest v such that the valued outcomes worth v
// or more carry at least 5% of the chance.
func top(v *variant, vals []Valuation, valued []bool) float64 {
	idx := make([]int, 0, len(v.outs))
	for i := range v.outs {
		if valued[i] {
			idx = append(idx, i)
		}
	}
	slices.SortStableFunc(idx, func(a, b int) int { return cmp.Compare(vals[b].Divine, vals[a].Divine) })
	cum, last := 0.0, 0.0
	for _, i := range idx {
		cum += v.outs[i].p
		last = vals[i].Divine
		if cum >= topShare-eps {
			return last
		}
	}
	return last
}

// gainGroup is the outcomes of one (removed modifier, added modifier) pair, tiers merged.
type gainGroup struct {
	removedIdx int
	addedID    string
	roll       *htc.Roll
	ranges     [][2]float64
	removed    string
	added      string
	p, pv      float64
}

func (g *gainGroup) add(o prepared, v float64) {
	g.p += o.p
	g.pv += o.p * v
	if o.roll == nil {
		return
	}
	if g.ranges == nil {
		g.ranges = make([][2]float64, len(o.roll.Ranges))
		for i, r := range o.roll.Ranges {
			g.ranges[i] = [2]float64{min(r[0], r[1]), max(r[0], r[1])}
		}
		return
	}
	for i, r := range o.roll.Ranges {
		if i < len(g.ranges) {
			g.ranges[i] = [2]float64{min(g.ranges[i][0], r[0], r[1]), max(g.ranges[i][1], r[0], r[1])}
		}
	}
}

// text is the group's added modifier with the merged range of its tiers.
func (g *gainGroup) text() string {
	if g.roll == nil {
		return ""
	}
	if s, ok := rangeText(g.roll.Text, g.ranges); ok {
		return s
	}
	return g.added
}

// groupGains sums the valued outcomes that are ahead (worth more than now plus the cost, on the computed
// values) by (removed, added) pair, in the order the pairs first appear (the engine lists the most likely
// outcomes first).
func groupGains(v *variant, vals []Valuation, valued []bool, ahead func(float64) bool, byAddedOnly bool) []*gainGroup {
	var order []*gainGroup
	at := map[[2]string]*gainGroup{}
	for i, o := range v.outs {
		if !valued[i] || !ahead(vals[i].Divine) {
			continue
		}
		id := ""
		if o.roll != nil {
			id = o.roll.ModID
		}
		k := [2]string{id, ""}
		if !byAddedOnly {
			k[1] = o.removed
		}
		g := at[k]
		if g == nil {
			g = &gainGroup{removedIdx: o.removedIdx, addedID: id, roll: o.roll, removed: o.removed, added: o.added}
			at[k] = g
			order = append(order, g)
		}
		g.add(o, vals[i].Divine)
	}
	return order
}

// likely is the most likely gain (§6.3): the (removed, added) pair with the most chance among the
// outcomes that are ahead. nil when there is none.
func likely(v *variant, vals []Valuation, valued []bool, ahead func(float64) bool) *Likely {
	var best *gainGroup
	for _, g := range groupGains(v, vals, valued, ahead, false) {
		if best == nil || g.p > best.p+eps {
			best = g
		}
	}
	if best == nil {
		return nil
	}
	return &Likely{Added: best.text(), Removed: best.removed, P: best.p, Value: best.pv / best.p}
}

// offers is the desecration bound (§4.4): with q the single-draw share of the outcomes worth more than
// now plus the cost, at least 1−(1−q)^offers of bones offer one of them; and the same for up to three
// modifiers with the largest share.
func offers(v *variant, vals []Valuation, valued []bool, ahead func(float64) bool) (float64, []Offer) {
	n := float64(v.offers)
	bound := func(q float64) float64 { return 1 - math.Pow(1-min(q, 1), n) }
	groups := groupGains(v, vals, valued, ahead, true)
	q := 0.0
	for _, g := range groups {
		q += g.p
	}
	slices.SortStableFunc(groups, func(a, b *gainGroup) int { return cmp.Compare(b.p, a.p) })
	var out []Offer
	for _, g := range groups[:min(3, len(groups))] {
		out = append(out, Offer{Text: g.text(), AtLeast: bound(g.p)})
	}
	return bound(q), out
}

// nowValued: the checked item has a value at all (a Valuer's "no value" is the zero Valuation).
func nowValued(v Valuation) bool {
	return v.Unpriced == Valued && v.Confidence != NoConfidence && v.Divine > 0 && !math.IsInf(v.Divine, 0)
}

// usable: the step has a net the panel can place by its sign (Revision 6 rule 3): valued, a known
// cost, exact odds, at most 10% unvalued as printed (§6.5 condition 3), and a finite net. Desecration
// and Reforge have none.
func usable(s *Step) bool {
	return hasNet(s) && s.Odds == OddsExact && withinUnvalued(s.Unvalued)
}

// withinUnvalued: the share of unvalued outcomes, as the panel prints it, is at most 10%: a
// share that prints "10%" is within the limit, one that prints "11%" is not.
func withinUnvalued(u float64) bool {
	return finite(u) && math.Round(u*100) <= math.Round(maxUnvalued*100)
}

// losesBeforeCost checks for a loss before the unknown cost. Compare the unrounded
// expected gain with zero using the same tolerance and reliability gates as net profit.
func losesBeforeCost(s *Step) bool {
	return !s.CostKnown && hasEV(s) && s.Odds == OddsExact && withinUnvalued(s.Unvalued) &&
		s.v0 > 0 && finite(s.v0) && !above(s.EV, s.v0, s.v0)
}

// lossBeforeCost is what a step that loses before its cost loses: min(EV − V0, 0), and 0 within
// relTol × V0. It prints as "{−m} before cost", or "0 {unit} before cost".
func lossBeforeCost(s *Step) float64 {
	if !below(s.EV, s.v0, s.v0) {
		return 0
	}
	return s.EV - s.v0
}

// printedNet is the amount a row under Gains or Loses prints and is sorted by: its net, or for a
// step whose price is unknown and that loses before its cost, that loss.
func printedNet(s *Step) float64 {
	if !s.CostKnown && losesBeforeCost(s) {
		return lossBeforeCost(s)
	}
	return s.Net
}

// placed is the net a step qualifies and is compared by: its net; a sampled step's (the Divine
// Orb) less twice its sampling error when the net is not above that, so a net within the
// sampling noise is not a gain. Rows are sorted by what they print (printedNet).
func placed(s *Step) float64 {
	if s.SE > 0 && !(s.Net > 2*s.SE) {
		return s.Net - 2*s.SE
	}
	return s.Net
}

// closeCall: a usable sampled step (the Divine Orb) whose net is above 0 but not above twice its
// sampling error: too close to call. It is a row that could not be valued, for the panel and
// every verdict rule, and never the verdict.
func closeCall(s *Step) bool {
	return usable(s) && s.SE > 0 && s.Net > 0 && !(s.Net > 2*s.SE)
}

// qualifies: the step may be the best next step (Revision 6 rule 2): a usable net, no unconfirmed rule
// (R13), and both the net (above its sampling noise, M6) and the guarded net above 0 as printed.
// Confidence is no condition.
func qualifies(s *Step) bool {
	return usable(s) && !s.Unconfirmed && display(placed(s)) > 0 && display(s.Guarded) > 0
}

// rough: a step with a net (known cost) above 0 whose guarded net is not above 0, as printed: a rough
// gain (Revision 6 rules 3 and 5).
func rough(s *Step) bool { return hasNet(s) && display(s.Net) > 0 && display(s.Guarded) <= 0 }

// standing places a step by what is known about it (spec §9.4, Revision 6 rule 3): a usable net
// goes under Gains or Loses by the sign it is placed by, whatever its confidence; a sampled step
// whose gain is within twice its sampling error is too close to call; an R13 Divine Orb that
// gains is not confirmed and stays under Could not be valued (one that loses is a loss, Revision
// 4 item 15); a step whose price is unknown but that loses before its cost is a loss (B.1);
// everything else has no usable net.
func standing(s *Step) Standing {
	switch {
	case losesBeforeCost(s):
		return Loses
	case !usable(s), closeCall(s):
		return Unvalued
	case display(placed(s)) > 0 && s.Unconfirmed:
		return Unvalued
	case display(placed(s)) > 0:
		return Gains
	}
	return Loses
}

// better reports whether a beats b as a step to take: the larger net as printed (as placed), then the
// lower cost.
func better(a, b *Step) bool {
	if na, nb := display(placed(a)), display(placed(b)); na != nb {
		return na > nb
	}
	return displayCost(a.Cost) < displayCost(b.Cost)
}

// shown picks the group's best variant as its representative row.
func shown(steps []*Step) int {
	best := -1
	for i, s := range steps {
		if qualifies(s) && (best < 0 || better(s, steps[best])) {
			best = i
		}
	}
	if best >= 0 {
		return best
	}
	for i, s := range steps {
		if !hasNet(s) {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		if better(s, steps[best]) {
			best = i
		}
	}
	if best >= 0 {
		return best
	}
	// 2a: a valued variant whose price is unknown, the first in engine order (the plain step
	// before its omen variants), before one with no value. Without a cost a larger expected
	// value does not make a variant better.
	if i := slices.IndexFunc(steps, func(s *Step) bool { return hasEV(s) && !s.CostKnown }); i >= 0 {
		return i
	}
	for i, s := range steps {
		if s.CostKnown && (best < 0 || displayCost(s.Cost) < displayCost(steps[best].Cost)) {
			best = i
		}
	}
	return max(best, 0)
}

// hasEV: the step is valued and has an expected value (not Desecration or Reforge), whatever its cost.
func hasEV(s *Step) bool {
	return s.Why == Valued && s.Kind != KindDesecrate && s.Kind != KindReforge && !math.IsNaN(s.EV) && !math.IsInf(s.EV, 0)
}

// hasNet: the step has a net that is one: valued, with a known cost (an unknown cost makes the net an
// upper bound), finite. Desecration and Reforge have no net.
func hasNet(s *Step) bool {
	return s.Why == Valued && s.CostKnown && s.Kind != KindDesecrate && s.Kind != KindReforge &&
		!math.IsNaN(s.Net) && !math.IsInf(s.Net, 0)
}

// verdictOf orders the rows and decides the verdict (§6.5, Revision 6 rule 4): the best
// qualifying step first, then Gains by net, Unvalued in group order with the rows too close to
// call first, Loses by the amount they print, smallest loss first. Without a qualifying step: V9
// when some step is a rough gain or no step has a usable net, else V8 when a row is under Could
// not be valued, else V7. Gains and usable nets are looked for over every variant, not only the
// rows: a row can be a loss with a rough gain behind it.
func verdictOf(rows []*Step) ([]*Step, Verdict) {
	if len(rows) == 0 {
		return nil, Verdict{ID: VNothingApplies}
	}
	best := -1
	for i, s := range rows {
		if s.Standing == Gains && qualifies(s) && (best < 0 || better(s, rows[best])) {
			best = i
		}
	}
	var head []*Step
	if best >= 0 {
		rows[best].Standing = Best
		head = []*Step{rows[best]}
	}
	rank := func(s *Step) int { return int(s.Standing) }
	rest := slices.DeleteFunc(slices.Clone(rows), func(s *Step) bool { return s.Standing == Best })
	slices.SortStableFunc(rest, func(a, b *Step) int {
		if c := cmp.Compare(rank(a), rank(b)); c != 0 {
			return c
		}
		if a.Standing == Unvalued {
			return cmp.Compare(b2i(closeCall(b)), b2i(closeCall(a)))
		}
		return cmp.Compare(printedNet(b), printedNet(a))
	})
	out := append(head, rest...)

	var roughGain, anyUsable, anyUnvalued bool
	for _, row := range out {
		for _, s := range append([]*Step{row}, row.Variants...) {
			roughGain = roughGain || s.Standing == Gains
			anyUsable = anyUsable || s.Standing == Gains || s.Standing == Loses || s.Standing == Best
		}
		anyUnvalued = anyUnvalued || row.Standing == Unvalued
	}
	switch {
	case best >= 0:
		return out, Verdict{ID: VBest}
	case roughGain || !anyUsable:
		return out, Verdict{ID: VNoneValued}
	case anyUnvalued:
		return out, Verdict{ID: VNoValuedGain}
	}
	return out, Verdict{ID: VNoGain}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
