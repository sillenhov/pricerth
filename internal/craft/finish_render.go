package craft

import (
	"fmt"
	"strings"

	"pricerth/internal/numfmt"
)

func (r renderer) finishLines() []Line {
	var lines []Line
	for _, league := range []bool{true, false} {
		start := len(lines)
		shown := false
		for _, f := range r.a.Finishes {
			if f.League != league {
				continue
			}
			if !shown {
				title := "Permanent changes"
				if league {
					title = "Marks and fractures"
				}
				lines = append(lines, Line{Kind: LineHeading, Text: title, Right: "Cost per use"})
				if league {
					lines = append(lines, Line{Kind: LineDetail, Text: "Apply all marks before reforging. Each replacement is permanent. Hover to compare modifiers."})
				} else {
					for _, prep := range r.a.Prep {
						lines = append(lines, Line{Kind: LineDetail, Text: prep})
					}
				}
				shown = true
			}
			right := "Cost unknown"
			if f.Known {
				right = r.money(f.Cost, numfmt.SigQuoted)
			}
			d := []string{f.Summary}
			for _, u := range f.Uses {
				if len(f.Uses) == 1 {
					continue
				} // already in the title
				v := "Price unknown"
				if u.Known {
					v = r.money(u.Each, numfmt.SigQuoted)
				}
				d = append(d, u.Name+"\t"+v)
			}
			d = append(d, f.Details...)
			if len(f.Replacements) > 0 {
				d = append(d, "Each example uses a single mark. The estimates use ordinary roll weights and omit the resale effect of locking the new modifier.")
				d = append(d, "Modifier to replace\tAverage net  ·  Profit chance")
				for _, x := range f.Replacements {
					net, _ := r.signed(x.Net)
					d = append(d, "Replace "+x.Target+"\t"+net+"  ·  "+share(x.Ahead))
				}
			}
			if f.AtRisk > 0 {
				d = append(d, "Loss if destroyed\t"+r.value(f.AtRisk))
			}
			if f.BreakEven > 0 {
				d = append(d, "Assuming a 50% chance of destruction, the surviving item must average twice your total stake to break even.",
					"Break-even on survival\t"+r.value(f.BreakEven))
			}
			if s := f.Sanctify; s != nil {
				d = append(d, s.Examples...)
				if s.Samples > 0 {
					net, _ := r.signed(s.Net)
					d = append(d, fmt.Sprintf("Rough model · %d draws on ranged rolls. Fixed numbers and fractures stay put. No adjustment for the locked state.", s.Samples),
						"Middle 80% of values\t"+r.value(s.Low)+" – "+r.value(s.High),
						"Median value\t"+r.value(s.Median),
						"Mean after costs vs now\t"+net,
						"Above cost and current value\t"+share(s.Ahead),
						"Lower item value\t"+share(s.Behind))
				}
			}
			name := f.Name
			if len(f.Uses) == 1 && !f.Forgemark && f.Uses[0].Name != name {
				name += " · " + f.Uses[0].Name
			}
			hint := f.Summary
			switch {
			case f.Forgemark:
				hint = "Replace one chosen modifier with a random fracture."
				if len(f.Replacements) > 0 {
					x := f.Replacements[0]
					net, _ := r.signed(x.Net)
					hint = "Example · replace " + x.Target + "\nRough estimate " + net + "  ·  " + share(x.Ahead) + " chance of profit"
				}
			case f.Name == "Sanctification":
				hint = "Activate Omen of Sanctification, then use a Divine Orb. Each roll can shift by up to 22%. Most crafting stops."
			case f.Name == "Double corruption":
				hint = "The entire item and the currency are at risk."
			case strings.HasPrefix(f.Name, "Guaranteed"):
				name = "Vaal Orb + Omen of Corruption"
				hint = "Forces a change. The item can still lose value."
			}
			lines = append(lines, Line{Kind: LineStep, Indent: 1, Text: name, Right: right, Details: d, Hint: hint})
			if f.AtRisk > 0 {
				lines = append(lines, Line{Kind: LineFact, Text: "Loss if destroyed", Right: r.value(f.AtRisk), Gain: -1})
			} else if f.Name == "Double corruption" {
				lines = append(lines, Line{Kind: LineDetail, Text: "Total loss needs both an item estimate and a currency price."})
			}
			switch {
			case f.BreakEven > 0:
				lines = append(lines, Line{Kind: LineFact, Text: "Break-even if half survive", Right: r.value(f.BreakEven)})
			case f.Sanctify != nil && f.Sanctify.Samples > 0:
				s := f.Sanctify
				lines = append(lines, Line{Kind: LineFact, Text: "Chance of profit after costs", Right: share(s.Ahead)},
					Line{Kind: LineFact, Text: "Chance the item loses value", Right: share(s.Behind)},
					Line{Kind: LineFact, Text: "Middle 80% of estimated values", Right: r.value(s.Low) + " – " + r.value(s.High)},
					Line{Kind: LineNote, Indent: 1, Text: "Rough estimates from rolled stats. Buyers may pay less for a locked item."})
			}
		}
		page := "Finish"
		if league {
			page = "Marks"
		}
		if !league && (r.a.Verdict.ID == VCorrupted || r.a.Verdict.ID == VFinishing && start == 0) {
			page = ""
		}
		for i := start; i < len(lines); i++ {
			lines[i].Page = page
		}
	}
	if len(r.a.Finishes) == 0 {
		for _, prep := range r.a.Prep {
			lines = append(lines, Line{Kind: LineDetail, Text: prep})
		}
	}
	for _, g := range r.a.Strategies {
		page := "Marks"
		if r.a.Verdict.Reason == PendingForgemark {
			page = ""
		}
		lines = append(lines, Line{Page: page, Kind: LineHeading, Text: g.Title, Right: g.Evidence})
		for _, step := range g.Steps {
			lines = append(lines, Line{Page: page, Kind: LineDetail, Text: step})
		}
		lines = append(lines, Line{Page: page, Kind: LineNote, Text: g.Detail})
	}
	return lines
}
