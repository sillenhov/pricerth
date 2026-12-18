package profit

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"pricerth/internal/gamedata"
	"pricerth/internal/htc"
	"pricerth/internal/trade"
)

type catalogue struct {
	names  map[string]Criteria
	bases  map[string]string
	sorted []string
}

var catalogueOf = sync.OnceValue(func() catalogue {
	c := catalogue{names: map[string]Criteria{}, bases: map[string]string{}}
	add := func(name string, v Criteria) {
		key := strings.ToLower(name)
		if _, ok := c.names[key]; ok || name == "" {
			return
		}
		c.names[key] = v
		c.sorted = append(c.sorted, name)
	}
	for _, class := range gamedata.TradeClasses() {
		add(class, Criteria{Class: class})
	}
	for _, b := range htc.Bases() {
		if gamedata.ClassCategory(b.Class) == "" {
			continue
		}
		c.bases[strings.ToLower(b.Name)] = b.Class
		add(b.Name, Criteria{Class: b.Class, Base: b.Name})
	}
	for _, item := range gamedata.MarketItems() {
		key := strings.ToLower(item.Base)
		class := c.bases[key]
		if class == "" {
			class = marketClass(item.Kind, key)
			c.bases[key] = class
		}
		v := Criteria{Class: class, Base: item.Base}
		add(item.Base, v)
		if item.Name != "" {
			v.Name = item.Name
			v.Rarity = "Unique"
			add(item.Name, v)
			add(item.Name+" "+item.Base, v)
		}
	}
	slices.Sort(c.sorted)
	return c
})

func isParent(class string) bool {
	return slices.Contains([]string{"Weapons", "Armour", "Accessories", "Gems", "Flasks", "Endgame", "Stackable Currency", "Augment"}, class)
}

func marketClass(kind, key string) string {
	switch kind {
	case "gem":
		return "Gems"
	case "currency":
		switch {
		case strings.HasPrefix(key, "omen of"):
			return "Omen"
		case strings.HasSuffix(key, " rune"):
			return "Runes"
		case strings.Contains(key, "soul core"):
			return "Soul Cores"
		case strings.Contains(key, "idol"):
			return "Idols"
		}
		return "Stackable Currency"
	case "jewel":
		return "Jewels"
	case "map":
		if strings.Contains(key, "waystone") {
			return "Waystones"
		}
		if strings.Contains(key, "tablet") {
			return "Tablet"
		}
		switch {
		case strings.Contains(key, "breachstone"):
			return "Breachstones"
		case strings.Contains(key, "logbook"):
			return "Expedition Logbooks"
		case strings.Contains(key, "barya"):
			return "Trial Coins"
		case strings.Contains(key, "ultimatum"):
			return "Ultimatums"
		case strings.Contains(key, "fragment"):
			return "Map Fragments"
		}
		return "Endgame"
	case "flask":
		if strings.HasSuffix(key, "charm") {
			return "Charms"
		}
		if strings.Contains(key, "life") {
			return "Life Flasks"
		}
		return "Mana Flasks"
	case "sanctum":
		return "Relics"
	case "accessory":
		if strings.HasSuffix(key, "ring") {
			return "Rings"
		}
		if strings.HasSuffix(key, "belt") {
			return "Belts"
		}
		return "Amulets"
	case "armour":
		return "Armour"
	case "weapon":
		if key == "trarthan cannon" || strings.HasSuffix(key, " crossbow") {
			return "Crossbows"
		}
		return "Weapons"
	case "wombgift":
		return "Wombgifts"
	}
	return "Other"
}

func ResolveItem(name string) (Criteria, bool) {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, AllTypes) {
		return Criteria{Class: AllTypes}, true
	}
	v, ok := catalogueOf().names[strings.ToLower(name)]
	return v, ok
}
func Matches(text string) []string {
	q := strings.ToLower(strings.TrimSpace(text))
	var hits []string
	for _, name := range catalogueOf().sorted {
		if strings.Contains(strings.ToLower(name), q) {
			hits = append(hits, name)
		}
	}
	slices.SortStableFunc(hits, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.Index(strings.ToLower(a), q), strings.Index(strings.ToLower(b), q)), cmp.Compare(len(a), len(b)))
	})
	return hits[:min(len(hits), 8)]
}
func classOf(it trade.ItemDetails) string {
	name := it.BaseType
	if name == "" {
		name = it.TypeLine
	}
	if v := catalogueOf().bases[strings.ToLower(name)]; v != "" {
		return v
	}
	if it.Rarity == "Gem" {
		return "Gems"
	}
	if it.Rarity == "Currency" {
		return "Stackable Currency"
	}
	return "Other"
}
