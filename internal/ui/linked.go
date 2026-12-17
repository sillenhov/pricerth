package ui

import (
	"slices"

	"pricerth/internal/project"
)

// The platform UI thread owns all live views. Keep drafts window-local,
// but invalidate spending recommendations as soon as another view commits.
type projectWindows map[*viewModel]func()

func (g *projectWindows) join(vm *viewModel, raise func()) {
	if *g == nil {
		*g = make(projectWindows)
	}
	(*g)[vm] = raise
	vm.links = *g
}

func (vm *viewModel) leave() {
	vm.saveDraft()
	delete(vm.links, vm)
	vm.links = nil
}

func (vm *viewModel) syncWindows(list []project.CraftSession) {
	for other := range vm.links {
		if other == vm || vm.sessions.store.Dir != other.sessions.store.Dir {
			continue
		}
		d := &other.sessions
		d.list = slices.Clone(list)
		if other.home {
			if other.desk.page == "Projects" {
				other.redraw()
			}
			continue
		}
		s := d.current
		if s == nil || d.stale {
			continue
		}
		if slices.ContainsFunc(list, func(x project.CraftSession) bool { return x.ID == s.ID && x.Revision == s.Revision }) {
			continue
		}
		d.stale = true
		if other.companionOpen() && !d.editing && !d.review && other.retireCompanion != nil && vm.companionOpen() && vm.sessions.current != nil && vm.sessions.current.ID == s.ID && vm.sessions.current.Revision > s.Revision {
			other.retireCompanion()
			continue
		}
		d.guide = nil
		other.cancelJob()
		other.target.begin()
		other.target.solving = false
		other.desk.tree = branchView{}
		other.desk.retries = retryView{}
		other.redraw()
	}
}

func (vm *viewModel) currentProjectWindow() func() {
	old := vm.sessions.current
	if old == nil {
		return nil
	}
	for other, focus := range vm.links {
		d := &other.sessions
		if other != vm && !d.stale && !d.review && d.current != nil && d.current.ID == old.ID && d.current.Revision > old.Revision {
			return func() {
				if _, live := vm.links[other]; live {
					focus()
				}
			}
		}
	}
	return nil
}

// An item with the same base and item level may be an unrelated copy.
// Rejecting a match must leave the saved project and other windows alone.
func (vm *viewModel) differentCopy() {
	d := &vm.sessions
	*d = sessionState{store: d.store, list: d.list, budget: decimal(vm.desk.econ.Budget), notice: "Separate item. Your saved project is unchanged."}
	vm.target.reset()
	vm.desk.flex = flexibleState{}
	vm.solve()
}
