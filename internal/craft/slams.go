package craft

import "context"

// Slams lists only additive single-draw actions with published weights.
// An omen is armed before the orb, including in the bill of materials.
func (p *TargetPlanner) Slams(ctx context.Context) []CraftAction {
	var out []CraftAction
	for _, a := range p.choices {
		if a.step.Currency != "exalt" || a.assumed || len(a.outcomes) == 0 {
			continue
		}
		switch a.step.OmenName {
		case "", "Omen of Sinistral Exaltation", "Omen of Dextral Exaltation":
		default:
			continue
		}
		if a.step.Omen != "" && a.step.OmenName == "" {
			continue
		}
		valid := true
		for _, o := range a.outcomes {
			if o.Removed >= 0 || o.Added == nil || o.P < 0 || !finite(o.P) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		v := CraftAction{Step: a.step, Name: a.instruction(), Known: true, Offers: 1, Evidence: "Verified", Outcomes: a.outcomes}
		for _, name := range []string{a.step.OmenName, a.step.Name} {
			if name == "" {
				continue
			}
			var cost float64
			var ok bool
			if p.in.CurrencyCost != nil {
				cost, ok = p.in.CurrencyCost(ctx, name)
			}
			v.Uses = append(v.Uses, Use{Name: name, Each: cost, Known: ok})
			v.Cost += cost
			v.Known = v.Known && ok
		}
		out = append(out, v)
	}
	return out
}
