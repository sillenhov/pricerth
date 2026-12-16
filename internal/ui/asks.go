package ui

import (
	"slices"

	"pricerth/internal/price"
)

// defenceRows shows both ratings on mixed armour. The last column names
// the actual ask, before the price adjustment for differences in rolls.
func (vm *viewModel) defenceRows(compared []price.Listing) [][3]string {
	for _, l := range compared {
		if !l.Sets || l.Cmp == nil {
			continue
		}
		ask, ok := vm.listingMoney(l)
		if !ok {
			return nil
		}
		heading := "Defences"
		if l.Cmp.Note == price.QualityNote {
			heading = "At 20% quality"
		}
		rows := [][3]string{{heading, "Yours", ask.String() + " ask"}}
		for _, p := range l.Cmp.Props {
			name := p.Name
			switch name {
			case "Evasion Rating":
				name = "Evasion"
			case "Energy Shield":
				name = "Energy shield"
			case "Armour":
			default:
				continue
			}
			if p.Mine > 0 && p.Theirs > 0 {
				rows = append(rows, [3]string{name, fmtNum(p.Mine, sigQuoted), fmtNum(p.Theirs, sigQuoted)})
			}
		}
		if len(rows) >= 3 {
			return rows
		}
	}
	return nil
}

// askTable summarizes actual asking prices. A tablet's ask is per tablet,
// before the estimator adjusts for the number of remaining uses.
type askTable struct {
	Heading string
	Rows    []askRow
	// Use the very same groups and labels in the Listings panel.
	byUses map[int]string
}

type askRow struct {
	Label  string
	Count  int
	Prices string
}

// The input is sorted by the actual asking price in divine. Only the two
// endpoints are needed, including when a group spans several use counts.
type askRange struct {
	first, last      money
	n                int
	minUses, maxUses int
}

func (r *askRange) add(m money, uses int) {
	if r.n == 0 {
		r.first, r.minUses = m, uses
	}
	r.n++
	r.last = m
	r.minUses = min(r.minUses, uses)
	r.maxUses = max(r.maxUses, uses)
}

func (r askRange) prices() string {
	lo, hi := r.first, r.last
	if lo == hi {
		return lo.String()
	}
	if lo.Unit == hi.Unit && !lo.Per && !hi.Per {
		return lo.Num + "–" + hi.String()
	}
	// Preserve both units if the endpoints cross the minimum display amount.
	return lo.String() + " to " + hi.String()
}

func (r askRange) usesLabel() string {
	if r.minUses == r.maxUses {
		return plural(r.minUses, "use", "uses")
	}
	return count(r.minUses) + "–" + count(r.maxUses) + " uses"
}

func (t *askTable) add(label string, r askRange) {
	if r.n > 0 {
		t.Rows = append(t.Rows, askRow{label, r.n, r.prices()})
	}
}

func (vm *viewModel) askTable(compared []price.Listing) askTable {
	uses := 0
	if vm.res.Mine != nil {
		uses = vm.res.Mine.Uses
	}
	byStrength := make(map[string]askRange)
	var more, fewer askRange
	byUses := make(map[int]askRange)
	var counts []int
	for _, l := range compared {
		m, ok := vm.listingMoney(l)
		if !ok {
			continue
		}
		label := strengthGroup(l.Standing)
		group := byStrength[label]
		group.add(m, 0)
		byStrength[label] = group
		if uses == 0 {
			continue
		}
		if l.Item == nil || l.Item.Uses <= 0 {
			uses = 0 // missing counts: compare item strength for the whole table
			continue
		}
		n := l.Item.Uses
		r := byUses[n]
		if r.n == 0 {
			counts = append(counts, n)
		}
		r.add(m, n)
		byUses[n] = r
		if n > uses {
			more.add(m, n)
		} else if n < uses {
			fewer.add(m, n)
		}
	}
	var table askTable
	if len(byStrength) == 0 {
		return table
	}
	if uses > 0 && more.n+fewer.n > 0 {
		table.Heading = "Other tablets"
		table.byUses = make(map[int]string, len(counts))
		same := plural(uses, "use", "uses") + " (same as yours)"
		table.add(same, byUses[uses])
		table.byUses[uses] = same
		// Keep the checked tablet's use count separate. Group the rest
		// only when exact counts would take more than three rows.
		if len(counts) > 3 {
			hi, lo := more.usesLabel(), fewer.usesLabel()
			table.add(hi, more)
			table.add(lo, fewer)
			for _, n := range counts {
				if n > uses {
					table.byUses[n] = hi
				} else if n < uses {
					table.byUses[n] = lo
				}
			}
		} else {
			slices.Sort(counts)
			slices.Reverse(counts)
			for _, n := range counts {
				if n != uses {
					table.byUses[n] = byUses[n].usesLabel()
					table.add(table.byUses[n], byUses[n])
				}
			}
		}
		return table
	}
	table.Heading = "Compared with yours"
	for _, label := range strengthOrder {
		table.add(label, byStrength[label])
	}
	return table
}
