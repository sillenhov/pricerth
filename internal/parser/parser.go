package parser

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// The clipboard text is a list of sections separated by "--------" lines:
//
//	header      Item Class, Rarity, name and base type
//	properties  "Label: value" lines, requirements, sockets, stack size, ...
//	item level  "Item Level: N"; everything after it is mods, flags, notes or prose
//	mods        advanced format: "{ Prefix Modifier ... }" headers followed by mod
//	            lines; plain format: bare lines, typed by "(implicit)"-style suffixes
//	prose       flavour text and usage hints (ignored)
//	flags       Corrupted, Twice Corrupted, Sanctified, Unidentified, ...
//	note        "Note: ~b/o 5 chaos"
//
// Items without an item level (currency, gems, fragments) have no mods.

const sectionSeparator = "--------"

var errNotItem = errors.New(`not a Path of Exile item: no "Rarity:" line followed by a name`)

// Parse parses a PoE2 item from clipboard text (advanced Ctrl+C format or the
// plain format of the Market's "Copy Item").
func Parse(text string) (*Item, error) {
	sections := splitSections(text)
	if len(sections) == 0 {
		return nil, errNotItem
	}
	it := &Item{Raw: text, Properties: map[string]float64{}}
	next, err := parseHead(it, sections)
	if err != nil {
		return nil, err
	}
	body := sections[next:]
	for i, sec := range body {
		body[i] = takeFlagsAndNote(it, sec)
		for _, line := range sec {
			if _, ok := parseHeader(line); ok {
				it.Advanced = true
			}
		}
	}
	ilvl := -1
	for i, sec := range body {
		for _, line := range sec {
			if strings.HasPrefix(line, "Item Level:") {
				ilvl = i
			}
		}
		if ilvl >= 0 {
			break
		}
	}
	for i, sec := range body {
		if len(sec) == 0 {
			continue
		}
		if ilvl < 0 || i <= ilvl {
			parseProperties(it, sec)
		} else {
			parseModSection(it, sec)
		}
	}
	finish(it)
	return it, nil
}

// splitSections returns the non-empty, trimmed lines of each section.
func splitSections(text string) [][]string {
	var sections [][]string
	var cur []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		switch line {
		case sectionSeparator:
			if len(cur) > 0 {
				sections = append(sections, cur)
			}
			cur = nil
		case "":
		default:
			cur = append(cur, line)
		}
	}
	if len(cur) > 0 {
		sections = append(sections, cur)
	}
	return sections
}

const cannotUse = "You cannot use this item. Its stats will be ignored"

// exceptionalPrefix leads the base line of an Exceptional drop on a Normal or unidentified item (see
// Item.Exceptional).
const exceptionalPrefix = "Exceptional "

// parseHead fills class, rarity, name and base type from the first section and
// returns the index of the first body section.
func parseHead(it *Item, sections [][]string) (int, error) {
	var names []string
	for _, line := range sections[0] {
		switch {
		case strings.HasPrefix(line, "Item Class:"):
			it.Class = strings.TrimSpace(strings.TrimPrefix(line, "Item Class:"))
		case strings.HasPrefix(line, "Rarity:"):
			it.Rarity = Rarity(strings.TrimSpace(strings.TrimPrefix(line, "Rarity:")))
		case strings.HasPrefix(line, cannotUse):
		default:
			names = append(names, line)
		}
	}
	next := 1
	// "You cannot use this item" pushes the name into its own section.
	if len(names) == 0 && len(sections) > 1 && len(sections[1]) <= 2 && !strings.Contains(strings.Join(sections[1], "\n"), ":") {
		names, next = sections[1], 2
	}
	if it.Rarity == "" || len(names) == 0 {
		return 0, errNotItem
	}
	if (it.Rarity == RarityRare || it.Rarity == RarityUnique) && len(names) >= 2 {
		it.Name, it.BaseType = names[0], names[1]
	} else {
		it.BaseType = names[0]
	}
	if it.Rarity == RarityNormal {
		it.BaseType = strings.TrimPrefix(it.BaseType, "Superior ")
	}
	return next, nil
}

var unidentifiedTierRe = regexp.MustCompile(`^Unidentified \(Tier (\d+)\)$`)

