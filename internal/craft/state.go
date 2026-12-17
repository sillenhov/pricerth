package craft

import (
	"errors"
	"fmt"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
	"slices"
	"strings"
)

// Strategy is a comparison outside the safe recommendation. Price and
// probability are independent: an unknown roll pool can still have a quote.
type Strategy struct {
	Title, Evidence, Detail string
	Steps                   []string
	Cost, Chance            float64
	Known, OddsKnown        bool
}

type Mechanic struct{ Name, Evidence, Source string }

const RulesPatch = "1.0.0"

// Evidence concerns the specific claim, e.g. choosing a target and
// predicting its replacement are two separate questions.
func Mechanics() []Mechanic {
	return []Mechanic{
		{"Select one or more targets before reforging", "Verified", "https://poe2db.tw/us/Forgemarks"},
		{"Same-side bench outcomes from normal roll weights", "Estimated", "https://poe2db.tw/us/Forgemarks"},
		{"One Bloodmark, exclusive pool", "Verified", "https://poe2db.tw/us/Bloodmarks"},
		{"Raise a tier with an upgrading mark", "Verified", "https://poe2db.tw/us/Forgemarks"},
		{"Replace an essence or desecrated affix and repeat", "Reported", "https://www.reddit.com/r/PathOfExile2/comments/1ym8hqy/"},
		{"Remove a pending mark before reforging", "Reported", "https://poexile.com/factions/guide/reforging/"},
		{"Choose from a bone's offers", "Estimated", "https://poe2db.tw/us/Desecrated_Modifiers"},
		{"Sanctification roll distribution", "Estimated", "https://poe2db.tw/us/Sanctified_Items"},
		{"Exact corruption and double corruption odds", "Unsupported", "https://poe2db.tw/us/Corrupted_Items"},
	}
}

func MarkEvidence(m htc.Placed) string {
	switch {
	case m.Fractured || m.Header <= 0 || (m.Side != "prefix" && m.Side != "suffix"):
		return "Unsupported"
	case m.Crafted || m.Desecrated:
		return "Reported"
	default:
		return "Verified"
	}
}

type PendingMark struct {
	Name, Side    string
	Header, Floor int
}

// CraftState keeps the item copy and the engine's exact affix identities
// together. Each transition returns a new state. A pending mark occupies its
// old slot but its previous modifier family no longer applies.
type CraftState struct {
	Item                           *parser.Item
	Affixes                        []htc.Placed
	Pending                        []PendingMark
	Prefixes, Suffixes, MaxCrafted int
	Patch                          string
}

func Inspect(p *parser.Item, it *htc.Item) CraftState {
	s := CraftState{Item: p, Patch: RulesPatch}
	if it != nil {
		s.Affixes = slices.Clone(it.Mods)
		s.Prefixes, s.Suffixes, s.MaxCrafted = it.MaxPrefixes, it.MaxSuffixes, it.MaxCrafted
	}
	if p == nil {
		return s
	}
	add := func(line string, m parser.Mod) {
		if !trade.IsPlaceholder(line) {
			return
		}
		name, _, _ := strings.Cut(strings.TrimSpace(line), " (")
		floor := map[string]int{"Greater Forgemark": 35, "Perfect Forgemark": 50}[name]
		// Clipboard placeholders may be bare lines following a different
		// header. Never infer a slot from an adjacent modifier.
		if m.Text != line || slices.ContainsFunc(p.Mods, func(x parser.Mod) bool { return x.Header == m.Header && !trade.IsPlaceholder(x.Text) }) {
			m = parser.Mod{}
		}
		s.Pending = append(s.Pending, PendingMark{name, string(m.Affix), m.Header, floor})
	}
	for _, m := range p.Mods {
		for _, line := range strings.Split(m.Text, "\n") {
			add(line, m)
		}
	}
	for _, line := range p.Dropped {
		add(line, parser.Mod{})
	}
	return s
}

func (s CraftState) Fractured() bool {
	return s.Item != nil && (s.Item.FracturedItem || slices.ContainsFunc(s.Item.Mods, func(m parser.Mod) bool { return m.Type == parser.ModFractured }) || slices.ContainsFunc(s.Affixes, func(m htc.Placed) bool { return m.Fractured }))
}

