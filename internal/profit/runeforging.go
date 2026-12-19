package profit

import (
	"fmt"
	"math"
	"slices"

	"pricerth/internal/price"
	"pricerth/internal/sources"
)

const (
	verisiumID = currencyPath + "CurrencyVerisiumMetal1"
	medvedID   = currencyPath + "CurrencyVerisiumMetalUnique1"
)

// Each first-stage recipe has one destination and costs one Medved's
// Crest of the Circle in addition to the stated amount of Verisium.
type ForgeRecipe struct {
	Name, Class, Base, Upgrade string
	Verisium                   int
}

var forgeRecipes = [...]ForgeRecipe{
	{"Splinterheart", "Bows", "Recurve Bow", "Runeforged Recurve Bow", 205},
	{"Enfolding Dawn", "Body Armours", "Pilgrim Vestments", "Runemastered Pilgrim Vestments", 230},
	{"Rampart Raptor", "Crossbows", "Tense Crossbow", "Runeforged Tense Crossbow", 285},
	{"Lochtonial Caress", "Gloves", "Tempered Mitts", "Runemastered Tempered Mitts", 150},
}

func (r ForgeRecipe) item(finished bool) Criteria {
	c := Criteria{Class: r.Class, Name: r.Name, Base: r.Base, Rarity: "Unique"}
	if finished {
		c.Base = r.Upgrade
	}
	return c
}

func (r ForgeRecipe) URL(finished bool, league string) string {
	return recipeURL(r.item(finished), league)
}

// ForgePrices records the three purchase limits in divine orbs.
type ForgePrices struct {
	ForgeRecipe
	Start, Ore, Crest float64
	Evidence          *ForgeEvidence `json:",omitempty"`
	index             float64        // fresh price for this exact upgrade before sampling live offers
}

type forgeQuote struct {
	ore, crest int // whole exalts
	start, end float64
}

// Budget for separate purchases of the whole supply of each material.
func lotCost(hours []exchangeHour, id string, n int) int {
	var cost float64
	for _, h := range hours {
		v := h[id].exalted
		if v.items < int64(3*n) || v.paid <= 0 {
			return 0
		}
		cost = max(cost, v.quote(n))
	}
	return int(math.Ceil(cost))
}

// Stress-test a half-price sale rounded down to whole exalts.
func forgeProceeds(limit, ex float64) float64 {
	return math.Floor(limit*ex*.5+1e-9) / ex
}

func (m *MarketReview) indexForges(overview *sources.NinjaItemOverview, response *sources.Response) {
	for i, r := range forgeRecipes {
		q := &m.forges[i]
		start := indexedUnique(overview, response, r.item(false), 100)
		end := indexedUnique(overview, response, r.item(true), 40)
		if start > 0 && end > 0 {
			q.start, q.end = start, end
		}
	}
}

// A cheap competing listing can invalidate a high index immediately.
// Never increase a resale estimate using a sample of costly rolls.
func (m *MarketReview) addForges(offers recipeOffers, rates price.Rates, f Filters, band int) {
	ex := rates.ExaltedPerDivine
	if !valid(ex) || f.MinChance > 0 || f.HighOnly || m.Problem != "" {
		return
	}
	checked, total := 0, 0
	for i, r := range forgeRecipes {
		if !f.Category.recipe(r.Class) {
			continue
		}
		total++
		q := m.forges[i]
		if q.ore <= 0 || q.crest <= 0 || !valid(q.start) || !valid(q.end) {
			continue
		}
		checked++
		index := q.end
		if asks := offers.asks(r.item(false)); len(asks) >= minRecipeSellers {
			q.start = max(q.start, asks[minRecipeSellers-1])
		}
		if asks := offers.asks(r.item(true)); len(asks) > 0 {
			q.end = min(q.end, asks[0])
		}
		// Avoid adding a whole exalt when a price converted to divines
		// and back lands a few floating-point units above an integer.
		buy := max(1, math.Ceil(q.start*ex-1e-9))
		p := &ForgePrices{ForgeRecipe: r, index: index, Start: buy / ex, Ore: float64(q.ore) / ex, Crest: float64(q.crest) / ex}
		// The index mixes rolls and socket investments. Stress-test a
		// half-price sale rounded down and require at least double cost.
		v := MarketLead{Buy: r.Name, Sell: r.Upgrade, Forge: p, Cost: p.Start + p.Ore + p.Crest, Proceeds: forgeProceeds(q.end, ex)}
		v.Profit = v.Proceeds - v.Cost
		v.ROI = v.Profit / v.Cost
		if v.ROI+1e-9 >= 1 && v.fits(f, band) {
			m.Leads = append(m.Leads, v)
		}
	}
	m.ForgeNote = fmt.Sprintf("Runeforging · %d of %d priced · requires fresh item and material prices", checked, total)
}

func (m *MarketReview) hasForgeMaterials() bool {
	return slices.ContainsFunc(m.forges[:], func(q forgeQuote) bool { return q.ore > 0 && q.crest > 0 })
}