// takeFlagsAndNote applies standalone flag lines and price notes, and returns
// the remaining lines.
func takeFlagsAndNote(it *Item, lines []string) []string {
	rest := lines[:0:0]
	for _, line := range lines {
		switch line {
		case "Corrupted":
			it.Corrupted = true
		case "Twice Corrupted":
			it.TwiceCorrupted, it.Corrupted = true, true
		case "Sanctified":
			it.Sanctified = true
		case "Mirrored":
			it.Mirrored = true
		case "Unidentified":
			it.Unidentified = true
		case "Fractured Item":
			it.FracturedItem = true
		case "Unmodifiable":
			it.Unmodifiable = true
		default:
			if m := unidentifiedTierRe.FindStringSubmatch(line); m != nil {
				it.Unidentified = true
				it.UnidentifiedTier, _ = strconv.Atoi(m[1])
				continue
			}
			if strings.HasPrefix(line, "Note:") {
				it.Note = parseNote(line)
				continue
			}
			rest = append(rest, line)
		}
	}
	return rest
}

// parseProperties reads a section before the mods: "Label: value" properties,
// requirements (both "Requires:" and the older "Requirements:" block), sockets,
// stack size, quality, item and gem level. Other lines are ignored.
func parseProperties(it *Item, lines []string) {
	inRequirements := false
	for _, line := range lines {
		if line == "Requirements:" {
			inRequirements = true
			continue
		}
		label, value, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		if inRequirements {
			setRequirement(&it.Requirements, label, firstInt(value))
			continue
		}
		if kind, ok := strings.CutPrefix(label, "Quality ("); ok {
			if kind, ok := strings.CutSuffix(kind, " Modifiers)"); ok {
				it.CatalystType, it.CatalystQuality = kind, firstInt(value)
			}
		}
		switch label {
		case "Requires":
			parseRequires(line, &it.Requirements)
		case "Item Level":
			it.ItemLevel = firstInt(value)
		case "Quality":
			it.Quality = firstInt(value)
		case "Level":
			it.GemLevel = firstInt(value)
		case "Area Level":
			it.AreaLevel = firstInt(value)
		case "Waystone Tier":
			it.WaystoneTier = firstInt(value)
		case "Stack Size":
			cur, max, _ := strings.Cut(value, "/")
			it.StackSize, it.MaxStackSize = firstInt(cur), firstInt(max)
		case "Sockets":
			for _, s := range strings.Fields(value) {
				switch s {
				case "S":
					it.RuneSockets++
				case "G":
					it.GemSockets++
				}
			}
		default:
			if v, ok := propertyValue(value); ok {
				if _, dup := it.Properties[label]; !dup {
					it.Properties[label] = v
				}
			}
		}
	}
}

var requiresStripRe = regexp.MustCompile(`\s*\((?:unmet|augmented)\)`)

// parseRequires parses "Requires: Level 36, 24 Str, 24 (augmented) Int".
func parseRequires(line string, r *Requirements) {
	rest := strings.TrimPrefix(line, "Requires:")
	for _, part := range strings.Split(requiresStripRe.ReplaceAllString(rest, ""), ",") {
		f := strings.Fields(part)
		if len(f) != 2 {
			continue
		}
		if f[0] == "Level" {
			r.Level = firstInt(f[1])
			continue
		}
		setRequirement(r, f[1], firstInt(f[0]))
	}
}

func setRequirement(r *Requirements, name string, v int) {
	switch name {
	case "Level":
		r.Level = v
	case "Str", "Strength":
		r.Str = v
	case "Dex", "Dexterity":
		r.Dex = v
	case "Int", "Intelligence":
		r.Int = v
	}
}

var (
	propertyTagRe = regexp.MustCompile(`\s*\([a-z ]+\)`)
	propertyNumRe = regexp.MustCompile(`^([+-]?\d[\d,]*(?:\.\d+)?)%?(?:-(\d[\d,]*(?:\.\d+)?)%?)?$`)
)

