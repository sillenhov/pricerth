package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/character"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// Never store a build or item export with a result. The report belongs
// to the in-memory import and is discarded when that import changes.
type shopReport struct {
	source                            *price.Result
	slot                              string
	budget                            float64
	results                           []shopResult
	skipped, limited, failed, partial int
}
type shopResult struct {
	name            string
	cost            float64
	trade, expanded bool
	perf            character.Performance
}
type shopRank struct {
	index  int
	change character.Change
	gain   float64
}

func (s *shopReport) rank(metric string) []shopRank {
	var out []shopRank
	for i, r := range s.results {
		for _, c := range r.perf.Changes {
			if c.Label == metric && c.After > c.Before {
				gain := (c.After - c.Before) / r.cost
				if finite(gain) {
					out = append(out, shopRank{i, c, gain})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b shopRank) int {
		if n := cmp.Compare(b.gain, a.gain); n != 0 {
			return n
		}
		return cmp.Compare(s.results[a.index].cost, s.results[b.index].cost)
	})
	return out
}

// Only unambiguous listings have a CraftCopy. Use printed lines and
// actual quality, never normalized comparison properties. Unsupported
// special domains need an advanced copy from the player.
func swapText(c candidate) string {
	it := c.item
	if it == nil || it.Unidentified || len(it.Dropped) > 0 {
		return ""
	}
	if c.offer == nil && !c.crafted {
		return c.raw
	}
	if it.BaseType == "" || it.Class == "" || it.ItemLevel <= 0 || it.RuneSockets < 0 || it.RuneSockets > 8 || it.Corrupted || it.Sanctified || it.Mirrored || it.CatalystQuality > 0 || strings.ContainsAny(it.Name+it.BaseType+it.Class, "\n\r") {
		return ""
	}
	lines := []string{"Item Class: " + it.Class, "Rarity: " + string(it.Rarity)}
	switch it.Rarity {
	case parser.RarityRare:
		if it.Name == "" {
			return ""
		}
		lines = append(lines, it.Name)
	case parser.RarityMagic, parser.RarityNormal:
	default:
		return ""
	}
	lines = append(lines, it.BaseType, "--------")
	if it.Quality > 0 {
		lines = append(lines, fmt.Sprintf("Quality: +%d%%", it.Quality), "--------")
	}
	if it.RuneSockets > 0 {
		lines = append(lines, "Sockets: "+strings.TrimSpace(strings.Repeat("S ", it.RuneSockets)), "--------")
	}
	lines = append(lines, "Item Level: "+count(it.ItemLevel), "--------")
	for _, m := range it.Mods {
		text := strings.TrimSpace(m.Text)
		if text == "" || strings.ContainsAny(text, "\n\r#") {
			return ""
		}
		switch m.Type {
		case parser.ModImplicit:
			text += " (implicit)"
		case parser.ModRune:
			if !c.crafted {
				return ""
			}
			text += " (rune)"
		case parser.ModExplicit, parser.ModFractured, parser.ModCrafted, parser.ModDesecrated:
		default:
			return ""
		}
		lines = append(lines, text)
	}
	return strings.Join(lines, "\n")
}

type swapCalc func(context.Context, string, string, string) (character.Performance, error)

func (s *shopReport) check(ctx context.Context, build string, entries []candidate, calc swapCalc) error {
	entries = slices.Clone(entries)
	slices.SortStableFunc(entries, func(a, b candidate) int { return cmp.Compare(a.cost, b.cost) })
	tested := 0
	for _, c := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if c.item == nil || !finite(c.cost) || c.cost <= 0 || s.budget > 0 && c.cost > s.budget || !slices.Contains(character.Slots(c.item.Class), s.slot) || c.offer != nil && (s.source == nil || s.source.IsOwn(*c.offer) || c.offer.Stuck || s.source.OwnListing != nil && c.offer.Seller != "" && strings.EqualFold(s.source.OwnListing.Seller, c.offer.Seller)) {
			s.skipped++
			continue
		}
		raw := swapText(c)
		if strings.TrimSpace(raw) == "" {
			s.skipped++
			continue
		}
		if tested >= 6 {
			s.limited++
			continue
		}
		tested++
		perf, err := calc(ctx, build, s.slot, raw)
		if err != nil {
			s.failed++
			continue
		}
		if perf.Partial {
			s.partial++
			continue
		}
		s.results = append(s.results, shopResult{name: c.name, cost: c.cost, trade: c.offer != nil, perf: perf})
	}
	return ctx.Err()
}
func (vm *viewModel) checkBuildOffers() {
	h := vm.characterView()
	slot, build := h.slot(vm.item), h.imported
	budget, err := readAmount(vm.desk.deals.budget)
	if err != nil || build == "" || slot == "" || !character.EngineAvailable() {
		vm.desk.problem = "Import a build, check the PoB2 installation and enter a nonnegative budget."
		vm.redraw()
		return
	}
	entries := vm.upgradeCandidates()
	s := &shopReport{source: vm.candidateSource(), slot: slot, budget: budget}
	h.shopping = nil
	vm.runJob("Calculating one swap per offer in PoB2…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		defer cancel()
		err := s.check(ctx, build, entries, character.CalculateSwap)
		return func() {
			if h.imported == build {
				h.shopping = s
			}
		}, err
	})
}

