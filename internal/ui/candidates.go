package ui

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"pricerth/internal/character"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

type candidate struct {
	crafted bool
	raw     string // session-only item text for the local PoB2 engine
	name    string
	item    *parser.Item
	cost    float64
	offer   *price.Listing
}
type candidateLibrary struct {
	input, ask, notice string
	manual             []candidate
	fresh, forCheck    *price.Result
}

func localInput(text string, limit int64) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("Enter a local path or paste the contents.")
	}
	if int64(len(text)) > limit {
		return "", fmt.Errorf("Input is too large.")
	}
	if strings.ContainsAny(text, "\r\n") || strings.HasPrefix(text, "Item Class:") || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "{") || len(text) > 4096 {
		return text, nil
	}
	if strings.HasPrefix(text, `\\`) || strings.HasPrefix(text, "//") {
		return "", fmt.Errorf("Choose a local file.")
	}
	info, err := os.Stat(text)
	if err != nil {
		return text, nil
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return "", fmt.Errorf("Choose a regular file within the size limit.")
	}
	f, err := os.Open(text)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return "", fmt.Errorf("Input exceeds the size limit.")
	}
	return string(b), err
}
func importedItem(text string) (*parser.Item, error) {
	it, _, err := candidateCopy(text)
	return it, err
}
func candidateCopy(text string) (*parser.Item, string, error) {
	body, err := localInput(text, 1<<20)
	if err != nil {
		return nil, "", err
	}
	it, err := parser.Parse(strings.ReplaceAll(strings.TrimPrefix(body, "\ufeff"), `\n`, "\n"))
	if err != nil || it == nil || it.Class == "" || it.BaseType == "" {
		return nil, "", fmt.Errorf("Could not read the item. Paste the advanced item text or choose its text file.")
	}
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(it.Raw, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Note:") {
			continue
		}
		lines = append(lines, line)
	}
	it.Note, it.Raw = nil, ""
	return it, strings.Join(lines, "\n"), nil
}
func (vm *viewModel) addCandidate() {
	d := &vm.desk.library
	it, raw, err := candidateCopy(d.input)
	if err == nil {
		var cost float64
		cost, err = readAmount(d.ask)
		if err == nil {
			d.manual = append(d.manual, candidate{raw: raw, name: it.DisplayName(), item: it, cost: cost})
			d.input, d.ask, d.notice = "", "", "Added "+it.DisplayName()
			if vm.summarize != nil && cost > 0 {
				vm.recordOffers(nil, it.Class, vm.summarize(it), cost)
			}
			vm.desk.problem = ""
			vm.invalidateCandidates()
		}
	}
	if err != nil {
		vm.desk.problem = err.Error()
	}
	vm.redraw()
}
func (vm *viewModel) invalidateCandidates() {
	vm.desk.aim.result = nil
	vm.cancelJob()
	vm.desk.reverse.plans = nil
	vm.desk.deals.report = nil
	vm.desk.deals.flips = nil
	vm.desk.decision.result = nil
	vm.desk.hero.shopping = nil
}
func (vm *viewModel) candidateSource() *price.Result {
	d := &vm.desk.library
	if d.fresh != nil && d.forCheck == vm.res {
		return d.fresh
	}
	return vm.res
}
func (vm *viewModel) candidates() []candidate {
	ls := slices.Clone(vm.desk.library.manual)
	res := vm.candidateSource()
	if res == nil {
		return ls
	}
	seen := map[string]bool{}
	for _, l := range res.MarketListings() {
		if l.Divine <= 0 || !finite(l.Divine) || res.IsOwn(l) || l.Status == price.ListingDuplicate || l.Status == price.ListingBait || l.Status == price.ListingUnpriced || l.Item == nil {
			continue
		}
		if own := vm.res.OwnListing; own != nil && (own.ID != "" && own.ID == l.ID || own.Seller != "" && strings.EqualFold(own.Seller, l.Seller)) {
			continue
		}
		if l.ID != "" {
			if seen[l.ID] {
				continue
			}
			seen[l.ID] = true
		}
		name := l.Item.Name
		if name == "" {
			name = l.Item.BaseType
		}
		ls = append(ls, candidate{name: name, item: l.Item.CraftCopy(), cost: l.Divine, offer: &l})
	}
	return ls
}
func (vm *viewModel) findCandidates() {
	query, check := vm.lookup, vm.res
	if query == nil {
		return
	}
	var choices []price.FilterChoice
	for _, c := range vm.filters.applied {
		if customized(c) {
			choices = append(choices, c)
		}
	}
	vm.runJob("Checking the current trade search…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		r := query(ctx, choices)
		if r == nil || r.FilterError != "" || r.League != check.League {
			return nil, fmt.Errorf("The search did not return usable results for this league.")
		}
		for _, s := range r.Sources {
			if s.Source == price.SourceTrade && s.Err != nil {
				return nil, fmt.Errorf("Trade search failed. The previous results are unchanged.")
			}
		}
		return func() {
			d := &vm.desk.library
			d.fresh, d.forCheck = r, check
			vm.recordOffers(r, "", nil, 0)
			d.notice = "Search complete · " + plural(len(r.MarketListings()), "listing", "listings")
			vm.invalidateCandidates()
		}, nil
	})
}