// propertyValue parses a numeric property value: "130 (augmented)", "+20%",
// "5.00%", a range "39-72" (its average) or several ranges
// "27-36 (fire), 9-13 (cold)" (the sum of their averages).
func propertyValue(value string) (float64, bool) {
	v := strings.TrimSpace(propertyTagRe.ReplaceAllString(value, ""))
	if v == "" {
		return 0, false
	}
	total := 0.0
	for _, part := range strings.Split(v, ", ") {
		m := propertyNumRe.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return 0, false
		}
		lo := parseNumber(m[1])
		if m[2] == "" {
			total += lo
		} else {
			total += (lo + parseNumber(m[2])) / 2
		}
	}
	return total, true
}

func parseNumber(s string) float64 {
	v, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	return v
}

var firstIntRe = regexp.MustCompile(`\d[\d,]*`)

// firstInt returns the first unsigned integer in s (thousands separators allowed), or 0.
func firstInt(s string) int {
	n, _ := strconv.Atoi(strings.ReplaceAll(firstIntRe.FindString(s), ",", ""))
	return n
}

// parseModSection reads one section after the item level.
func parseModSection(it *Item, lines []string) {
	if it.IsCurrency() || it.IsGem() {
		return
	}
	if !hasHeader(lines) {
		if isProse(lines) {
			return
		}
		it.Mods = append(it.Mods, modsFromLines(lines, nil, it.Advanced, &it.Dropped)...)
		return
	}
	var h *header
	var block []string
	ordinal := 0 // number of the current header among the item's headers
	flush := func() {
		if len(block) > 0 {
			mods := modsFromLines(block, h, h == nil, &it.Dropped)
			if h != nil {
				for i := range mods {
					mods[i].Header = ordinal
				}
			}
			it.Mods = append(it.Mods, mods...)
		}
		block = nil
	}
	for _, line := range lines {
		if hh, ok := parseHeader(line); ok {
			flush()
			h = &hh
			ordinal = 1
			for _, m := range it.Mods {
				ordinal = max(ordinal, m.Header+1)
			}
			continue
		}
		block = append(block, line)
	}
	flush()
}

func hasHeader(lines []string) bool {
	for _, l := range lines {
		if _, ok := parseHeader(l); ok {
			return true
		}
	}
	return false
}

// usagePrefixes start the game's usage hints, some of which lack a final period.
var usagePrefixes = []string{
	"Place into ", "Place this item ", "Right click ", "Right Click ", "Shift click ",
	"Can be used ", "Used automatically ", "Can only be equipped ",
}

// isProse reports whether a section without headers is flavour text or a usage
// hint rather than mods. No stat template ends in sentence punctuation or starts
// with a quote, while flavour text and hints always contain such a line.
func isProse(lines []string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, `"`) || strings.HasPrefix(l, "“") {
			return true
		}
		switch l[len(l)-1] {
		case '.', '!', '?', ',', '"':
			return true
		}
		if strings.HasSuffix(l, "”") {
			return true
		}
		for _, p := range usagePrefixes {
			if strings.HasPrefix(l, p) {
				return true
			}
		}
	}
	return false
}

var (
	waystoneTierRe = regexp.MustCompile(`\(Tier (\d+)\)`)
	gemLevelRe     = regexp.MustCompile(`\(Level (\d+)\)`)
)

// finish derives values that come from the name and stamps mods with the item class.
func finish(it *Item) {
	// "Exceptional " is known to lead the base line only once the flags (Unidentified) are read.
	if (it.Rarity == RarityNormal || it.Unidentified) && strings.HasPrefix(it.BaseType, exceptionalPrefix) {
		it.BaseType, it.Exceptional = strings.TrimPrefix(it.BaseType, exceptionalPrefix), true
	}
	if it.WaystoneTier == 0 && strings.Contains(it.BaseType, "Waystone") {
		if m := waystoneTierRe.FindStringSubmatch(it.BaseType); m != nil {
			it.WaystoneTier, _ = strconv.Atoi(m[1])
		}
	}
	if it.GemLevel == 0 && containsFold(it.Class, "Gem") {
		if m := gemLevelRe.FindStringSubmatch(it.BaseType); m != nil {
			it.GemLevel, _ = strconv.Atoi(m[1])
		}
	}
	for i := range it.Mods {
		it.Mods[i].ItemClass = it.Class
	}
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}
