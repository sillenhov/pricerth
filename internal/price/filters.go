package price

import (
	"fmt"
	"math"
	"strings"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// FilterRow describes one searchable stat on the checked item. Local mods
// already valued through defence or DPS totals can still be required.
type FilterRow struct {
	ID, Label string
	LockOnly  bool
	value     float64
	base      string
	property  bool
}

// FilterChoice is an override for a single check. Weight is a multiplier
// relative to the usual valuation. Required keeps the full roll on all searches.
type FilterChoice struct {
	ID       string
	Weight   float64
	Required bool
}

func filterModID(m ItemMod) string { return trade.FilterStatID(m.Domain, m.StatID) }

// Use the same normalised properties and merged affixes as the comparison.
// A total and the particular local affix producing it can be locked separately.
func filtersFor(item *parser.Item, mine *ItemSummary) []FilterRow {
	if mine == nil || item.Unidentified || (item.Rarity != parser.RarityRare && item.Rarity != parser.RarityMagic) {
		return nil
	}
	var rows []FilterRow
	armour, weapon := itemKind(mine, item.Class)
	addProperty := func(name string) {
		v := propOf(mine, name)
		if v <= 0 {
			return
		}
		if name == PropTotalDPS {
			v = math.Floor(v*10+1e-8) / 10
		}
		label := fmt.Sprintf("%s · %g", name, v)
		if !mine.Corrupted && mine.Quality != 20 {
			label += " at 20% quality"
		}
		rows = append(rows, FilterRow{ID: name, Label: label, value: v, property: true})
	}
	if armour {
		for _, name := range defenceProps {
			addProperty(name)
		}
	}
	if weapon {
		addProperty(PropTotalDPS)
	}
	mods := mergeModsBy(mine.Mods, func(m ItemMod) (string, bool) {
		id := filterModID(m)
		return id, id != ""
	})
	var locks []FilterRow
	for _, m := range mods {
		row := FilterRow{ID: filterModID(*m), Label: m.Text, value: m.Value, LockOnly: m.InProps || m.Role == modvalue.Trash}
		if len(textNumberRe.FindAllString(m.Text, 3)) == 2 && m.Value != 0 {
			row.Label += fmt.Sprintf(" · %g average", math.Abs(m.Value))
		}
		if row.LockOnly {
			locks = append(locks, row)
		} else {
			rows = append(rows, row)
		}
	}
	base := strings.TrimPrefix(item.BaseType, "Superior ")
	if item.Rarity == parser.RarityMagic {
		base = item.MagicBaseType()
	}
	if base != "" && !trade.IsTablet(item.Class) && len(rows)+len(locks) > 0 {
		locks = append(locks, FilterRow{ID: "base", Label: "Base · " + base, LockOnly: true, base: base})
	}
	rows = append(rows, locks...)
	for _, total := range stats.Pseudo(item) {
		label := strings.Replace(total.Text, "#", fmt.Sprintf("%g", total.Value), 1)
		rows = append(rows, FilterRow{ID: total.ID, Label: label, value: total.Value})
	}
	return rows
}

// Resolve IDs against this item before constructing any queries. Neither
// raw trade IDs nor numeric thresholds come from an overlay callback.
func (r *runner) tune(rows []FilterRow) (trade.SearchTuning, string) {
	var tuning trade.SearchTuning
	if len(r.opts.Filters) == 0 {
		return tuning, ""
	}
	available := make(map[string]FilterRow, len(rows))
	for _, row := range rows {
		available[row.ID] = row
	}
	tuning.Stats = make(map[string]trade.StatPreference)
	tuning.EquipmentMin = make(map[string]float64)
	for _, c := range r.opts.Filters {
		row, ok := available[c.ID]
		if !ok {
			return tuning, "This filter is unavailable for the checked item."
		}
		delete(available, c.ID)
		if c.Weight == 0 {
			c.Weight = 1
		}
		if c.Weight < 0.5 || c.Weight > 3 || math.IsNaN(c.Weight) || row.LockOnly && c.Weight != 1 {
			return tuning, "Choose a supported weight for each stat."
		}
		if !c.Required && c.Weight == 1 {
			continue
		}
		if c.Weight != 1 {
			if r.mine.weights == nil {
				r.mine.weights = make(map[string]float64)
			}
			r.mine.weights[c.ID] = c.Weight
		}
		if c.Required {
			r.required = append(r.required, row)
		}
		switch {
		case row.base != "":
			tuning.KeepBase = true
		case row.property:
			if c.Required {
				tuning.EquipmentMin[c.ID] = row.value
			}
		default:
			tuning.Stats[c.ID] = trade.StatPreference{Weight: c.Weight, Required: c.Required}
		}
	}
	return tuning, ""
}

// Check the fetched item too, before counting or pooling any asks. Missing
// details cannot prove a lock, even on an otherwise useful cached result.
func (r *runner) accepts(item *ItemSummary) bool {
	for _, row := range r.required {
		if !row.accepts(item) {
			return false
		}
	}
	return true
}

func (row FilterRow) accepts(item *ItemSummary) bool {
	if item == nil {
		return false
	}
	switch {
	case row.base != "":
		if item.BaseType != row.base {
			return false
		}
	case strings.HasPrefix(row.ID, pseudo):
		return Totals(item, true)[row.ID]+1e-8 >= row.value
	case row.property:
		if propOf(item, row.ID)+1e-8 < row.value {
			return false
		}
	default:
		var total float64
		found := false
		for _, m := range item.Mods {
			if filterModID(m) == row.ID {
				found = true
				total += m.Value
			}
		}
		if !found || row.value > 0 && total+1e-8 < row.value || row.value < 0 && total-1e-8 > row.value {
			return false
		}
	}
	return true
}

func (s *ItemSummary) weight(id string) float64 {
	if w := s.weights[id]; w > 0 {
		return w
	}
	return 1
}
