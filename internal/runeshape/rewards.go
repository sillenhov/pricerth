package runeshape

import (
	"regexp"
	"strconv"
	"strings"
)

// Gem is a tradeable reward. Level zero means the row did not specify a
// level. Never substitute an uncut gem or infer the missing level.
type Gem struct {
	Name    string
	Level   int
	Support bool
}

// Only canonical trade item names can leave the local reader, and only on
// an explicit price check. Keep skill and support names separate.
var skills = []string{
	"Animus Exchange", "Animus Splinters", "Bitter Dead", "Conductive Runes",
	"Detonate Living", "Eternal March", "Explosive Transmutation",
	"Fragments Of The Past", "Frostflame Nova", "Grim Pillars", "Hollow Shell",
	"Leylines", "Powered by Verisium", "Rain of Blades", "Remnants of Kalguur",
	"Repulsion", "Runic Reprieve", "Skyfall", "Triskelion Cascade",
	"Verisium Manifestations", "Voltaic Barrier", "Wardbound Minions",
}

var supports = []string{
	"Concussive Runes", "Fist Of Kalguur", "Healing Runes", "Runeforged Blades",
	"Runic Extraction", "Runic Infusion", "Scouring Flame",
}

var (
	gemLine = regexp.MustCompile(`(?i)^(skill|support)(?: level ([1-9]|1[0-9]|20))?\s*:\s*(.+)$`)
	// The underlined labels can merge letters. These variants can only
	// produce a nonnumeric badge.
	randomReward = regexp.MustCompile(`(?i)^(?:(?:(?:very )?rare )?u(?:ni|m)qu[ec] [a-z ]+|random currency|verisium pile)$`)
	levelled     = regexp.MustCompile(`(?i)^(uncut (?:skill|spirit|support) gem|thaumaturgic flux) \(?level ([1-9]|1[0-9]|20)\)?$`)
)

// Identify the reward independently of the exchange stack grammar. A missing
// quantity on a normal currency line could be a truncated multi-item stack.
func identify(text string) (reward, quote) {
	text = strings.ReplaceAll(strings.Join(strings.Fields(text), " "), "’", "'")
	r := parse(text)
	name := text
	if r.count > 0 {
		name = r.name
	}
	switch {
	case randomReward.MatchString(name):
		return reward{}, quote{text: "Varies"}
	case strings.HasSuffix(strings.ToLower(name), "'s boon"):
		return reward{}, quote{text: "Quest item"}
	}
	if m := levelled.FindStringSubmatch(name); m != nil {
		return reward{m[1] + " (Level " + m[2] + ")", max(r.count, 1)}, quote{}
	}
	if r.count > 0 {
		return r, quote{}
	}
	if m := gemLine.FindStringSubmatch(strings.TrimLeft(text, "_ ")); m != nil {
		g := Gem{Support: strings.EqualFold(m[1], "support")}
		g.Level, _ = strconv.Atoi(m[2])
		names := skills
		if g.Support {
			names = supports
		}
		// Common readings of the final word on the parchment.
		name := strings.ToLower(m[3])
		for _, suffix := range []string{" runcs", " runecs"} {
			if before, ok := strings.CutSuffix(name, suffix); ok {
				name = before + " runes"
			}
		}
		for _, candidate := range names {
			if strings.EqualFold(candidate, name) {
				g.Name = candidate
				return reward{}, quote{text: CheckGem, gem: g}
			}
		}
		return reward{}, quote{text: "No quote"}
	}
	switch strings.ToLower(text) {
	case "uncut skill gem", "uncut spirit gem", "uncut support gem", "thaumaturgic flux", "krillson's bay key":
		return reward{}, quote{text: "No quote"}
	}
	return reward{}, quote{}
}
