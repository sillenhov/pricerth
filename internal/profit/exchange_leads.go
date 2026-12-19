package profit

import (
	"math"
	"time"

	"pricerth/internal/price"
)

// MarketLead is a deal to check manually, never a listing or a
// probability of filling. Money fields use the same divine basis as Quote.
type MarketLead struct {
	Buy, Sell                   string
	Inputs, Outputs             int
	PayExalted, ReceiveChaos    int
	ReceiveExalted              int // three orders, settled in exalts
	MiddleVolume                int64
	Cost, Proceeds, Profit, ROI float64
	InputVolume, OutputVolume   int64
	Rings                       *RingPrices // set for The Taming instead of currency exchange orders
	Forge                       *ForgePrices
	CheckedAsks                 bool // each recipe part checked against three or more independent sellers
}

type MarketReview struct {
	End        time.Time // exclusive UTC boundary of the last completed hour
	Checked    int
	Leads      []MarketLead
	Problem    string
	RecipeNote string
	ForgeNote  string
	forges     [len(forgeRecipes)]forgeQuote
}

const (
	currencyPath = "Metadata/Items/Currency/"
	gemPath      = "Metadata/Items/Gems/"
	runePath     = "Metadata/Items/SoulCores/"
	exaltedID    = currencyPath + "CurrencyAddModToRare"
	chaosID      = currencyPath + "CurrencyRerollRare"
	jewellerID   = currencyPath + "CurrencyAddSkillGemSocket4"
)

type exchangeItem struct{ id, name string }

type exchangeRoute struct {
	input, output exchangeItem
	perOutput     int
	lots          []int // output quantities, largest first
}

// Only the identity, recipe and tested lot sizes are fixed. The same
// trades can have very different prices when settled in exalts or chaos.
var exchangeRoutes = func() []exchangeRoute {
	resell := func(id, name string, lots ...int) exchangeRoute {
		item := exchangeItem{id, name}
		return exchangeRoute{item, item, 1, lots}
	}
	return []exchangeRoute{
		{exchangeItem{currencyPath + "CurrencyLesserEssenceLife", "Lesser Essence of the Body"},
			exchangeItem{currencyPath + "CurrencyEssenceLife", "Essence of the Body"}, 3, []int{3, 2}},
		resell(currencyPath+"CurrencyGreaterEssenceCaster", "Greater Essence of Sorcery", 4),
		resell(currencyPath+"CurrencyVerisiumMetalUnique3", "Uhtred's Crest of the Chalice", 5),
		resell(currencyPath+"OmenOnAbyssGuarenteeLichTypeMod1", "Omen of the Sovereign", 10),
		resell(currencyPath+"OmenOnLowLifeRecoverCharges", "Omen of Refreshment", 11),
		resell(gemPath+"SupportGemBhatairsVengeance", "Bhatair's Vengeance", 1),
		resell(gemPath+"SupportGemVilentasPropulsion", "Vilenta's Propulsion", 2),
		resell(gemPath+"SkillGemUncut18", "Uncut Skill Gem (Level 18)", 20, 15, 12, 6),
		resell(gemPath+"SkillGemUncut14", "Uncut Skill Gem (Level 14)", 4),
		resell(runePath+"RuneWardSpecial1", "Warding Rune of Reinforcement", 3),
		resell(runePath+"RuneOfTheAncients9", "Ancient Rune of Witchcraft", 1),
		resell(runePath+"TalismanBear", "Bear Idol", 5),
	}
}()

type jewellerRoute struct {
	orbs   int
	output exchangeItem
}

var jewellerRoutes = [...]jewellerRoute{
	{2, exchangeItem{currencyPath + "CurrencyArmourQuality", "Armourer's Scrap"}},
	{3, exchangeItem{currencyPath + "CurrencyUpgradeMagicToRare", "Regal Orb"}},
}

// Each order is for whole units. Lock the weakest middle conversion
// before pricing the final order, even when the low hours differ.
func (r jewellerRoute) evaluate(hours []exchangeHour, rates price.Rates) (MarketLead, bool) {
	lead := MarketLead{Buy: "Greater Jeweller's Orb", Sell: r.output.name, Inputs: r.orbs}
	var buy float64
	units, sell := math.Inf(1), math.Inf(1)
	for _, h := range hours {
		first, mid := h[jewellerID].exalted, h[r.output.id].jewellers
		if first.items < int64(3*r.orbs) || mid.paid < int64(3*r.orbs) {
			return MarketLead{}, false
		}
		buy = max(buy, first.quote(r.orbs))
		units = min(units, exchangeVolume{mid.paid, mid.items}.quote(r.orbs))
		lead.InputVolume += first.items
		lead.MiddleVolume += mid.paid
	}
	lead.PayExalted = int(math.Ceil(buy))
	lead.Outputs = int(math.Floor(units))
	if lead.Outputs <= 0 || lead.PayExalted <= 0 {
		return MarketLead{}, false
	}
	var minPaid int64
	for i, h := range hours {
		first, out := h[jewellerID].exalted, h[r.output.id]
		if first.paid < 3*int64(lead.PayExalted) || out.jewellers.items < 3*int64(lead.Outputs) || out.exalted.items < 3*int64(lead.Outputs) {
			return MarketLead{}, false
		}
		if i == 0 || out.exalted.paid < minPaid {
			minPaid = out.exalted.paid
		}
		sell = min(sell, out.exalted.quote(lead.Outputs))
		lead.OutputVolume += out.exalted.items
	}
	lead.ReceiveExalted = int(math.Floor(sell))
	if lead.ReceiveExalted <= 0 || minPaid < 3*int64(lead.ReceiveExalted) {
		return MarketLead{}, false
	}
	lead.Cost = float64(lead.PayExalted) / rates.ExaltedPerDivine
	lead.Proceeds = float64(lead.ReceiveExalted) * .9 / rates.ExaltedPerDivine
	lead.Profit = lead.Proceeds - lead.Cost
	lead.ROI = lead.Profit / lead.Cost
	return lead, lead.ROI+1e-9 >= 1
}

