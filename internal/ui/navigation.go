package ui

import (
	"slices"
	"strings"
)

// These are the same controls as the quick card. The workspace owns its
// destination separately so F3 can return to the original popup and pin.
var itemPanels = []struct {
	page, title string
	panel       panelKind
}{
	{"Listings", "Compare listings", panelListings},
	{"Filters", "Adjust weights and required matches", panelFilters},
	{"Details", "Price details", panelDetails},
	{"Crafts", "Crafting advice", panelCrafts},
}

type navigation struct {
	more      bool
	previous  []string
	last      map[string]string
	returning bool
}

func (vm *viewModel) remember(from, to string) {
	n := &vm.desk.nav
	if from == "" || from == to || from == "Companion" {
		return
	}
	if n.last == nil {
		n.last = make(map[string]string)
	}
	for _, g := range deskSections {
		if slices.Contains(g.pages, from) {
			n.last[g.name] = from
		}
	}
	if !n.returning {
		n.previous = append(n.previous, from)
		if len(n.previous) > 32 {
			n.previous = n.previous[1:]
		}
	}
}
func (vm *viewModel) back() {
	n := &vm.desk.nav
	if vm.desk.find.active {
		vm.toggleCommands()
		return
	}
	for len(n.previous) > 0 {
		i := len(n.previous) - 1
		name := n.previous[i]
		n.previous = n.previous[:i]
		if name != vm.currentPanel() && (slices.Contains(vm.deskPages(), name)) {
			n.returning = true
			vm.goPanel(name)
			n.returning = false
			return
		}
	}
	if !vm.home {
		vm.toggleWorkspace()
	} else {
		vm.goPanel("Projects")
	}
}
func (vm *viewModel) tools(name string) {
	vm.cancelKeyTest()
	vm.desk.find = commandSearch{active: true, tool: name}
	vm.redraw()
}
func (vm *viewModel) pageTitle(page string) string {
	if page == "Sandbox" {
		return "Simulate"
	}
	if vm.home && page == "Projects" {
		return "Home"
	}
	return pageLabel(page)
}
func (vm *viewModel) itemContext() string {
	if !vm.desk.open || vm.companionOpen() {
		return ""
	}
	page := vm.renderPage()
	parts := []string{vm.pageTitle(page)}
	if page == "Sandbox" && vm.desk.tree.route != nil {
		parts = append(parts, "Rehearsal")
	} else if page == "Sandbox" && vm.desk.sim.custom {
		parts = append(parts, "Custom base")
		if vm.practice {
			parts = append(parts, "Fictional prices")
		}
	} else if !vm.home {
		source := "Live check"
		if vm.practice {
			source = "Practice · fictional prices"
		} else if vm.cmp != nil {
			source = "Simulation"
		}
		if vm.desk.items.preview {
			source = "Saved copy"
		}
		if page == "Sandbox" && !vm.practice {
			source = "Copy of checked item"
		}
		if vm.offerCopy {
			source = "Listing preview"
		}
		if vm.res != nil && !vm.res.EstimatedAt.IsZero() {
			source += " · " + vm.res.EstimatedAt.Local().Format("2 Jan 15:04")
		}
		parts = append(parts, source)
	}
	if s := vm.leagueName(); s != "" && !vm.practice {
		parts = append(parts, s)
	}
	return strings.Join(parts, "  ·  ")
}

func (vm *viewModel) showingCrafts() bool {
	if vm.desk.open {
		return vm.renderPage() == "Crafts"
	}
	return vm.Panel == panelCrafts
}
