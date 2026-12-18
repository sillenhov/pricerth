package gamedata

import (
	"maps"
	"slices"
)

// TradeClasses also includes classes outside the crafting catalogue.
func TradeClasses() []string { return slices.Sorted(maps.Keys(classCategories)) }

// classCategories maps PoE2 "Item Class:" values to trade type_filters.category
// options (see testdata/filters.json). Built from the category options of the
// filters snapshot and the class names the game prints on Ctrl+C; items.json
// groups uncut gems under "gem", so they map to the generic gem category. Class
// names whose exact clipboard spelling is unconfirmed are left out: an unknown
// class yields "" and the search simply goes without a category filter.
var classCategories = map[string]string{
	"Weapons":             "weapon",
	"Armour":              "armour",
	"Accessories":         "accessory",
	"Gems":                "gem",
	"Flasks":              "flask",
	"Endgame":             "map",
	"Expedition Logbooks": "map.logbook",
	"Breachstones":        "map.breachstone",
	"Trial Coins":         "map.barya",
	"Boss Keys":           "map.bosskey",
	"Ultimatums":          "map.ultimatum",
	"Divination Cards":    "card",
	"Runes":               "currency.rune",
	"Soul Cores":          "currency.soulcore",
	"Idols":               "currency.idol",
	// weapons
	"Claws":           "weapon.claw",
	"Daggers":         "weapon.dagger",
	"One Hand Swords": "weapon.onesword",
	"One Hand Axes":   "weapon.oneaxe",
	"One Hand Maces":  "weapon.onemace",
	"Spears":          "weapon.spear",
	"Flails":          "weapon.flail",
	"Two Hand Swords": "weapon.twosword",
	"Two Hand Axes":   "weapon.twoaxe",
	"Two Hand Maces":  "weapon.twomace",
	"Quarterstaves":   "weapon.warstaff",
	"Talismans":       "weapon.talisman",
	"Bows":            "weapon.bow",
	"Crossbows":       "weapon.crossbow",
	"Wands":           "weapon.wand",
	"Sceptres":        "weapon.sceptre",
	"Staves":          "weapon.staff",
	"Fishing Rods":    "weapon.rod",
	"Traps":           "weapon.trap",
	// armour
	"Helmets":      "armour.helmet",
	"Body Armours": "armour.chest",
	"Gloves":       "armour.gloves",
	"Boots":        "armour.boots",
	"Quivers":      "armour.quiver",
	"Shields":      "armour.shield",
	"Foci":         "armour.focus",
	"Bucklers":     "armour.buckler",
	// accessories
	"Amulets": "accessory.amulet",
	"Belts":   "accessory.belt",
	"Rings":   "accessory.ring",
	// gems
	"Skill Gems":         "gem.activegem",
	"Support Gems":       "gem.supportgem",
	"Meta Gems":          "gem.metagem",
	"Uncut Skill Gems":   "gem",
	"Uncut Spirit Gems":  "gem",
	"Uncut Support Gems": "gem",
	// jewels, flasks, charms
	"Jewels":      "jewel",
	"Life Flasks": "flask.life",
	"Mana Flasks": "flask.mana",
	"Charms":      "flask.charm",
	// endgame
	"Waystones":     "map.waystone",
	"Map Fragments": "map.fragment",
	"Tablet":        "map.tablet",
	// other
	"Relics":             "sanctum.relic",
	"Stackable Currency": "currency",
	"Omen":               "currency.omen",
	"Augment":            "currency.socketable",
}

// ClassCategory maps an "Item Class:" value (e.g. "Helmets") to its trade category
// option (e.g. "armour.helmet"); "" if unknown. It needs no loaded data.
func ClassCategory(itemClass string) string {
	return classCategories[itemClass]
}
