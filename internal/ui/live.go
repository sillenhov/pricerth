package ui

import "pricerth/internal/price"

// Follow checks for the lifetime of the tray window. Each item starts
// with its own jobs, filters and editor. Only the display unit follows.
func (vm *viewModel) followChecks(opts Options, previous *viewModel) {
	vm.live = &opts
	vm.pinned = true
	// A fixed window isn't an instruction to save every inspected item.
	// Only explicit copies inherit the user's normal draft preferences.
	vm.desk.items.enabled = false
	if previous != nil {
		vm.chosen = previous.chosen
	}
	if vm.waitingForItem() {
		vm.Done, vm.noItem = true, true
	}
}

func (vm *viewModel) waitingForItem() bool {
	return vm.live != nil && vm.item == nil && vm.Error == ""
}

type liveCopy struct {
	page     string
	find     commandSearch
	unit     price.Unit
	expanded bool
}

// Open editors on a snapshot. Replacing the next price must never cancel
// a craft, discard a draft or interrupt a Profit Maker scan.
func (vm *viewModel) openLiveCopy(expanded bool) {
	if vm.openOffer == nil || vm.res == nil || vm.item == nil || vm.live == nil {
		return
	}
	item := *vm.item
	result := *vm.res
	result.Item = &item
	final := make(chan *price.Result, 1)
	final <- &result
	close(final)
	start := &liveCopy{page: vm.desk.page, find: vm.desk.find, unit: vm.chosen, expanded: expanded}
	vm.desk.page, vm.desk.find = "", commandSearch{}
	vm.openOffer(Check{Item: &item, Options: *vm.live, Final: final, snapshot: start})
}
