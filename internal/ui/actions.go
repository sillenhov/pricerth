package ui

// The actions row (overlay spec §6.5) and which panel is open. Pure; no GTK.

// actionView is one action: a key-cap and a word, one button.
type actionView struct {
	Key   string // "L"
	Label string // "Listings 12"
	Cmd   keyCommand
	Panel panelKind // the panel it opens; panelNone for Trade site
	Open  bool      // its panel is open: Bone text, Brass underline
	Right bool      // right-aligned (Details)
}

// hasListings reports whether the Listings panel has something to show.
func (vm *viewModel) hasListings() bool {
	if vm.Error != "" {
		return false
	}
	entries, _ := vm.panelListings()
	return len(entries) > 0
}

// actions are the actions shown, left to right.
func (vm *viewModel) actions() []actionView {
	st := vm.state()
	switch st {
	case stateNoItem:
		return nil
	case stateError:
		return []actionView{{Key: "I", Label: "Details", Cmd: keyDetails, Panel: panelDetails, Right: true, Open: vm.Panel == panelDetails}}
	}
	if vm.quest() { // cannot be traded: nothing to list, craft or search
		return []actionView{{Key: "I", Label: "Details", Cmd: keyDetails, Panel: panelDetails, Right: true, Open: vm.Panel == panelDetails}}
	}
	var out []actionView
	hasOwn := vm.res != nil && vm.res.OwnListing != nil
	if (st != stateNoPrice || hasOwn) && st != stateWaiting && vm.hasListings() {
		_, bulk := vm.panelListings()
		word := "Listings"
		if bulk {
			word = "Offers"
		}
		out = append(out, actionView{Key: "L", Label: word + " " + count(vm.listingCount()), Cmd: keyListings, Panel: panelListings})
	}
	if vm.canCraft() {
		out = append(out, actionView{Key: "S", Label: "Crafts", Cmd: keyCrafts, Panel: panelCrafts})
	}
	if vm.targets && vm.canCraft() {
		out = append(out, actionView{Key: "P", Label: "Plan", Cmd: keyTargets, Panel: panelTargets})
	}
	if len(vm.filters.rows) != 0 {
		out = append(out, actionView{Key: "F", Label: "Filters", Cmd: keyFilters, Panel: panelFilters})
	}
	if safeURL(vm.tradeURL()) {
		out = append(out, actionView{Key: "O", Label: "Trade site", Cmd: keyTradeSite})
	}
	out = append(out, actionView{Key: "I", Label: "Details", Cmd: keyDetails, Panel: panelDetails, Right: true})
	for i := range out {
		out[i].Open = out[i].Panel != panelNone && out[i].Panel == vm.Panel
	}
	return out
}

// panelAvailable reports whether panel p can be opened now: only through an
// action that is shown.
func (vm *viewModel) panelAvailable(p panelKind) bool {
	for _, a := range vm.actions() {
		if a.Panel == p {
			return true
		}
	}
	return false
}

// togglePanel opens p (closing any other) or closes it when open. It returns
// false, changing nothing, when p cannot be opened.
func (vm *viewModel) togglePanel(p panelKind) bool {
	if p == panelNone {
		return false
	}
	if vm.Panel == p {
		vm.Panel = panelNone
		return true
	}
	if !vm.panelAvailable(p) {
		return false
	}
	vm.Panel = p
	return true
}

// panelFor is the panel a key opens.
func panelFor(cmd keyCommand) panelKind {
	switch cmd {
	case keyListings:
		return panelListings
	case keyDetails:
		return panelDetails
	case keyCrafts:
		return panelCrafts
	case keyTargets:
		return panelTargets
	case keyFilters:
		return panelFilters
	}
	return panelNone
}

// Keep shortcuts available even when their secondary panels are folded.
func (vm *viewModel) quickActions() []actionView {
	all := vm.actions()
	if vm.Panel != panelNone || vm.state() != stateFinal {
		return all
	}
	var out []actionView
	for _, cmd := range []keyCommand{keyListings, keyFilters, keyTargets, keyCrafts, keyDetails} {
		for _, a := range all {
			if a.Cmd != cmd {
				continue
			}
			if a.Cmd == keyCrafts && vm.targets {
				continue
			}
			if a.Cmd == keyTargets || a.Cmd == keyCrafts {
				a.Label = "Craft"
			}
			if a.Cmd == keyDetails && len(out) >= 3 {
				continue
			}
			out = append(out, a)
		}
	}
	return out
}
