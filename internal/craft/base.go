package craft

import (
	"sort"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/modvalue"
)

// Changing rarity changes the market. Show the legal transitions and their
// roll odds without carrying a base's price curve over to the resulting item.
type BaseOption struct {
	Action, Name               string
	Cost                       float64
	CostKnown                  bool
	Outcomes                   []string
	Example                    string
	Priority, Unknown, Assumed float64
	Removal                    bool
}

var baseActions = map[string]string{
	"transmute": "Upgrade to magic",
	"augment":   "Add a magic modifier",
	"regal":     "Upgrade to rare",
	"essence":   "Upgrade to rare with a fixed modifier",
	"annul":     "Remove a modifier",
}

func (ad *advisor) baseOptions() (*Advice, error) {
	a := ad.base
	steps, err := ad.in.Engine.Steps(ad.it)
	if err != nil {
		a.Verdict = engineFailure(err)
		a.Reasons = []string{err.Error()}
		return &a, ad.ctx.Err()
	}
	for _, s := range steps {
		if err := ad.ctx.Err(); err != nil {
			return nil, err
		}
		action := baseActions[s.Currency]
		if action == "" || s.Omen == omenLight {
			continue
		}
		d, err := ad.in.Engine.Outcomes(ad.it, s)
		if err != nil || !d.Exclusive || len(d.Outcomes) == 0 {
			if err != nil {
				a.Withheld = append(a.Withheld, err.Error())
			}
			continue
		}
		v := &variant{step: s}
		ad.price(v)
		if a.BudgetDivine > 0 && v.costKnown && v.cost > a.BudgetDivine+eps {
			a.OverBudget++
			continue
		}
		o := BaseOption{Action: action, Name: Title(&Step{Engine: s}, a.Class), Cost: v.cost, CostKnown: v.costKnown, Assumed: d.AssumedShare, Removal: s.Currency == "annul"}
		for _, roll := range d.Outcomes {
			text, priority := ad.baseRoll(roll)
			if text == "" {
				o.Unknown += roll.P
				continue
			}
			if priority {
				o.Priority += roll.P
				if o.Example == "" {
					o.Example = text
				}
			}
			if len(o.Outcomes) < 3 {
				o.Outcomes = append(o.Outcomes, share(roll.P)+" · "+text)
			}
		}
		a.BaseOptions = append(a.BaseOptions, o)
	}
	a.CostSourceOff = ad.in.CostSourceOff && !ad.anyPriceKnown()
	switch {
	case len(a.BaseOptions) > 0:
		a.Verdict = Verdict{ID: VBase}
	case a.OverBudget > 0:
		a.Verdict = Verdict{ID: VOverBudget}
	default:
		a.Verdict = Verdict{ID: VNothingApplies}
	}
	if err := ad.ctx.Err(); err != nil {
		return nil, err
	}
	return &a, nil
}

func (ad *advisor) baseRoll(o htc.Outcome) (string, bool) {
	if o.Added == nil {
		_, rem, _, ok := hypothetical(ad.p, ad.it, KindAnnul, o)
		if !ok {
			return "", false
		}
		return "Lose " + oneLine(rem), false
	}
	text, ok := rangeText(o.Added.Text, o.Added.Ranges)
	mid, read := rollText(o.Added)
	if !ok || !read {
		return "", false
	}
	for _, line := range strings.Split(mid, "\n") {
		role := ad.rules.Role(ad.p.Class, line)
		if role == modvalue.Key || role == modvalue.Valuable {
			return oneLine(text), true
		}
	}
	return oneLine(text), false
}

// A change of rarity needs a new price check. Give the least expensive
// known way to change rarity, leaving build-specific choices to Plan.
func basePick(options []BaseOption) *BaseOption {
	var best *BaseOption
	for i := range options {
		b := &options[i]
		if b.Removal || b.Action == baseActions["augment"] || !b.CostKnown || b.Cost <= 0 || !finite(b.Cost) || b.Assumed > RoughShare || b.Unknown > eps {
			continue
		}
		if best == nil || b.Cost < best.Cost || b.Cost == best.Cost && b.Priority > best.Priority {
			best = b
		}
	}
	return best
}