// Evaluate the most expensive hourly input average and cheapest hourly
// output average. Round against the player on both legs. Units are not
// order counts. Require room for three such lots on both sides every hour.
func (r exchangeRoute) evaluate(hours []exchangeHour, qty int, rates price.Rates) (MarketLead, bool) {
	lead := MarketLead{Buy: r.input.name, Sell: r.output.name, Inputs: qty * r.perOutput, Outputs: qty}
	exPerChaos := rates.ExaltedPerDivine / rates.ChaosPerDivine
	var pay, raw float64
	receive := math.Inf(1)
	for _, h := range hours {
		in, out := h[r.input.id].exalted, h[r.output.id].chaos
		fx := h[chaosID].exalted
		if in.items < int64(3*lead.Inputs) || out.items < int64(3*lead.Outputs) || fx.items <= 0 {
			return MarketLead{}, false
		}
		pay = max(pay, in.quote(lead.Inputs))
		receive = min(receive, out.quote(qty))
		exPerChaos = min(exPerChaos, fx.quote(1))
		if r.perOutput > 1 {
			if before := h[r.input.id].chaos; before.items >= int64(3*lead.Inputs) {
				raw = max(raw, before.quote(lead.Inputs))
			}
		}
		lead.InputVolume += in.items
		lead.OutputVolume += out.items
	}
	// A conversion must beat selling the same material unchanged when
	// that pair traded in sufficient size. Never rely on a fractional orb.
	if !valid(pay) || !valid(receive) || !valid(exPerChaos) || math.Floor(receive) <= raw {
		return MarketLead{}, false
	}
	lead.PayExalted = int(math.Ceil(pay))
	lead.ReceiveChaos = int(math.Floor(receive))
	lead.Cost = float64(lead.PayExalted) / rates.ExaltedPerDivine
	// Allow another 10% for currency movement. Gold has no exchange rate.
	lead.Proceeds = float64(lead.ReceiveChaos) * exPerChaos * .9 / rates.ExaltedPerDivine
	lead.Profit = lead.Proceeds - lead.Cost
	lead.ROI = lead.Profit / lead.Cost
	return lead, valid(lead.Cost) && valid(lead.Profit) && valid(lead.ROI)
}

func (v MarketLead) fits(f Filters, band int) bool {
	if f.HighOnly || f.MinChance > 0 || !valid(v.Cost) || !valid(v.Profit) || !valid(v.ROI) {
		return false
	}
	if f.Budget > 0 && v.Cost > f.Budget+1e-9 {
		return false
	}
	buy := v.Cost
	if v.Forge != nil {
		buy = v.Forge.Start
		if f.MaxCraft > 0 && v.Cost-buy > f.MaxCraft+1e-9 {
			return false
		}
	}
	if f.MaxBuy > 0 && buy > f.MaxBuy+1e-9 {
		return false
	}
	if lo, hi, limited := (Probe{Band: band}).band(f); limited && (buy+1e-9 < lo || buy > hi+1e-9) {
		return false
	}
	return v.Profit+1e-9 >= f.MinProfit && v.ROI+1e-9 >= f.MinROI
}

type exchangeLimits struct {
	filters Filters
	band    int
	fitLots bool
}

// A smaller whole order can earn more when both sizes round down to the
// same sale price. Fit the lot to the budget without assuming that more
// than the largest supported order is available.
func (l exchangeLimits) bestLot(lots []int, quote func(int) (MarketLead, bool)) MarketLead {
	var best MarketLead
	consider := func(n int) {
		v, ok := quote(n)
		if !ok || !v.fits(l.filters, l.band) {
			return
		}
		if v.Profit > best.Profit || v.Profit == best.Profit && v.Cost < best.Cost {
			best = v
		}
	}
	if l.fitLots {
		for n := 1; n <= lots[0]; n++ {
			consider(n)
		}
	} else {
		for _, n := range lots {
			consider(n)
		}
	}
	return best
}

func reviewExchange(hours []exchangeHour, end time.Time, rates price.Rates, limits exchangeLimits) MarketReview {
	out := MarketReview{End: end}
	if !valid(rates.ExaltedPerDivine) || !valid(rates.ChaosPerDivine) || len(hours) != exchangeHours {
		out.Problem = "Exchange leads need six complete hours and current currency rates."
		return out
	}
	for _, h := range hours {
		if h[chaosID].exalted.items <= 0 {
			out.Problem = "Missing league exchange volume for one or more hours."
			return out
		}
	}
	for _, route := range exchangeRoutes {
		if !limits.filters.Category.exchangeItem(route.input.id) {
			continue
		}
		out.Checked++
		best := limits.bestLot(route.lots, func(qty int) (MarketLead, bool) {
			return route.evaluate(hours, qty, rates)
		})
		if best.Profit > 0 {
			out.Leads = append(out.Leads, best)
		}
	}
	for _, route := range jewellerRoutes {
		if !limits.filters.Category.exchangeItem(jewellerID) {
			continue
		}
		out.Checked++
		best := limits.bestLot([]int{route.orbs}, func(qty int) (MarketLead, bool) {
			r := route
			r.orbs = qty
			return r.evaluate(hours, rates)
		})
		if best.Profit > 0 {
			out.Leads = append(out.Leads, best)
		}
	}
	for i, r := range forgeRecipes {
		out.forges[i].ore = lotCost(hours, verisiumID, r.Verisium)
		out.forges[i].crest = lotCost(hours, medvedID, 1)
	}
	return out
}
