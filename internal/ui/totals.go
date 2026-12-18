package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

type totalLine struct {
	id, tint string
	cells    [4]string
}

func totalLines(a, b *price.ItemSummary, normalized bool, left, right string) []totalLine {
	if a == nil || b == nil {
		return nil
	}
	x, y := price.Totals(a, normalized), price.Totals(b, normalized)
	rows := []totalLine{{cells: [4]string{"Stat", left, right, "Change"}}}
	for _, k := range price.TotalStats {
		av, ak := x[k.ID]
		bv, bk := y[k.ID]
		countSlot := strings.HasPrefix(k.ID, "Open ") || k.ID == "Sockets" || k.ID == "Empty sockets"
		if av == 0 && bv == 0 && !(countSlot && k.ID != "Empty sockets" && (ak || bk)) {
			continue
		}
		if k.ID == "pseudo.pseudo_total_life" && x["Life"] == av && y["Life"] == bv || k.ID == "pseudo.pseudo_total_mana" && x["Mana"] == av && y["Mana"] == bv {
			continue
		}
		fmtVal := func(v float64) string {
			s := formatNum(math.Round(v*10) / 10)
			if k.Percent {
				s += "%"
			}
			return s
		}
		val := func(v float64, known bool, s *price.ItemSummary) string {
			if countSlot && !known {
				return "?"
			}
			if n := trade.ClassMaxSockets(s.Class); k.ID == "Sockets" && n > 0 {
				return fmt.Sprintf("%d/%d", int(v), n)
			}
			return fmtVal(v)
		}
		r := totalLine{id: k.ID, cells: [4]string{k.Label, val(av, ak, a), val(bv, bk, b), "–"}}
		d := math.Round((bv-av)*10) / 10
		if countSlot && (!ak || !bk) {
			r.cells[3] = "?"
		} else if d != 0 {
			r.tint = tipLower
			r.cells[3] = fmtVal(d)
			if d > 0 {
				r.cells[3] = "+" + r.cells[3]
				r.tint = tipHigher
			}
		}
		if k.ID == "Empty sockets" {
			r.tint = "" // Filling a socket is not a stat loss.
		}
		rows = append(rows, r)
	}
	if len(rows) == 1 {
		return nil
	}
	return rows
}

func summaryTile(s *price.ItemSummary, caption string) formRow {
	title := s.BaseType
	if s.Name != "" {
		title = s.Name + " · " + s.BaseType
	}
	return formRow{tiles: []benchTile{{gear: true, small: true, icon: strings.TrimPrefix(s.BaseType, "Superior "), title: title, caption: caption, rarity: strings.ToLower(s.Rarity), tip: title}}}
}

type inspection struct {
	listing                                *price.Listing
	normalized, mods, why, potential, tune bool
}

func (vm *viewModel) inspectListing(e price.Listing) {
	if e.Item == nil {
		return
	}
	vm.desk.inspect = inspection{listing: &e}
	if !vm.desk.open {
		vm.desk.page = "Listings"
		vm.toggleWorkspace()
		return
	}
	vm.redraw()
}

func (vm *viewModel) totalsRows(a, b *price.ItemSummary, norm *bool, left, right string) []formRow {
	var rows []formRow
	if a.CanNormalize() || b.CanNormalize() {
		rows = append(rows, buttons(formButton{"As shown", func() { *norm = false; vm.redraw() }, !*norm}, formButton{"At 20% quality", func() { *norm = true; vm.redraw() }, *norm}))
		if *norm {
			rows = append(rows, hint("Comparable defences and DPS at normal quality cap. Quality and fixed items stay as shown."))
		}
	}
	if lines := totalLines(a, b, *norm, left, right); len(lines) > 0 {
		rows = append(rows, formRow{table: lines})
	}
	return rows
}

