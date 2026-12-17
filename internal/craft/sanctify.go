package craft

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"pricerth/internal/parser"
)

// Sanctification estimates the change in rolled stats at today's prices.
// The premium or discount for the locked state is outside the ratio model.
type Sanctification struct {
	Examples                              []string
	Samples                               int
	Values                                []float64 `json:"-"` // sorted, for local price sensitivity comparisons
	Low, Median, High, Net, Ahead, Behind float64
}

const sanctifySamples = 400

func scalable(m parser.Mod, j int) bool {
	if m.Unscalable || !rerolled(m) || m.Header <= 0 {
		return false
	}
	// A number in fixed wording (e.g. "per 100 Life") must survive.
	return rangeAt(m.Ranges, j) != (parser.Range{})
}

func scaledRoll(m parser.Mod, j, percent int) float64 {
	v := m.Values[j]
	if !scalable(m, j) {
		return v
	}
	r := m.Ranges[j]
	precision := max(decimals(v), decimals(r.Min), decimals(r.Max))
	scale := math.Pow10(precision)
	return math.Copysign(math.Ceil(math.Abs(v)*scale*float64(percent)/100-1e-9)/scale, v)
}

// A multiplier belongs to one affix, including every line of a hybrid.
// The displayed numbers already include catalyst increases.
func sanctifiedCopy(p *parser.Item, draw func() int) *parser.Item {
	h := *p
	h.Mods = slices.Clone(p.Mods)
	h.Sanctified = true
	h.Note = nil
	factors := map[int]int{}
	for i := range h.Mods {
		m := &h.Mods[i]
		if !rerolled(*m) || m.Unscalable || m.Header <= 0 {
			continue
		}
		spots := numberRe.FindAllStringIndex(m.Text, -1)
		if len(spots) != len(m.Values) || len(m.Ranges) > len(m.Values) {
			return nil
		}
		k, ok := factors[m.Header]
		if !ok {
			k = draw()
			factors[m.Header] = k
		}
		m.Values = slices.Clone(m.Values)
		var b strings.Builder
		last := 0
		for j, pos := range spots {
			if !scalable(*m, j) {
				continue
			}
			v := scaledRoll(*m, j, k)
			b.WriteString(m.Text[last:pos[0]])
			var sign byte
			if c := m.Text[pos[0]]; c == '+' || c == '-' {
				sign = c
			}
			b.WriteString(signed(sign, v))
			last = pos[1]
			m.Values[j] = v
		}
		b.WriteString(m.Text[last:])
		m.Text = b.String()
	}
	return &h
}

func (ad *advisor) sanctification(a *Advice, f *Finish) (*Sanctification, error) {
	p := ad.p
	if !p.Advanced || len(p.Dropped) > 0 {
		return nil, nil
	}
	preview := &Sanctification{}
	for _, m := range p.Mods {
		if len(preview.Examples) == 3 {
			break
		}
		if !rerolled(m) || m.Unscalable {
			continue
		}
		var spans []string
		for j := range m.Values {
			if !scalable(m, j) {
				continue
			}
			lo, hi := scaledRoll(m, j, 78), scaledRoll(m, j, 122)
			if lo != hi {
				spans = append(spans, num(min(lo, hi))+"–"+num(max(lo, hi)))
			}
		}
		if len(spans) > 0 {
			preview.Examples = append(preview.Examples, m.Text+" → "+strings.Join(spans, ", "))
		}
	}
	if len(preview.Examples) == 0 {
		return nil, nil
	}
	if !ad.in.Plan || ad.in.Value == nil || ad.in.PriceBound != BoundNone || !nowValued(a.Now) || !f.Known {
		return preview, nil
	}
	rng := rand.New(rand.NewPCG(seed1, seed2+1))
	draw := func() int { return 78 + rng.IntN(45) }
	values := make([]float64, 0, sanctifySamples)
	var total float64
	wins, losses := 0, 0
	for range sanctifySamples {
		if err := ad.ctx.Err(); err != nil {
			return nil, err
		}
		h := sanctifiedCopy(p, draw)
		if h == nil {
			return preview, nil
		}
		v := ad.in.Value.Value(h)
		// Never discard a bad draw and quote odds only on successes.
		if !nowValued(v) {
			return preview, nil
		}
		total += v.Divine
		values = append(values, v.Divine)
		if above(v.Divine, a.Now.Divine+f.Cost, a.Now.Divine) {
			wins++
		}
		if below(v.Divine, a.Now.Divine, a.Now.Divine) {
			losses++
		}
	}
	if !finite(total) {
		return preview, nil
	}
	slices.Sort(values)
	n := len(values)
	preview.Samples, preview.Values = n, values
	preview.Low, preview.Median, preview.High = values[n/10], (values[n/2-1]+values[n/2])/2, values[9*n/10-1]
	preview.Net = total/float64(n) - a.Now.Divine - f.Cost
	preview.Ahead, preview.Behind = float64(wins)/float64(n), float64(losses)/float64(n)
	return preview, ad.ctx.Err()
}
