package ui

import (
	"fmt"
	"pricerth/internal/craft"
	"strings"
)

func currencyEffect(a craft.CraftAction) string {
	switch a.Step.Currency {
	case "transmute":
		return "Turns a normal item magic and rolls its first modifier."
	case "augment":
		return "Fills the open prefix or suffix on a magic item."
	case "regal":
		return "Turns a magic item rare and adds a modifier."
	case "exalt":
		return "Adds a modifier in an open rare slot."
	case "annul":
		return "Removes one eligible modifier. A removed roll may be hard to replace."
	case "chaos":
		return "Replaces one eligible modifier on a rare item."
	case "essence":
		return "Turns a magic item rare and adds " + essenceEffect(a) + "."
	case "perfect-essence":
		return "Removes a modifier on a rare item and adds " + essenceEffect(a) + "."
	case "desecrate":
		return "Choose a desecrated modifier from the modeled offers."
	case "forgemark":
		return "Choose an ordinary unlocked modifier to replace. Reforge all marked slots together."
	case "reforge":
		return "Rerolls and permanently fractures marked slots. The weights are estimates."
	case "divine":
		return "Rerolls values within their tiers. Requires no Keep locks."
	}
	return a.Name
}
func essenceEffect(a craft.CraftAction) string {
	label := ""
	for _, o := range a.Outcomes {
		if o.P <= 0 || o.Added == nil {
			continue
		}
		name := (craft.TargetMod{Text: strings.ReplaceAll(o.Added.Text, "\n", " · ")}).Label()
		if label != "" && label != name {
			return "an essence modifier"
		}
		label = name
	}
	if label == "" {
		return "an essence modifier"
	}
	return label
}
func (vm *viewModel) currencyTip(a craft.CraftAction, cost string) string {
	header := a.Step.Name
	if a.Step.OmenName != "" {
		header += " + " + a.Step.OmenName
	}
	tip := fmt.Sprintf("%s · %s\n%s", header, cost, currencyEffect(a))
	if len(vm.desk.sim.locks) > 0 {
		tip += " Keep locks are protected."
	}
	if a.Evidence == "Estimated" {
		tip += " Estimated odds."
	}
	return tip
}
func (vm *viewModel) omenTile(name string) benchTile {
	s := &vm.desk.sim
	price := "Unpriced"
	var choices []string
	for _, a := range s.actions {
		if a.Step.OmenName != name {
			continue
		}
		for _, u := range a.Uses {
			if u.Name == name && u.Known {
				price = vm.targetCost(u.Each)
			}
		}
		if len(choices) < 3 {
			choices = append(choices, a.Step.Name)
		}
	}
	return benchTile{icon: name, title: strings.TrimPrefix(name, "Omen of "), caption: price, tip: name + " · " + price + "\nArm first, then use " + strings.Join(choices, " or ") + ". The next tile price includes this omen.", active: s.omen == name, press: func() { s.omen = name; s.group = "Orbs"; s.selected = nil; s.clearSearch(); vm.redraw() }}
}
