package profit

import (
	"slices"
	"strings"

	"pricerth/internal/gamedata"
)

// Category scopes an automatic scan. An empty category includes every
// source. Other than the special groups below, values are trade classes.
type Category string

const (
	Uniques  Category = "Uniques"
	Recipes  Category = "Unique recipes"
	Exchange Category = "Exchange only"
)

func (c Category) Valid() bool {
	return c == "" || c == Uniques || c == Recipes || c == Exchange || gamedata.ClassCategory(string(c)) != ""
}

func (c Category) Label() string {
	switch c {
	case "":
		return "All categories"
	case "Stackable Currency":
		return "Currency"
	case "Augment":
		return "Socketables"
	case "Tablet":
		return "Tablets"
	case "Omen":
		return "Omens"
	}
	return string(c)
}

func (c Category) includes(class string) bool {
	return c == "" || (Criteria{Class: string(c)}).IncludesClass(class)
}

func (c Category) recipe(class string) bool {
	return c == Uniques || c == Recipes || c.includes(class)
}

func (c Category) forge(group string) bool {
	return slices.ContainsFunc(forgeRecipes[:], func(r ForgeRecipe) bool {
		return c.recipe(r.Class) && (Criteria{Class: group}).IncludesClass(r.Class)
	})
}

// Narrow broad presets before spending any of the live search allowance.
// Preserve the player's more specific class, base and craft requirements.
func (c Category) narrow(s Strategy) (Strategy, bool) {
	f := &s.Filters
	switch c {
	case "":
		return s, true
	case Exchange, Recipes:
		return s, false
	case Uniques:
		if f.Rarity != "" && f.Rarity != "Unique" || Category("Gems").includes(f.Class) || Category("Stackable Currency").includes(f.Class) {
			return s, false
		}
		f.Rarity = "Unique"
		return s, true
	}
	if strings.HasPrefix(string(c), "Uncut ") && f.Class == "Gems" {
		if c == "Uncut Support Gems" && f.Totals["Gem level"] > 5 {
			return s, false
		}
		if f.Base != "" && !strings.HasPrefix(f.Base, strings.TrimSuffix(string(c), "s")) {
			return s, false
		}
	}
	if c.includes(f.Class) {
		return s, true
	}
	if !f.IncludesClass(string(c)) {
		return s, false
	}
	// The generic two-mod magic, five-mod rare and unique presets
	// are equipment searches. Other groups have their own resale rules.
	if f.Class == AllTypes && f.Rarity != "" {
		switch strings.Split(gamedata.ClassCategory(string(c)), ".")[0] {
		case "weapon", "armour", "accessory":
		case "jewel", "flask":
			if f.ModCount > 4 {
				return s, false
			}
		default:
			return s, false
		}
	}
	f.Class = string(c)
	return s, true
}

func (c Category) exchangeItem(id string) bool {
	if c == "" || c == Exchange {
		return true
	}
	class := "Stackable Currency"
	switch {
	case strings.HasPrefix(id, gemPath+"SupportGem"):
		class = "Support Gems"
	case strings.HasPrefix(id, gemPath+"SkillGemUncut"):
		class = "Uncut Skill Gems"
	case strings.HasPrefix(id, runePath+"Rune"):
		class = "Runes"
	case strings.HasPrefix(id, runePath+"Talisman"):
		class = "Idols"
	case strings.HasPrefix(id, currencyPath+"Omen"):
		class = "Omen"
	}
	return c.includes(class)
}

func (c Category) needsExchange() bool {
	return c.forge(AllTypes) || slices.ContainsFunc(exchangeRoutes, func(r exchangeRoute) bool { return c.exchangeItem(r.input.id) })
}