func (s CraftState) Mark(header int, material string, locked map[int]bool) (CraftState, error) {
	p := s.Item
	if p == nil || p.Rarity != parser.RarityRare || !p.Advanced || p.Unmodifiable || p.Corrupted || p.Mirrored || p.Sanctified || p.Unidentified || s.Fractured() || locked[header] || !equipment(p) || p.ItemLevel <= 0 || len(p.Dropped) > 0 {
		return s, errors.New("item or modifier is locked or incomplete")
	}
	i := slices.IndexFunc(s.Affixes, func(m htc.Placed) bool { return m.Header == header })
	if i < 0 || MarkEvidence(s.Affixes[i]) != "Verified" {
		return s, errors.New("choose an ordinary, unmarked affix")
	}
	m := s.Affixes[i]
	mark := PendingMark{Header: header, Side: m.Side}
	grades, _, _ := slotGrades(markSlot(p), p.ItemLevel)
	for _, g := range grades {
		if g.Name == material {
			mark.Name = map[int]string{0: "Forgemark", 35: "Greater Forgemark", 50: "Perfect Forgemark"}[g.Floor]
			mark.Floor = g.Floor
		}
	}
	if p.ItemLevel >= 65 && m.Side == "suffix" && slices.Contains(bloodvials(p.Class), material) && !slices.ContainsFunc(s.Pending, func(x PendingMark) bool { return x.Name == "Bloodmark" }) {
		mark.Name = "Bloodmark"
	}
	if p.ItemLevel <= 35 && m.Tier > 1 && material == upgradeMaterial(p) {
		mark.Name = "Upgrading Forgemark"
	}
	if mark.Name == "" {
		return s, errors.New("this material cannot mark this modifier")
	}
	s.Pending = append(slices.Clone(s.Pending), mark)
	s.Affixes = slices.Delete(slices.Clone(s.Affixes), i, i+1)
	item := *p
	item.Mods = slices.DeleteFunc(slices.Clone(item.Mods), func(mod parser.Mod) bool { return mod.Header == header })
	item.Mods = append(item.Mods, parser.Mod{Header: header, Affix: parser.Affix(m.Side), Type: parser.ModExplicit, Text: mark.Name})
	item.Raw, item.Note = "", nil
	s.Item = &item
	return s, nil
}

func (s CraftState) Guidance() []Strategy {
	p := s.Item
	if p == nil || !p.Advanced || p.Rarity != parser.RarityRare || !equipment(p) || p.Unidentified || p.Corrupted || p.Mirrored || p.Unmodifiable || p.Sanctified {
		return nil
	}
	if len(s.Pending) > 0 {
		steps := []string{}
		if !s.Fractured() {
			steps = append(steps, "Apply any other intended marks before reforging. Each consumes one material.")
		}
		for _, m := range s.Pending {
			label := strings.TrimSpace(m.Name + " " + m.Side)
			if m.Floor > 0 {
				label += fmt.Sprintf(" · modifier level %d+", m.Floor)
			}
			steps = append(steps, "Pending · "+label)
		}
		steps = append(steps, "Use the Reforging Bench once for all pending marks. Recheck the item before spending more.")
		return []Strategy{{Title: "Pending marks", Evidence: "Verified", Steps: steps, Detail: "Random replacements become permanent. The clipboard cannot identify every previous roll."}}
	}
	if s.Fractured() {
		var n int
		seen := map[int]bool{}
		for _, m := range p.Mods {
			if m.Type == parser.ModFractured && !seen[m.Header] && m.Header > 0 {
				seen[m.Header] = true
				n++
			}
		}
		if n == 5 {
			return []Strategy{{Title: "Five locked modifiers", Evidence: "Verified", Detail: "Chaos cannot remove a fracture. When there is one other modifier, only that slot can change.", Steps: []string{"Choose the final roll in Plan. Recheck after each attempt and stop when it matches."}}}
		}
		return nil
	}
	var guides []Strategy
	for _, origin := range []parser.ModType{parser.ModDesecrated, parser.ModCrafted} {
		i := slices.IndexFunc(p.Mods, func(m parser.Mod) bool { return m.Type == origin && m.Header > 0 })
		if i < 0 {
			continue
		}
		name, step := "Essence", "Check the crafted modifier limit before using another eligible essence."
		if origin == parser.ModDesecrated {
			name, step = "Abyss", "Check eligibility for a new bone. A full item risks another removal. Review the three offers."
		}
		guides = append(guides, Strategy{Title: name + " reset", Evidence: "Reported", Steps: []string{"Check whether the mark picker accepts " + p.Mods[i].Text + ".", step, "Check all pending marks before reforging together."}, Detail: "Unconfirmed interaction. A pending mark can be lost. This sequence has no reliable odds."})
	}
	if slices.ContainsFunc(p.Mods, func(m parser.Mod) bool { return m.Type == parser.ModDesecrated }) {
		guides = append(guides, Strategy{Title: "Perfect Essence and Abyss", Evidence: "Reported",
			Steps:  []string{"Check whether the chosen Perfect Essence and a side-specific Omen of Crystallisation are eligible.", "The omen limits the removal side. Any eligible modifier on that side can be lost.", "Recheck the result. A new bone requires the old desecrated modifier to be gone."},
			Detail: "No repeat is guaranteed. Another essence can be blocked by the crafted modifier limit."})
	}
	return guides
}
