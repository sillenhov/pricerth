package runeshape

import (
	"regexp"
	"strings"
)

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
		return reward{name: m[1] + " (Level " + m[2] + ")", count: max(r.count, 1)}, quote{}
	}
	if r.count > 0 {
		return r, quote{}
	}
	if m := gemLine.FindStringSubmatch(strings.TrimLeft(text, "_ ")); m != nil {
		name := m[3]
		if m[2] != "" {
			name += " (Level " + m[2] + ")"
		}
		return reward{name: name, count: 1, gem: strings.ToLower(m[1])}, quote{}
	}
	switch strings.ToLower(text) {
	case "uncut skill gem", "uncut spirit gem", "uncut support gem", "thaumaturgic flux", "krillson's bay key":
		return reward{}, quote{text: "No quote"}
	}
	return reward{}, quote{}
}
