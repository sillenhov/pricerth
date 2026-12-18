package ui

import (
	"pricerth/internal/craft"
	"strings"
)

func currencyEffect(a craft.CraftAction) string {
	switch a.Step.Currency {
	case "prepare":
		return a.Name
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

// Unit prices belong on stash tiles. The spend and selected action use
// the whole step, which can include a second consumable.
func (vm *viewModel) unitCaption(a craft.CraftAction, name string) string {
	for _, u := range a.Uses {
		if u.Name == name && u.Known {
			return vm.targetCost(u.Each)
		}
	}
	if name == a.Step.Name && a.Step.OmenName == "" && a.Known {
		return vm.targetCost(a.Cost)
	}
	return "Unpriced"
}

func (vm *viewModel) stepCaption(a craft.CraftAction) string {
	if a.Known {
		return vm.targetCost(a.Cost)
	}
	if a.Cost > 0 {
		return vm.targetCost(a.Cost) + " + unpriced"
	}
	return "Cost unknown"
}

func (vm *viewModel) currencyTip(a craft.CraftAction, cost string) string {
	tip := a.Step.Name + " · " + cost
	if omen := a.Step.OmenName; omen != "" {
		tip += "\n" + omen + " · " + vm.unitCaption(a, omen) + "\nTotal · " + vm.stepCaption(a)
	}
	tip += "\n" + currencyEffect(a)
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
		price = vm.unitCaption(a, name)
		if len(choices) < 3 {
			choices = append(choices, a.Step.Name)
		}
	}
	return benchTile{icon: name, title: strings.TrimPrefix(name, "Omen of "), caption: price, tip: name + " · " + price + "\nArm first, then use " + strings.Join(choices, " or ") + ". The selected step total includes the omen.", active: s.omen == name, press: func() { s.omen = name; s.group = "Orbs"; s.selected = nil; s.clearSearch(); vm.redraw() }}
}