func (vm *viewModel) inspectRows() ([]formRow, []formRow) {
	s := &vm.desk.inspect
	e := *s.listing
	mine := vm.mine()
	v := tooltipFor(vm.cmp, e, mine, vm.Unit, vm.rates(), time.Now())
	l := []formRow{buttons(button("‹  All listings", func() { *s = inspection{}; vm.redraw() }))}
	if mine != nil {
		caption := "Your item"
		if p, _, _, _, ok := vm.headline(); ok {
			caption += " · " + p.String() + " estimate"
		}
		l = append(l, summaryTile(mine, caption))
		l = append(l, vm.totalsRows(mine, e.Item, &s.normalized, "Yours", "Theirs")...)
	}
	r := []formRow{heading("Listed item"), summaryTile(e.Item, v.Price+" asking · "+v.Match), hint(v.Info)}
	if v.Reason != "" {
		r = append(r, warning(v.Reason))
	}
	fold := func(label string, on *bool) bool {
		prefix := "+  "
		if *on {
			prefix = "−  "
		}
		r = append(r, buttons(formButton{prefix + label, func() { *on = !*on; vm.redraw() }, *on}))
		return *on
	}
	tunable := false
	for _, row := range totalLines(mine, e.Item, true, "", "") {
		if slices.ContainsFunc(vm.filters.rows, func(t price.FilterRow) bool { return t.ID == row.id }) {
			tunable = true
			break
		}
	}
	if tunable && fold("Require or weight totals", &s.tune) {
		f := &vm.filters
		r = append(r, hint("Uses your search values, including quality adjustment. Preview changes in Filters."))
		for _, row := range totalLines(mine, e.Item, true, "", "") {
			i := slices.IndexFunc(f.rows, func(t price.FilterRow) bool { return t.ID == row.id })
			if i < 0 {
				continue
			}
			label := "Require"
			if f.required(i) {
				label = "Required"
			}
			if f.rows[i].LockOnly {
				r = append(r, fact(f.rows[i].Label, "Match only"), buttons(formButton{label, func() { f.toggle(i); vm.redraw() }, f.required(i)}))
				continue
			}
			r = append(r, fact(f.rows[i].Label, f.weight(i)), buttons(formButton{label, func() { f.toggle(i); vm.redraw() }, f.required(i)}, button("− Weight", func() { f.adjust(i, -1); vm.redraw() }), button("+ Weight", func() { f.adjust(i, 1); vm.redraw() })))
		}
		r = append(r, primary("Review in Filters", func() { vm.goPanel("Filters") }))
	}
	if fold("Individual modifiers", &s.mods) {
		for _, item := range []*price.ItemSummary{mine, e.Item} {
			if item == nil {
				continue
			}
			label := "Yours"
			if item == e.Item {
				label = "Theirs"
			}
			r = append(r, heading(label))
			for _, m := range item.Mods {
				r = append(r, fact(m.Text, m.Tier))
			}
		}
	}
	if fold("Pricing explanation", &s.why) {
		if v.Note != "" {
			r = append(r, hint(v.Note))
		}
		r = append(r, vm.askDifference(e), hint("Changes are the listed item's stats minus yours. Elemental resistance includes fire, cold and lightning. Life and mana totals include twice the matching attribute."))
		for _, d := range v.Rows {
			if d.Key {
				r = append(r, fact("Key · "+d.Label, d.Yours+" → "+d.Theirs))
			}
		}
	}
	if fold("Crafting potential", &s.potential) {
		for i, it := range []*price.ItemSummary{mine, e.Item} {
			if it == nil {
				continue
			}
			label := []string{"Yours", "Theirs"}[i]
			detail := "Affix space unverified"
			cap := price.Capacity(it)
			if cap.Blocked != "" {
				detail = cap.Blocked
			} else if cap.Known {
				detail = fmt.Sprintf("%d open prefixes · %d open suffixes", it.OpenPrefixes, it.OpenSuffixes)
			}
			r = append(r, fact(label, detail))
			if room := preparationSpace(cap); room != "" {
				r = append(r, hint(room))
			}
		}
		if vm.canCraft() {
			r = append(r, buttons(button("Check your craft value", func() { vm.changePage("Crafts") })))
		}
	}
	return l, r
}

func preparationSpace(c price.CraftCapacity) string {
	if c.Blocked != "" {
		return ""
	}
	var items []string
	if c.QualityRoom > 0 {
		items = append(items, fmt.Sprintf("Quality can rise by %d%%", c.QualityRoom))
	}
	if c.SocketRoom > 0 {
		items = append(items, "Room for "+plural(c.SocketRoom, "more socket", "more sockets"))
	}
	if c.EmptyKnown && c.EmptySockets > 0 {
		items = append(items, plural(c.EmptySockets, "empty socket", "empty sockets"))
	}
	return strings.Join(items, " · ")
}