func (r renderer) baseRow(b BaseOption, page string) Line {
	cost := "Cost unknown"
	if b.CostKnown {
		cost = r.money(b.Cost, 3)
	}
	hint := ""
	switch {
	case b.Removal:
		hint = strings.Join(b.Outcomes, "\n")
	case len(b.Outcomes) == 1 && b.Unknown < eps:
		hint = "Guaranteed · " + strings.TrimPrefix(b.Outcomes[0], "100% · ")
	default:
		hint = share(b.Priority) + " chance of a stat rated highly by your settings"
		if b.Unknown > eps {
			hint = "At least " + hint + " · " + share(b.Unknown) + " unreadable"
		}
		if b.Example != "" && page != "" {
			hint += "\nExample · " + b.Example
		}
	}
	if b.Assumed > eps {
		hint += " · " + share(b.Assumed) + " estimated weights"
	}
	details := append([]string{"Cost per use\t" + cost}, b.Outcomes...)
	return Line{Page: page, Kind: LineStep, Text: b.Name, Right: cost, Hint: hint, Details: details}
}

func (r renderer) baseLines() []Line {
	var lines []Line
	pick := basePick(r.a.BaseOptions)
	if r.a.PriceBound == BoundCeiling {
		lines = append(lines, Line{Kind: LineDetail, Text: "The price above is an upper limit. We can’t predict the resale price after the upgrade."})
	}
	if pick != nil {
		aim := "Lowest quoted cost to make it rare"
		if pick.Action == baseActions["transmute"] {
			aim = "Lowest quoted cost to make it magic"
		}
		lines = append(lines, Line{Kind: LineHeading, Text: aim, Right: "Cost per use"}, r.baseRow(*pick, ""))
		if pick.Example != "" && len(pick.Outcomes) > 1 {
			lines = append(lines, Line{Kind: LineDetail, Text: "One possible roll · " + pick.Example})
		}
		for _, b := range r.a.BaseOptions {
			if b.Name == "Regal Orb" && b.CostKnown && b.Cost > pick.Cost {
				lines = append(lines, Line{Kind: LineDetail, Text: "A Regal Orb costs " + r.money(b.Cost, 3) + " and adds a random modifier."})
				break
			}
		}
		if r.a.PriceBound != BoundCeiling {
			lines = append(lines, Line{Kind: LineDetail, Text: "Check the item again after the upgrade. Its new sale price is unknown."})
		}
	} else {
		lines = append(lines, Line{Kind: LineDetail, Text: "No upgrade has both a known cost and reliable roll information."})
	}
	if r.a.CostSourceOff {
		lines = append(lines, Line{Kind: LineDetail, Text: costSourceOff})
	}
	lines = append(lines, Line{Kind: LineHeading, Text: "Want a specific modifier?"}, Line{Kind: LineDetail, Text: "Press P to choose your stats and compare the cost of reaching them."})
	for _, kind := range []string{"transmute", "regal", "augment", "annul", "essence"} {
		var options []BaseOption
		for _, b := range r.a.BaseOptions {
			if b.Action == baseActions[kind] {
				options = append(options, b)
			}
		}
		if len(options) == 0 {
			continue
		}
		sort.SliceStable(options, func(i, j int) bool {
			a, b := options[i], options[j]
			if a.CostKnown != b.CostKnown {
				return a.CostKnown
			}
			return a.Cost < b.Cost
		})
		page := "Orbs"
		if kind == "essence" {
			page = "Essences"
		}
		lines = append(lines, Line{Page: page, Kind: LineHeading, Text: baseActions[kind], Right: "Cost per use"})
		for _, b := range options {
			row := r.baseRow(b, page)
			if pick != nil && b.Name == pick.Name {
				row.Text += " · suggested"
			}
			lines = append(lines, row)
		}
	}
	return append(lines, Line{Page: "Orbs", Kind: LineNote, Text: "Odds from POE2 How To Craft " + r.a.Patch + "."})
}
