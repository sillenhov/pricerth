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
	Cost, Proceeds, Profit, ROI float64
	InputVolume, OutputVolume   int64
	Rings                       *RingPrices // set for The Taming instead of currency exchange orders
}

type MarketReview struct {
	End        time.Time // exclusive UTC boundary of the last completed hour
	Checked    int
	Leads      []MarketLead
	Problem    string
	RecipeNote string
}

const (
	currencyPath = "Metadata/Items/Currency/"
	gemPath      = "Metadata/Items/Gems/"
	runePath     = "Metadata/Items/SoulCores/"
	exaltedID    = currencyPath + "CurrencyAddModToRare"
	chaosID      = currencyPath + "CurrencyRerollRare"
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
	if cap := f.purchaseCap(); cap > 0 && v.Cost > cap+1e-9 {
		return false
	}
	if lo, hi, limited := (Probe{Band: band}).band(f); limited && (v.Cost+1e-9 < lo || v.Cost > hi+1e-9) {
		return false
	}
	return v.Profit+1e-9 >= f.MinProfit && v.ROI+1e-9 >= f.MinROI
}

func reviewExchange(hours []exchangeHour, end time.Time, rates price.Rates, f Filters, band int) MarketReview {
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
		out.Checked++
		var best MarketLead
		for _, qty := range route.lots {
			v, ok := route.evaluate(hours, qty, rates)
			if !ok || !v.fits(f, band) {
				continue
			}
			if v.Profit > best.Profit {
				best = v
			}
		}
		if best.Profit > 0 {
			out.Leads = append(out.Leads, best)
		}
	}
	return out
}
