package project

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/parser"
)

// Use the header to keep hybrid lines together, then discard its position.
// Counts distinguish duplicate affixes without relying on clipboard order.
func affixes(item *parser.Item) map[string]int {
	groups := make(map[int][]parser.Mod)
	for i, m := range item.Mods {
		key := m.Header
		if key <= 0 {
			key = -1 - i
		}
		groups[key] = append(groups[key], m)
	}
	result := make(map[string]int)
	for _, group := range groups {
		m := group[0]
		parts := []string{}
		if m.Type != "" && m.Type != parser.ModExplicit && string(m.Type) != string(m.Affix) {
			parts = append(parts, string(m.Type))
		}
		if m.Affix != "" {
			parts = append(parts, string(m.Affix))
		}
		if m.Tier > 0 {
			parts = append(parts, fmt.Sprintf("T%d", m.Tier))
		}
		if m.Name != "" {
			parts = append(parts, m.Name)
		}
		if m.Increased != 0 {
			parts = append(parts, fmt.Sprintf("(%d%% increased)", m.Increased))
		}
		var lines []string
		for _, x := range group {
			lines = append(lines, strings.ReplaceAll(x.Text, "\n", " / "))
		}
		slices.Sort(lines)
		parts = append(parts, strings.Join(lines, " / "))
		result[strings.Join(parts, " ")]++
	}
	return result
}

func property(item *parser.Item, name string) string {
	if v, ok := item.Properties[name]; ok {
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return "none"
}

// Changes describes a new copy without recording an attempt or touching
// the saved snapshot. A nil result means that the visible rolls match.
func (s CraftSession) Changes(item *parser.Item) []string {
	old := s.Current
	if old == nil {
		old = s.Start
	}
	if old == nil || item == nil {
		return nil
	}
	var result []string
	change := func(name string, a, b any) {
		if a != b {
			result = append(result, fmt.Sprintf("%s %v → %v", name, a, b))
		}
	}
	change("Rarity", old.Rarity, item.Rarity)
	before, after := affixes(old), affixes(item)
	for _, name := range slices.Sorted(maps.Keys(before)) {
		for n := before[name]; n > after[name]; n-- {
			result = append(result, "Removed "+name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(after)) {
		for n := after[name]; n > before[name]; n-- {
			result = append(result, "Added "+name)
		}
	}
	change("Quality", fmt.Sprint(old.Quality, "%"), fmt.Sprint(item.Quality, "%"))
	change("Rune sockets", old.RuneSockets, item.RuneSockets)
	change("Gem sockets", old.GemSockets, item.GemSockets)
	change("Gem level", old.GemLevel, item.GemLevel)
	change("Catalyst", strings.TrimSpace(fmt.Sprintf("%s %d%%", old.CatalystType, old.CatalystQuality)), strings.TrimSpace(fmt.Sprintf("%s %d%%", item.CatalystType, item.CatalystQuality)))
	keys := append(slices.Collect(maps.Keys(old.Properties)), slices.Collect(maps.Keys(item.Properties))...)
	slices.Sort(keys)
	for _, name := range slices.Compact(keys) {
		change(name, property(old, name), property(item, name))
	}
	change("Required level", old.Requirements.Level, item.Requirements.Level)
	change("Required strength", old.Requirements.Str, item.Requirements.Str)
	change("Required dexterity", old.Requirements.Dex, item.Requirements.Dex)
	change("Required intelligence", old.Requirements.Int, item.Requirements.Int)
	for _, flag := range []struct {
		name          string
		before, after bool
	}{
		{"Fractured", old.FracturedItem, item.FracturedItem},
		{"Corrupted", old.Corrupted, item.Corrupted},
		{"Twice corrupted", old.TwiceCorrupted, item.TwiceCorrupted},
		{"Sanctified", old.Sanctified, item.Sanctified},
		{"Mirrored", old.Mirrored, item.Mirrored},
		{"Unmodifiable", old.Unmodifiable, item.Unmodifiable},
		{"Unidentified", old.Unidentified, item.Unidentified},
	} {
		if flag.after != flag.before {
			if flag.after {
				result = append(result, flag.name)
			} else {
				result = append(result, "No longer "+strings.ToLower(flag.name))
			}
		}
	}
	return result
}