// Include only identified equipment the player deliberately kept open.
// Use the original item text in memory and discard its listing note.
func (vm *viewModel) openEquipment() []candidate {
	var choices []candidate
	seen := map[string]bool{}
	for _, c := range vm.desk.library.manual {
		seen[c.raw] = true
	}
	for other := range vm.links {
		if other == vm || other.home || !(other.pinned || other.desk.open) || other.sessions.store.Dir != vm.sessions.store.Dir || other.leagueName() != vm.leagueName() || other.item == nil || other.item.Unidentified || len(character.Slots(other.item.Class)) == 0 || !strings.Contains(other.item.Raw, "\n") {
			continue
		}
		it, raw, err := candidateCopy(other.item.Raw)
		if err != nil || seen[raw] {
			continue
		}
		seen[raw] = true
		choices = append(choices, candidate{item: it, raw: raw, name: it.DisplayName()})
	}
	slices.SortFunc(choices, func(a, b candidate) int {
		if diff := cmp.Compare(a.name, b.name); diff != 0 {
			return diff
		}
		return cmp.Compare(a.raw, b.raw)
	})
	return choices
}
func (vm *viewModel) candidateRows() []formRow {
	d := &vm.desk.library
	rows := []formRow{heading("Starting items and offers"), hint("Use results from this check or paste an item you found. Imports stay in this window.")}
	if vm.lookup != nil {
		rows = append(rows, buttons(button("Search with current filters", vm.findCandidates)))
	}
	rows = append(rows, field("Advanced item text or local file", &d.input, "Ctrl+Alt+C item text or path"), field("Asking price in divine", &d.ask, "0 if already owned"), buttons(button("Add candidate", vm.addCandidate)))
	if vm.desk.page == "Opportunities" || vm.desk.page == "Build goals" {
		if items := vm.openEquipment(); len(items) > 0 {
			rows = append(rows, heading("From other open windows"), hint("Use the asking price above, or leave it blank for an item you own. These copies stay in this window."))
			for _, c := range items {
				rows = append(rows, buttons(button("Add "+c.name, func() {
					cost := 0.
					if strings.TrimSpace(d.ask) != "" {
						var e error
						cost, e = readAmount(d.ask)
						if e != nil {
							vm.desk.problem = e.Error()
							vm.redraw()
							return
						}
					}
					c.cost = cost
					d.manual = append(d.manual, c)
					vm.desk.problem, d.ask, d.notice = "", "", "Added "+c.name
					vm.invalidateCandidates()
					vm.redraw()
				})))
			}
		}
	}
	if d.notice != "" {
		rows = append(rows, hint(d.notice))
	}
	for i, c := range d.manual {
		rows = append(rows, fact(c.name, vm.targetCost(c.cost)), buttons(button("Remove candidate "+count(i+1), func() {
			d.manual = slices.Delete(d.manual, i, i+1)
			d.notice = ""
			vm.invalidateCandidates()
			vm.redraw()
		})))
	}
	return rows
}
