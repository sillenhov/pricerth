package ui

import (
	"slices"

	"pricerth/internal/gamedata"
	"pricerth/internal/profit"
)

var profitGroups = []profit.Category{"", "Armour", "Weapons", "Accessories", "Jewels", "Flasks", "Gems", "Stackable Currency", "Endgame", "Relics", "Divination Cards", profit.Uniques, profit.Recipes, profit.Exchange}

func categoryGroup(cat profit.Category) profit.Category {
	for _, group := range profitGroups {
		if group == cat || (profit.Criteria{Class: string(group)}).IncludesClass(string(cat)) {
			return group
		}
	}
	return cat
}

// Keep one row when closed. The second button narrows a group without
// exposing a flat list of every class in the game.
func (vm *viewModel) categoryRows() []formRow {
	q := &vm.desk.finder.quick
	group := categoryGroup(q.category)
	var classes []profit.Category
	for _, c := range gamedata.TradeClasses() {
		if profit.Category(c) != group && categoryGroup(profit.Category(c)) == group {
			classes = append(classes, profit.Category(c))
		}
	}
	toggle := func(label, menu string) formButton {
		open := q.menu == menu
		return formButton{label + " ▾", func() {
			q.menu = menu
			if open {
				q.menu = ""
			}
			vm.redraw()
		}, open}
	}
	label := group.Label()
	if group != "" {
		label = "Category · " + label
	}
	bar := []formButton{toggle(label, "group")}
	if len(classes) > 0 {
		label := q.category.Label()
		if q.category == group {
			label = "Any type"
		}
		bar = append(bar, toggle(label, "type"))
	}
	out := []formRow{buttons(bar...)}
	if q.menu == "" {
		return out
	}
	items := profitGroups
	selected := group
	if q.menu == "type" {
		items = append([]profit.Category{group}, classes...)
		selected = q.category
	}
	for row := range slices.Chunk(items, 2) {
		var choices []formButton
		for _, cat := range row {
			name := cat.Label()
			if q.menu == "type" && cat == group {
				name = "Any type"
			}
			choices = append(choices, formButton{name, func() {
				q.category, q.menu = cat, ""
				vm.desk.problem = ""
				vm.redraw()
			}, cat == selected})
		}
		out = append(out, buttons(choices...))
	}
	return out
}