func (vm *viewModel) shoppingRows() []formRow {
	h, d := vm.characterView(), &vm.desk.deals
	rows := []formRow{heading("Build gains per divine")}
	jump := button("Open Character", func() { vm.changePage("Character") })
	if h.imported == "" {
		return append(rows, hint("Import your PoB2 build in Character. Saved equipment alone does not include skills or passive effects."), buttons(jump))
	}
	slot := h.slot(vm.item)
	if slot == "" {
		return append(rows, hint("Check an item for a supported equipment slot."))
	}
	if !character.EngineAvailable() {
		return append(rows, warning("The local PoB2 engine is unavailable. See the Character setup in docs/overlay.md."), buttons(jump))
	}
	rows = append(rows, hint("Each swap starts with the imported build in "+slot+". Up to six affordable offers, cheapest first. Manual gear edits and the minimum resale gap do not apply."), primary("Calculate swaps in PoB2", vm.checkBuildOffers))
	if len(character.Slots(vm.item.Class)) > 1 {
		rows = append(rows, buttons(button("Change slot in Character", jump.action)))
	}
	s := h.shopping
	if s == nil {
		return append(rows, hint("Add a priced item on the left or use offers from this check. Trade copies need complete modifier data. Check item requirements in PoB2."))
	}
	if b, err := readAmount(d.budget); err != nil || s.slot != slot || s.budget != b || s.source != vm.candidateSource() {
		return append(rows, warning("The slot, offers or budget changed. Calculate again."))
	}
	rows = append(rows, fact("Calculated swaps", count(len(s.results))))
	if s.skipped > 0 || s.failed > 0 || s.partial > 0 || s.limited > 0 {
		rows = append(rows, hint(fmt.Sprintf("Excluded %d unavailable or over budget, %d failed, %d partial and %d over the six-item limit.", s.skipped, s.failed, s.partial, s.limited)))
	}
	if len(s.results) == 0 {
		return append(rows, hint("Try a complete advanced copy with a positive asking price."))
	}
	choices := []string{"Effective hit pool", "Energy shield", "Life", "Full DPS", "Combined DPS", "Skill DPS"}
	for _, x := range s.results {
		for _, c := range x.perf.Changes {
			if c.After > c.Before && !slices.Contains(choices, c.Label) {
				choices = append(choices, c.Label)
			}
		}
	}
	choices = slices.DeleteFunc(choices, func(m string) bool { return len(s.rank(m)) == 0 })
	if len(choices) == 0 {
		return append(rows, hint("None of the calculated swaps improved a supported metric. Check your active skills and build settings."))
	}
	if !slices.Contains(choices, d.metric) {
		d.metric = choices[0]
	}
	rows = append(rows, hint("Choose an improved stat to rank by."))
	for group := range slices.Chunk(choices, 3) {
		var opts []formButton
		for _, m := range group {
			opts = append(opts, formButton{m, func() { d.metric = m; vm.redraw() }, m == d.metric})
		}
		rows = append(rows, buttons(opts...))
	}
	rows = append(rows, vm.limitRows(s.results)...)
	rows = append(rows, buttons(formButton{"Gain per divine", func() { d.absolute = false; vm.redraw() }, !d.absolute}, formButton{"Largest increase", func() { d.absolute = true; vm.redraw() }, d.absolute}))
	ranks := s.rank(d.metric)
	label := "Ranked by " + strings.ToLower(d.metric) + " gained per divine"
	if d.absolute {
		slices.SortStableFunc(ranks, func(a, b shopRank) int {
			return cmp.Compare(b.change.After-b.change.Before, a.change.After-a.change.Before)
		})
		label = "Ranked by total " + strings.ToLower(d.metric) + " gained"
	}
	var hidden []string
	ranks = slices.DeleteFunc(ranks, func(k shopRank) bool {
		x := s.results[k.index]
		if issues := h.limits.problems(x.perf); len(issues) > 0 {
			hidden = append(hidden, x.name+" · "+strings.Join(issues, " · "))
			return true
		}
		return false
	})
	if len(hidden) > 0 {
		rows = append(rows, warning(plural(len(hidden), "offer", "offers")+" outside your limits"))
		for _, why := range hidden {
			rows = append(rows, hint(why))
		}
	}
	if len(ranks) == 0 {
		return append(rows, hint("No improvements meet these limits."))
	}
	rows = append(rows, heading(label))
	for n, k := range ranks {
		x := &s.results[k.index]
		label := fmt.Sprintf("%d. %s", n+1, x.name)
		if x.trade {
			label += " · reconstructed offer"
		}
		if n == 0 {
			rows = append(rows, callout(label))
		} else {
			rows = append(rows, heading(label))
		}
		rows = append(rows, fact("Price", sessionAmount(x.cost)), fact(d.metric, formatNum(k.change.Before)+" → "+formatNum(k.change.After)), fact("Gain per divine", fmt.Sprintf("%+.4g", k.gain)))
		var losses []string
		for _, c := range x.perf.Changes {
			if c.After < c.Before {
				losses = append(losses, fmt.Sprintf("%s %+.3g", c.Label, c.After-c.Before))
			}
		}
		if len(losses) > 0 {
			rows = append(rows, warning("Trade-offs · "+strings.Join(losses, " · ")))
		}
		label = "Show all changes"
		if x.expanded {
			label = "Hide changes"
		}
		rows = append(rows, buttons(button(label, func() { x.expanded = !x.expanded; vm.redraw() })))
		if x.expanded {
			rows = append(rows, performanceRows(&characterView{result: &x.perf, comparison: x.name, comparedSlot: slot})...)
		}
	}
	return append(rows, hint("Reconstructed offers use listing modifier text. Verify exact rolls and requirements in PoB2 before buying."))
}
