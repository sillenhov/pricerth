package htc

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// want describes one modifier expected on an item: its side, a piece of its template, and its tier.
type want struct {
	side, text, tierName string
	tier                 int
	desecrated           bool
	fractured            bool
	crafted              bool
}

func checkPlaced(t *testing.T, label string, got []Placed, wants []want) {
	t.Helper()
	if len(got) != len(wants) {
		t.Errorf("%s: read %d modifiers, want %d: %+v", label, len(got), len(wants), got)
		return
	}
	for i, w := range wants {
		p := got[i]
		if p.Side != w.side || !strings.Contains(p.Text, w.text) || p.TierName != w.tierName || p.Tier != w.tier ||
			p.Desecrated != w.desecrated || p.Fractured != w.fractured || p.Crafted != w.crafted {
			t.Errorf("%s[%d] = %s %q %q T%d des=%v frac=%v crafted=%v; want %s %q %q T%d des=%v frac=%v crafted=%v",
				label, i, p.Side, p.Text, p.TierName, p.Tier, p.Desecrated, p.Fractured, p.Crafted,
				w.side, w.text, w.tierName, w.tier, w.desecrated, w.fractured, w.crafted)
		}
	}
}

func readText(t *testing.T, name string) *Item {
	t.Helper()
	it, err := engine(t).ReadText(itemText(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func TestReadSkullWhorlAdvanced(t *testing.T) {
	text := itemText(t, "ring_skull_whorl.txt")
	it, err := engine(t).ReadText(text)
	if err != nil {
		t.Fatal(err)
	}
	if it.BaseID != "Rings" || it.BaseName != "Topaz Ring" || it.Level != 75 || it.Rarity != "rare" || !it.Advanced {
		t.Errorf("Read = base %q (%q) level %d rarity %q advanced %v", it.BaseID, it.BaseName, it.Level, it.Rarity, it.Advanced)
	}
	checkPlaced(t, "prefixes", it.Prefixes(), []want{
		{side: "prefix", text: "Lightning damage to Attacks", tierName: "Electrocuting", tier: 1},
		{side: "prefix", text: "maximum Mana", tierName: "Blue", tier: 2},
		{side: "prefix", text: "Rarity of Items found", tierName: "Collector's", tier: 2},
	})
	checkPlaced(t, "suffixes", it.Suffixes(), []want{
		{side: "suffix", text: "Lightning Resistance", tierName: "of the Thunderhead", tier: 5},
		{side: "suffix", text: "Cold Resistance", tierName: "of the Ice", tier: 2},
		{side: "suffix", text: "Rarity of Items found", tierName: "of Raiding", tier: 2, desecrated: true},
	})
	if len(it.Unresolved) != 0 || len(it.Ambiguous) != 0 || len(it.Problems) != 0 {
		t.Errorf("unresolved %v, ambiguous %+v, problems %v; want none", it.Unresolved, it.Ambiguous, it.Problems)
	}
	if it.MaxPrefixes != 3 || it.MaxSuffixes != 3 || it.MaxCrafted != 1 || !it.LimitsCertain {
		t.Errorf("limits %d/%d/%d certain=%v", it.MaxPrefixes, it.MaxSuffixes, it.MaxCrafted, it.LimitsCertain)
	}
	if err := it.Craftable(); err != nil {
		t.Errorf("Craftable() = %v", err)
	}

	// Each Placed points back to its header group: same lines, and the header's tier is the
	// Tier.
	p, err := parser.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	for _, pl := range it.Mods {
		var lines []string
		tier := 0
		for _, m := range p.Mods {
			if m.Header == pl.Header {
				lines = append(lines, strings.Split(m.Text, "\n")...)
				tier = m.Tier
			}
		}
		if pl.Header == 0 || !slices.Equal(lines, pl.Lines) || tier != pl.Tier {
			t.Errorf("%s: header %d has lines %q tier %d; Placed has %q tier %d", pl.TierName, pl.Header, lines, tier, pl.Lines, pl.Tier)
		}
	}

	// Each modifier's level is its tier's.
	levels := map[string]int{}
	for _, pl := range it.Mods {
		levels[pl.TierName] = pl.ItemLevel
	}
	if levels["Collector's"] != 29 || levels["of Raiding"] != 24 {
		t.Errorf("levels %v; want Collector's 29, of Raiding 24", levels)
	}
}

func TestReadDireNailAdvancedSettlesRaritySide(t *testing.T) {
	it := readText(t, "ring_dire_nail.txt")
	if it.Level != 51 {
		t.Errorf("level %d", it.Level)
	}
	checkPlaced(t, "prefixes", it.Prefixes(), []want{
		{side: "prefix", text: "maximum Life", tierName: "Stout", tier: 4},
		{side: "prefix", text: "Rarity of Items found", tierName: "Collector's", tier: 2},
	})
	checkPlaced(t, "suffixes", it.Suffixes(), []want{
		{side: "suffix", text: "Cold Resistance", tierName: "of the Yeti", tier: 5},
		{side: "suffix", text: "Cast Speed", tierName: "of Sortilege", tier: 2},
	})
	if len(it.Ambiguous) != 0 || it.Craftable() != nil {
		t.Errorf("ambiguous %+v, craftable %v", it.Ambiguous, it.Craftable())
	}
}

// plainCopy turns an advanced copy into what a plain copy (Ctrl+C) prints: the "{ … }" headers
// removed, and the lines under an implicit header marked "(implicit)", as a plain copy marks them.
func plainCopy(text string) string {
	var out []string
	implicit := false
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "{"):
			implicit = strings.Contains(l, "Implicit Modifier")
			continue
		case l == "--------":
			implicit = false
		case implicit && l != "":
			l += " (implicit)"
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// magicRing derives a Magic ring from the Dire Nail's advanced copy: its "Stout" prefix and, when
// withSuffix, its "of the Yeti" suffix, under the name a Magic item prints. No advanced copy of a Magic
// item in the repository reads cleanly against upstream's 1.0.0 data (the one maul's tiers differ).
func magicRing(t *testing.T, withSuffix bool) string {
	t.Helper()
	name := "Stout Topaz Ring"
	body := "{ Prefix Modifier \"Stout\" (Tier: 4) — Life }\n+74(60-79) to maximum Life\n"
	if withSuffix {
		name += " of the Yeti"
		body += "{ Suffix Modifier \"of the Yeti\" (Tier: 5) — Elemental, Cold, Resistance }\n+25(21-25)% to Cold Resistance\n"
	}
	text := itemText(t, "ring_dire_nail.txt")
	head, _, ok := strings.Cut(text, "{ Prefix Modifier")
	if !ok {
		t.Fatal("Dire Nail has no prefix header")
	}
	head = strings.Replace(head, "Rarity: Rare\nDire Nail\nTopaz Ring", "Rarity: Magic\n"+name, 1)
	if !strings.Contains(head, "Rarity: Magic") {
		t.Fatal("Dire Nail head not rewritten")
	}
	return head + body
}

func TestReadPlainCopyIsRefusedAndRarityStaysOpen(t *testing.T) {
	plain := plainCopy(itemText(t, "ring_dire_nail.txt"))
	if strings.Contains(plain, "{") || !strings.Contains(plain, "Lightning Resistance (implicit)") {
		t.Fatalf("not a plain copy: %q", plain)
	}
	e := engine(t)
	it, err := e.ReadText(plain)
	if err != nil {
		t.Fatal(err)
	}
	if it.Level != 51 || it.Advanced {
		t.Errorf("level %d advanced %v; want 51, plain", it.Level, it.Advanced)
	}
	if !slices.ContainsFunc(it.Problems, func(p string) bool { return strings.Contains(p, "no modifier headers") }) {
		t.Errorf("problems %q; want the no-headers one", it.Problems)
	}
	// What the lines allow alone is still reported: life, cold resistance and cast speed settle;
	// the rarity line can be a prefix or a suffix.
	var tiers []string
	for _, p := range it.Mods {
		tiers = append(tiers, p.TierName)
	}
	if !slices.Equal(tiers, []string{"Stout", "of the Yeti", "of Sortilege"}) {
		t.Errorf("settled %q", tiers)
	}
	if len(it.Ambiguous) != 1 || !slices.Equal(it.Ambiguous[0].Lines, []string{"13% increased Rarity of Items found"}) {
		t.Fatalf("ambiguous = %+v; want the rarity line", it.Ambiguous)
	}
	var sides []string
	for _, c := range it.Ambiguous[0].Candidates {
		sides = append(sides, c.Side)
	}
	if !slices.Contains(sides, "prefix") || !slices.Contains(sides, "suffix") {
		t.Errorf("candidates on sides %v; want a prefix and a suffix", sides)
	}
	var refusal *RefusalError
	if err := it.Craftable(); !errors.As(err, &refusal) {
		t.Errorf("Craftable() = %v; want a *RefusalError", err)
	}
	if _, err := e.Steps(it); !errors.As(err, &refusal) {
		t.Errorf("Steps: err = %v; want a *RefusalError", err)
	}
	if _, err := e.Outcomes(it, Step{Currency: "exalt"}); !errors.As(err, &refusal) {
		t.Errorf("Outcomes: err = %v; want a *RefusalError", err)
	}
}

func TestReadHybridFracturedCraftedAndRunes(t *testing.T) {
	// A hybrid printed on two lines under one header is one modifier.
	boots := readText(t, "boots_mind_march.txt")
	var hybrid *Placed
	for i, p := range boots.Mods {
		if len(p.Lines) == 2 {
			hybrid = &boots.Mods[i]
		}
	}
	if hybrid == nil || hybrid.TierName != "Naga's" || hybrid.Side != "prefix" || !strings.Contains(hybrid.Text, "\n") {
		t.Errorf("boots %+v; want the two-line Naga's hybrid as one modifier", boots.Mods)
	}
	if len(boots.Mods) != 6 || boots.Craftable() != nil {
		t.Errorf("boots: %d modifiers, craftable %v", len(boots.Mods), boots.Craftable())
	}

	// Fractured and Desecrated headers set their flags; a desecrated hybrid is one modifier.
	strike := readText(t, "bow_plague_strike.txt")
	checkPlaced(t, "Plague Strike", strike.Mods, []want{
		{side: "prefix", text: "increased Physical Damage", tierName: "Tyrannical", tier: 2, fractured: true},
		{side: "prefix", text: "Lightning Damage", tierName: "Electrocuting", tier: 2},
		{side: "prefix", text: "Accuracy Rating", tierName: "Dictator's", tier: 1, desecrated: true},
		{side: "suffix", text: "Dexterity", tierName: "of the Phantom", tier: 1, fractured: true},
		{side: "suffix", text: "Life per Enemy Hit", tierName: "of Regrowth", tier: 2, fractured: true},
		{side: "suffix", text: "Leeches", tierName: "of the Desperate", tier: 1, fractured: true},
	})
	if strike.Craftable() != nil {
		t.Errorf("Plague Strike: %v", strike.Craftable())
	}

	// A Crafted header is an essence modifier, settled by its roll; Astrid's Creativity allows two.
	bow := readText(t, "bow_plague_thunder.txt")
	if !slices.Equal(bow.Runes, []string{"astrids-creativity"}) || bow.MaxCrafted != 2 || !bow.LimitsCertain {
		t.Errorf("bow runes %v crafted limit %d certain %v", bow.Runes, bow.MaxCrafted, bow.LimitsCertain)
	}
	var crafted []Placed
	for _, p := range bow.Mods {
		if p.Crafted {
			crafted = append(crafted, p)
		}
	}
	if len(crafted) != 2 || crafted[0].ModID != "Bows/Essence_PhysicalDamage" || crafted[0].Essence != "Greater Essence of Abrasion" ||
		crafted[1].Essence != "Perfect Essence of Battle" {
		t.Errorf("bow crafted modifiers %+v", crafted)
	}
}

// TestReadCraftedModifiersAreNamedAsTheirHeaders: a crafted modifier's tier name and number are the
// game's, as its header printed them ("Razor-sharp" (Tier: 3)), not the essence's; the essence is
// named apart. On all three real copies with crafted modifiers.
func TestReadCraftedModifiersAreNamedAsTheirHeaders(t *testing.T) {
	for _, tc := range []struct {
		file     string
		essences []string
	}{
		{"bow_plague_thunder.txt", []string{"Greater Essence of Abrasion", "Perfect Essence of Battle"}},
		{"ring_rift_eye.txt", []string{"Greater Essence of Thawing"}},
		{"belt_armageddon_clasp.txt", []string{"Greater Essence of Grounding"}},
	} {
		text := itemText(t, tc.file)
		it, err := engine(t).ReadText(text)
		if err != nil {
			t.Fatal(err)
		}
		if err := it.Craftable(); err != nil {
			t.Errorf("%s: %v", tc.file, err)
		}
		p, err := parser.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		var essences []string
		for _, pl := range it.Mods {
			if !pl.Crafted {
				if pl.Essence != "" {
					t.Errorf("%s: %s is not crafted and names the essence %q", tc.file, pl.TierName, pl.Essence)
				}
				continue
			}
			essences = append(essences, pl.Essence)
			i := slices.IndexFunc(p.Mods, func(m parser.Mod) bool { return m.Header == pl.Header })
			if i < 0 || p.Mods[i].Type != parser.ModCrafted {
				t.Fatalf("%s: no crafted header %d", tc.file, pl.Header)
			}
			if h := p.Mods[i]; pl.TierName != h.Name || pl.Tier != h.Tier || h.Tier == 0 {
				t.Errorf("%s: crafted %s reads as %q (Tier: %d); its header says %q (Tier: %d)", tc.file, pl.ModID, pl.TierName, pl.Tier, h.Name, h.Tier)
			}
		}
		if !slices.Equal(essences, tc.essences) {
			t.Errorf("%s: essences %q, want %q", tc.file, essences, tc.essences)
		}
	}

	// A crafted header that names another tier than the one with the essence's values is not read.
	rift := strings.Replace(itemText(t, "ring_rift_eye.txt"), `"of the Polar Bear" (Tier: 3)`, `"of the Ice" (Tier: 2)`, 1)
	it, err := engine(t).ReadText(rift)
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, `is "of the Polar Bear" (Tier: 3)`) || it.Craftable() == nil {
		t.Errorf("crafted header naming the wrong tier: unresolved %+v", it.Unresolved)
	}
	// A crafted roll no essence tier allows is not read (and is not an ambiguity).
	rift = strings.Replace(itemText(t, "ring_rift_eye.txt"), "+32(31-35)% to Cold Resistance", "+1(31-35)% to Cold Resistance", 1)
	if it, err = engine(t).ReadText(rift); err != nil {
		t.Fatal(err)
	}
	if len(it.Ambiguous) != 0 || len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, "the roll fits no tier of Rings/Essence_ColdResistance") {
		t.Errorf("crafted roll below every essence tier: unresolved %+v ambiguous %+v", it.Unresolved, it.Ambiguous)
	}
}

// TestReadHysteriaIsNamedAfterItsTwin: the game names Perfect Essence of Hysteria's ring modifier
// after the ordinary tier with its values. The evidence is testdata/hysteria-evidence.json, live trade
// data on six rings whose crafted mana regeneration (Hysteria's alone on Rings) is listed as "of
// Euphoria", tier S2. Each roll, put on the Rift Eye in place of its crafted suffix under that header,
// is read as Hysteria's; under the header the other Perfect Essences' modifiers print ("of the Essence"
// (Tier: 1)) it is not read.
func TestReadHysteriaIsNamedAfterItsTwin(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "hysteria-evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ev struct {
		Rings []struct {
			Text string `json:"text"`
			Mods []struct {
				Name       string `json:"name"`
				Tier       string `json:"tier"`
				Magnitudes []struct {
					Min string `json:"min"`
					Max string `json:"max"`
				} `json:"magnitudes"`
			} `json:"mods"`
		} `json:"rings"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if len(ev.Rings) != 6 {
		t.Fatalf("%d rings in the evidence, want 6", len(ev.Rings))
	}
	rift := itemText(t, "ring_rift_eye.txt")
	crafted := "{ Crafted Suffix Modifier \"of the Polar Bear\" (Tier: 3) }\n+32(31-35)% to Cold Resistance\n"
	if !strings.Contains(rift, crafted) {
		t.Fatal("the Rift Eye's crafted suffix is not as expected")
	}
	for _, r := range ev.Rings {
		m := r.Mods[0]
		tier, err := strconv.Atoi(strings.TrimPrefix(m.Tier, "S"))
		if err != nil || len(m.Magnitudes) != 1 {
			t.Fatalf("evidence %+v", m)
		}
		roll, rest, ok := strings.Cut(r.Text, "%")
		if !ok {
			t.Fatalf("evidence text %q", r.Text)
		}
		line := roll + "(" + m.Magnitudes[0].Min + "-" + m.Magnitudes[0].Max + ")%" + rest
		header := "{ Crafted Suffix Modifier \"" + m.Name + "\" (Tier: " + strconv.Itoa(tier) + ") }"
		it, err := engine(t).ReadText(strings.Replace(rift, crafted, header+"\n"+line+"\n", 1))
		if err != nil {
			t.Fatal(err)
		}
		if err := it.Craftable(); err != nil {
			t.Errorf("%s / %s: %v", header, line, err)
			continue
		}
		i := slices.IndexFunc(it.Mods, func(p Placed) bool { return p.Crafted })
		if i < 0 {
			t.Fatalf("%s: no crafted modifier read", header)
		}
		if p := it.Mods[i]; p.Tier != tier || p.TierName != m.Name || p.Essence != "Essence of Hysteria" || p.ModID != "Rings/PerfectEssence_ManaRegeneration" {
			t.Errorf("%s / %s reads as %s %q (Tier: %d) of %q", header, line, p.ModID, p.TierName, p.Tier, p.Essence)
		}
	}

	line := "56(50-59)% increased Mana Regeneration Rate"
	it, err := engine(t).ReadText(strings.Replace(rift, crafted, "{ Crafted Suffix Modifier \"of the Essence\" (Tier: 1) }\n"+line+"\n", 1))
	if err != nil {
		t.Fatal(err)
	}
	if it.Craftable() == nil || len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, `is "of Euphoria" (Tier: 2)`) {
		t.Errorf(`"of the Essence" (Tier: 1) on Hysteria's modifier: unresolved %+v, Craftable %v`, it.Unresolved, it.Craftable())
	}
}

// TestReadRefusesWhatNoItemHolds: a reading with one modifier twice, or two modifiers of one
// exclusion group, is not an item; nor is a copy whose explicit lines the parser set aside.
func TestReadRefusesWhatNoItemHolds(t *testing.T) {
	e := engine(t)
	problem := func(what, text, want string) {
		t.Helper()
		it, err := e.ReadText(text)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(it.Problems, func(p string) bool { return strings.Contains(p, want) }) || it.Craftable() == nil {
			t.Errorf("%s: problems %q; want one saying %q", what, it.Problems, want)
		}
		if _, err := e.Outcomes(it, Step{Currency: "annul"}); err == nil {
			t.Errorf("%s: Outcomes answered", what)
		}
	}
	nail := itemText(t, "ring_dire_nail.txt")
	at := strings.Index(nail, "{ Prefix Modifier")
	dup := "{ Prefix Modifier \"Stout\" (Tier: 4) — Life }\n+74(60-79) to maximum Life\n"
	problem("the Stout prefix twice", nail[:at]+dup+nail[at:], "share the modifier")

	rosary := strings.Replace(itemText(t, "amulet_sorrow_rosary.txt"), "--------\nFractured Item",
		"{ Suffix Modifier \"of the Enchanter\" (Tier: 2) }\n+2 to Level of all Spell Skills\n--------\nFractured Item", 1)
	problem("two skill-level suffixes", rosary, "share the exclusion group")

	// A line of the explicit section outside any header, which the parser drops from an advanced copy.
	problem("an unheaded line", nail[:at]+"Unrevealed Desecrated Modifier\n"+nail[at:], `"Unrevealed Desecrated Modifier"`)
}

func TestReadKinds(t *testing.T) {
	e := engine(t)
	tests := []struct {
		file      string
		rarity    string
		craftable bool
		problem   string // a piece of one Problem
		check     func(t *testing.T, it *Item)
	}{
		{file: "amulet_unique_astramentis.txt", rarity: "unique", problem: "Unique items cannot be crafted"},
		{file: "bow_corrupted_oblivion_branch.txt", rarity: "rare", problem: "Corrupted", check: func(t *testing.T, it *Item) {
			if !it.Corrupted {
				t.Error("Corrupted = false")
			}
		}},
		{file: "waystone_tier1.txt", rarity: "normal", problem: "is not a base", check: func(t *testing.T, it *Item) {
			if it.BaseID != "" {
				t.Errorf("BaseID = %q", it.BaseID)
			}
		}},
		{file: "ring_normal_sapphire.txt", rarity: "normal", craftable: true, check: func(t *testing.T, it *Item) {
			if it.BaseID != "Rings" || len(it.Mods) != 0 {
				t.Errorf("white ring: base %q, %d modifiers", it.BaseID, len(it.Mods))
			}
		}},
		// Sceptres are not a base in upstream's data.
		{file: "sceptre_hate_star.txt", rarity: "rare", problem: "is not a base"},
		// A plain copy of a Magic item: no headers, so no odds.
		{file: "bow_magic_steady_gemini.txt", rarity: "magic", problem: "no modifier headers"},
		// "Greater Forgemark" printed under a header is a line no modifier reads.
		{file: "amulet_hypnotic_collar.txt", rarity: "rare", check: func(t *testing.T, it *Item) {
			if len(it.Unresolved) != 1 || !slices.Contains(it.Unresolved[0].Lines, "Greater Forgemark") || it.Unresolved[0].Header == 0 {
				t.Errorf("unresolved %+v", it.Unresolved)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			it, err := e.ReadText(itemText(t, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if it.Rarity != tc.rarity {
				t.Errorf("Rarity = %q, want %q", it.Rarity, tc.rarity)
			}
			if tc.problem != "" && !slices.ContainsFunc(it.Problems, func(p string) bool { return strings.Contains(p, tc.problem) }) {
				t.Errorf("Problems = %q; want one containing %q", it.Problems, tc.problem)
			}
			if got := it.Craftable() == nil; got != tc.craftable {
				t.Errorf("Craftable() = %v; want craftable=%v", it.Craftable(), tc.craftable)
			}
			if tc.check != nil {
				tc.check(t, it)
			}
		})
	}
	// A Magic item's base is found inside its name.
	magic, err := e.ReadText(magicRing(t, true))
	if err != nil {
		t.Fatal(err)
	}
	if magic.Rarity != "magic" || magic.BaseID != "Rings" || magic.BaseName != "Stout Topaz Ring of the Yeti" ||
		len(magic.Prefixes()) != 1 || len(magic.Suffixes()) != 1 || magic.Craftable() != nil {
		t.Errorf("magic ring: %q base %q in %q, %d+%d modifiers, craftable %v", magic.Rarity, magic.BaseID, magic.BaseName,
			len(magic.Prefixes()), len(magic.Suffixes()), magic.Craftable())
	}
	if _, err := e.ReadText(itemText(t, "currency_exalted_orb.txt")); !errors.Is(err, ErrNotItem) {
		t.Errorf("a stack of currency: err = %v, want ErrNotItem", err)
	}
	if _, err := e.Read(nil); !errors.Is(err, ErrNotItem) {
		t.Errorf("Read(nil): err = %v, want ErrNotItem", err)
	}
}

func TestReadReportsWhatItCannotApply(t *testing.T) {
	e := engine(t)

	// Mirrored is reported, not refused: that rule is the caller's.
	it, err := e.ReadText(itemText(t, "ring_skull_whorl.txt") + "--------\nMirrored\n")
	if err != nil {
		t.Fatal(err)
	}
	if !it.Mirrored || it.Craftable() != nil {
		t.Errorf("mirrored: Mirrored %v, craftable %v", it.Mirrored, it.Craftable())
	}

	// A rune that speaks of modifiers but is not one the engine applies may change pools or limits.
	bow := strings.Replace(itemText(t, "bow_plague_thunder.txt"),
		"Can have 1 additional Crafted Modifier (rune)", "Can roll Destruction modifiers (rune)", 1)
	it, err = e.ReadText(bow)
	if err != nil {
		t.Fatal(err)
	}
	if it.LimitsCertain || !slices.Equal(it.UnreadEffects, []string{"Can roll Destruction modifiers"}) || it.Craftable() == nil {
		t.Errorf("unknown rune: certain %v unread %q craftable %v", it.LimitsCertain, it.UnreadEffects, it.Craftable())
	}

	// So may an enchantment that changes how many modifiers are allowed, and one that speaks of
	// crafted modifiers: the engine applies that effect only as a rune.
	for _, line := range []string{"+1 Prefix Modifier allowed", "Can have 1 additional Crafted Modifier"} {
		it, err = e.ReadText(itemText(t, "ring_skull_whorl.txt") + "--------\n" + line + " (enchant)\n")
		if err != nil {
			t.Fatal(err)
		}
		if it.LimitsCertain || !slices.Equal(it.UnreadEffects, []string{line}) || it.Craftable() == nil || it.MaxCrafted != 1 {
			t.Errorf("%q enchant: certain %v unread %q crafted limit %d", line, it.LimitsCertain, it.UnreadEffects, it.MaxCrafted)
		}
	}

	// Serle's Triumph is applied, not refused: four suffixes, limits certain (the caller decides).
	it, err = e.ReadText(strings.Replace(itemText(t, "bow_plague_thunder.txt"),
		"Can have 1 additional Crafted Modifier (rune)", "+1 Suffix Modifier allowed (rune)", 1))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(it.Runes, []string{"serles-triumph"}) || it.MaxSuffixes != 4 || !it.LimitsCertain {
		t.Errorf("Serle's Triumph: runes %v suffix limit %d certain %v", it.Runes, it.MaxSuffixes, it.LimitsCertain)
	}
}

// TestReadRefusesRuneLinesItCannotRead: a rune line that is an effect the engine must know and cannot
// apply refuses the item, as a line that changes the modifier limits does. Forged by the Passion of
// Aldur is the known one: upstream counts it a conversion rune (cold and lightning modifiers become
// fire ones), and three of these crossbows hold two Crossbows/LocalFireDamage prefixes, so the
// exclusion tables would be wrong. The five crossbows are every corpus item that carries it
// (crossbows/008, 009, 010, 012 and 019). Ordinary runes — a stat, a Bonded: stat — are read.
func TestReadRefusesRuneLinesItCannotRead(t *testing.T) {
	const aldur = "Forged by the Passion of Aldur"
	want := "this item has an effect the advisor cannot read: " + aldur
	for _, f := range []string{"crossbow_chimeric_core.txt", "crossbow_grim_core.txt", "crossbow_blood_core.txt", "crossbow_dragon_core.txt", "crossbow_torment_core.txt"} {
		text := itemText(t, f)
		it, err := engine(t).ReadText(text)
		if err != nil {
			t.Fatal(err)
		}
		var refusal *RefusalError
		if !errors.As(it.Craftable(), &refusal) || !slices.Contains(refusal.Reasons, want) {
			t.Errorf("%s: Craftable %v; want the reason %q", f, it.Craftable(), want)
		}
		if !slices.Equal(it.UnreadEffects, []string{aldur}) || it.LimitsCertain {
			t.Errorf("%s: UnreadEffects %q, LimitsCertain %v", f, it.UnreadEffects, it.LimitsCertain)
		}
		// Without the line, its other runes are read.
		if f == "crossbow_chimeric_core.txt" {
			it, err := engine(t).ReadText(strings.Replace(text, aldur+" (rune)\n", "", 1))
			if err != nil {
				t.Fatal(err)
			}
			if err := it.Craftable(); err != nil || len(it.UnreadEffects) != 0 || !it.LimitsCertain {
				t.Errorf("%s without %q: Craftable %v, UnreadEffects %q", f, aldur, err, it.UnreadEffects)
			}
		}
	}
	text := itemText(t, "bow_plague_thunder.txt")
	for _, l := range []string{"18% increased Physical Damage (rune)", "Bonded: 20% increased effect of Fully Broken Armour (rune)"} {
		if !strings.Contains(text, l) {
			t.Fatalf("bow_plague_thunder.txt has no %q", l)
		}
	}
	it, err := engine(t).ReadText(text)
	if err != nil {
		t.Fatal(err)
	}
	if err := it.Craftable(); err != nil || len(it.UnreadEffects) != 0 || !it.LimitsCertain {
		t.Errorf("bow_plague_thunder.txt: Craftable %v, UnreadEffects %q", err, it.UnreadEffects)
	}
}

// TestReadHybridLinesInAnyOrder: the game prints a hybrid's lines in its own order, which is not
// always the data's ("+31 to Armour" first where the data starts with "#% increased Armour and Energy
// Shield"). A header group whose lines do not read as one modifier in the printed order is read by
// the header: the one modifier whose lines, in some order, are the group's, with every value in the
// header's tier. A number the data writes into the text ("5% increased Light Radius") is a number like
// any other.
func TestReadHybridLinesInAnyOrder(t *testing.T) {
	e := engine(t)
	pelt := itemText(t, "body_dread_pelt.txt") // the owner's body armour, copied in game
	it, err := e.ReadText(pelt)
	if err != nil {
		t.Fatal(err)
	}
	if err := it.Craftable(); err != nil {
		t.Fatalf("Dread Pelt: %v", err)
	}
	i := slices.IndexFunc(it.Mods, func(p Placed) bool { return p.Header == 1 })
	if i < 0 {
		t.Fatal("Dread Pelt: the first header is not read")
	}
	p := it.Mods[i]
	if p.ModID != "Body_Armours_str_int/LocalIncreasedArmourAndEnergyShieldAndBase" || p.Side != "prefix" || p.TierName != "Crusader's" || p.Tier != 3 ||
		!slices.Equal(p.Ranges, [][2]float64{{27, 32}, {24, 32}, {9, 10}}) ||
		!slices.Equal(p.Lines, []string{"+31 to Armour", "+9 to maximum Energy Shield", "32% increased Armour and Energy Shield"}) {
		t.Errorf("Dread Pelt's Crusader's reads as %+v", p)
	}
	if len(it.Prefixes()) != 3 || len(it.Suffixes()) != 1 {
		t.Errorf("Dread Pelt: %d prefixes, %d suffixes", len(it.Prefixes()), len(it.Suffixes()))
	}

	// "10% increased Mana Regeneration Rate / 5% increased Light Radius": the data's text is "5%
	// increased Light Radius\n#% increased Mana Regeneration Rate", its tiers [[5,5],…] to [[15,15],…].
	it, err = e.ReadText(corpusText(t, "rings/005"))
	if err != nil {
		t.Fatal(err)
	}
	if err := it.Craftable(); err != nil {
		t.Fatalf("Dusk Hold: %v", err)
	}
	i = slices.IndexFunc(it.Mods, func(p Placed) bool { return p.TierName == "of Warmth" })
	if i < 0 || it.Mods[i].Tier != 3 || it.Mods[i].Side != "suffix" || !strings.Contains(it.Mods[i].Text, "Light Radius") {
		t.Errorf("Dusk Hold's of Warmth: %+v", it.Mods)
	}

	// A value outside the header's tier is not read in any order, and the reason says the other order
	// was tried.
	it, err = e.ReadText(strings.Replace(pelt, "+31(24-32) to Armour", "+33(24-32) to Armour", 1))
	if err != nil {
		t.Fatal(err)
	}
	if it.Craftable() == nil || len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, "in another order") ||
		!strings.Contains(it.Unresolved[0].Reason, `does not fit tier "Crusader's"`) {
		t.Errorf("Armour 33 under Crusader's: unresolved %+v", it.Unresolved)
	}
	// Lines that no order makes one modifier stay unread, saying so.
	it, err = e.ReadText(strings.Replace(pelt, "+9(9-10) to maximum Energy Shield", "+9(9-10) to maximum Mana", 1))
	if err != nil {
		t.Fatal(err)
	}
	if it.Craftable() == nil || len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, "in no other order") {
		t.Errorf("a line of another modifier under Crusader's: unresolved %+v", it.Unresolved)
	}
}

// TestReadRefusesRuneLinesThatChangeTheAffixes: a rune line that speaks of prefixes, suffixes or affixes
// may change the limits the odds are counted for, whatever else it says.
func TestReadRefusesRuneLinesThatChangeTheAffixes(t *testing.T) {
	rift := itemText(t, "ring_rift_eye.txt")
	for _, line := range []string{"Has 1 additional Prefix", "+1 to maximum number of Prefixes", "Can have 2 Suffixes", "Items have 1 fewer Affix", "Gain 1 Desecrated Prefix"} {
		text := strings.Replace(rift, "Item Level: 70\n--------\n", "Item Level: 70\n--------\n"+line+" (rune)\n--------\n", 1)
		it, err := engine(t).ReadText(text)
		if err != nil {
			t.Fatal(err)
		}
		if it.Craftable() == nil || !slices.Equal(it.UnreadEffects, []string{line}) {
			t.Errorf("%q (rune): Craftable %v, UnreadEffects %q", line, it.Craftable(), it.UnreadEffects)
		}
	}
	// As a modifier line under a header: no modifier of the data speaks of prefixes or suffixes, so the
	// group is not read.
	it, err := engine(t).ReadText(strings.Replace(rift, "+46(35-54) to maximum Mana", "Has 1 additional Prefix", 1))
	if err != nil {
		t.Fatal(err)
	}
	if it.Craftable() == nil || len(it.Unresolved) != 1 || !slices.Equal(it.Unresolved[0].Lines, []string{"Has 1 additional Prefix"}) {
		t.Errorf("a modifier line that adds a prefix: Craftable %v, Unresolved %+v", it.Craftable(), it.Unresolved)
	}
}

// TestReadClassKnown: ClassKnown says whether the data has a base of the item's class, so the
// advisor can tell "this base is not in the data" from "this kind of item is not craftable".
func TestReadClassKnown(t *testing.T) {
	e := engine(t)
	for _, tc := range []struct {
		file string
		base bool
		want bool
	}{
		{"ring_dire_nail.txt", true, true},
		{"sceptre_hate_star.txt", false, true}, // Sceptres are in the data; this base is not
		{"waystone_tier1.txt", false, false},
	} {
		it, err := e.ReadText(itemText(t, tc.file))
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		if (it.BaseID != "") != tc.base || it.ClassKnown != tc.want {
			t.Errorf("%s: BaseID %q, ClassKnown %v; want a base %v, ClassKnown %v", tc.file, it.BaseID, it.ClassKnown, tc.base, tc.want)
		}
	}
	// The game's "Shields" are the data's Tower Shields, Targes and Crest Shields.
	shield := strings.Replace(itemText(t, "sceptre_hate_star.txt"), "Item Class: Sceptres", "Item Class: Shields", 1)
	it, err := e.ReadText(shield)
	if err != nil {
		t.Fatal(err)
	}
	if !it.ClassKnown {
		t.Error("Shields: ClassKnown false")
	}
}

// Check both line orders.
const (
	shiningBow = "Item Class: Bows\nRarity: Rare\nDread Rain\nFanatic Bow\n--------\nRequires: Level 79, 163 Dex\n--------\nItem Level: 10\n--------\n" +
		"{ Suffix Modifier \"of Shining\" (Tier: 3) }\n"
	alloyWand = "Item Class: Wands\nRarity: Rare\nHorror Spire\nDueling Wand\n--------\nRequires: Level 61, 108 Int\n--------\nItem Level: 82\n--------\n" +
		"{ Crafted Prefix Modifier \"Mystic\" (Tier: 1) — Mana, Caster, Gem }\n"
)

// bolt is the Chimeric Core crossbow at item level 80→82, without its Aldur rune, with "Loads an
// additional bolt" under header in place of its "of the Talented" suffix.
func bolt(t *testing.T, header string) string {
	t.Helper()
	text := itemText(t, "crossbow_chimeric_core.txt")
	for _, r := range [][2]string{
		{"Item Level: 80\n", "Item Level: 82\n"},
		{"Forged by the Passion of Aldur (rune)\n", ""},
		{"{ Suffix Modifier \"of the Talented\" (Tier: 3) }\n25% reduced Attribute Requirements\n", header + "\nLoads an additional bolt\n"},
	} {
		if !strings.Contains(text, r[0]) {
			t.Fatalf("crossbow_chimeric_core.txt has no %q", r[0])
		}
		text = strings.Replace(text, r[0], r[1], 1)
	}
	return text
}

// TestReadChecksTheRollAgainstTheHeadersTier: every value must lie in the range the header's tier gives
// its line, and a number the data's text writes without a range must be printed as written — in the
// printed order and in any other, also where the engine's own fit does not look (one rollable tier, a
// text with more numbers than ranges).
func TestReadChecksTheRollAgainstTheHeadersTier(t *testing.T) {
	e := engine(t)
	for _, tc := range []struct {
		name, text string
		read       bool
		reason     string
	}{
		// Item level 10: only "of Shining" (level 8) can roll, so the engine checks nothing.
		{"of Shining, game order", shiningBow + "+56(41-60) to Accuracy Rating\n15% increased Light Radius\n", false, `does not fit tier "of Shining"`},
		{"of Shining, data order", shiningBow + "15% increased Light Radius\n+56(41-60) to Accuracy Rating\n", false, `does not fit tier "of Shining"`},
		{"of Shining in range, game order", shiningBow + "+16(10-20) to Accuracy Rating\n5% increased Light Radius\n", true, ""},
		// The alloy's text is "+# to maximum Mana\n+1 to Level of all Spell Skills", with one range.
		{"alloy, game order", alloyWand + "+3 to Level of all Spell Skills\n+999(142-188) to maximum Mana\n", false, `does not fit tier "Mystic"`},
		{"alloy, data order", alloyWand + "+999(142-188) to maximum Mana\n+3 to Level of all Spell Skills\n", false, `does not fit tier "Mystic"`},
		{"alloy, wrong fixed number only", alloyWand + "+170(142-188) to maximum Mana\n+3 to Level of all Spell Skills\n", false, `does not fit tier "Mystic"`},
		{"alloy in range, game order", alloyWand + "+1 to Level of all Spell Skills\n+170(142-188) to maximum Mana\n", true, ""},
		// A text with no number says "an": one. Item level 82, where both tiers can roll.
		{"an additional bolt, of Shelling", bolt(t, `{ Suffix Modifier "of Shelling" (Tier: 2) }`), true, ""},
		{"an additional bolt, of Bursting", bolt(t, `{ Suffix Modifier "of Bursting" (Tier: 1) }`), false, `does not fit tier "of Bursting"`},
		{"Dread Pelt", itemText(t, "body_dread_pelt.txt"), true, ""},
	} {
		it, err := e.ReadText(tc.text)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.read {
			if err := it.Craftable(); err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		if it.Craftable() == nil || len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, tc.reason) {
			t.Errorf("%s: Craftable %v, unresolved %+v; want the reason %q", tc.name, it.Craftable(), it.Unresolved, tc.reason)
		}
	}
}

// fallbackEngine is a fresh engine whose ring pool holds made-up prefixes with three-line texts, so the
// fallback's several-readings rules can be tried (no 1.0 base pool has two modifiers whose lines are
// permutations of each other).
func fallbackEngine(t *testing.T, mods map[string]string) *Engine {
	t.Helper()
	src := `(function () {
		var base = DATA.bases.get('Rings');
		function add(id, text) {
			DATA.mods.set(id, { id: id, type: 'prefix', source: 'normal', family: id, families: [id], text: text,
				tiers: [{ name: 'Testing', ilvl: 1, weight: 100, ranges: [[1, 9], [1, 9], [1, 9]] }] });
			base.pools.normal.prefixes.push(id);
		}
`
	ids := make([]string, 0, len(mods))
	for id := range mods {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		src += "\t\tadd('" + id + "', '" + strings.ReplaceAll(mods[id], "\n", `\n`) + "');\n"
	}
	return engineWith(t, src+"\t})();")
}

// TestReadByHeaderRefusesSeveralReadings: when other orders of a group's lines read as more than one
// modifier, or one order reads as several, the group is ambiguous and the item refused, whatever
// another order reads.
func TestReadByHeaderRefusesSeveralReadings(t *testing.T) {
	const abc, cba = "+# to Alpha Test\n+# to Beta Test\n+# to Gamma Test", "+# to Gamma Test\n+# to Beta Test\n+# to Alpha Test"
	group := "{ Prefix Modifier \"Testing\" (Tier: 1) }\n+5 to Beta Test\n+5 to Alpha Test\n+5 to Gamma Test"
	text := strings.Replace(itemText(t, "ring_rift_eye.txt"), "{ Prefix Modifier \"Teal\" (Tier: 9) }\n+46(35-54) to maximum Mana", group, 1)
	for _, tc := range []struct {
		name string
		mods map[string]string
		want []string
	}{
		{"two orders, two modifiers", map[string]string{"Test/ABC": abc, "Test/CBA": cba}, []string{"Test/ABC", "Test/CBA"}},
		{"one order ambiguous, another placed", map[string]string{"Test/ABC": abc, "Test/ABC2": abc, "Test/CBA": cba}, []string{"Test/ABC", "Test/ABC2", "Test/CBA"}},
		{"one modifier", map[string]string{"Test/ABC": abc}, nil},
	} {
		it, err := fallbackEngine(t, tc.mods).ReadText(text)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.want == nil {
			if err := it.Craftable(); err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		var got []string
		for _, a := range it.Ambiguous {
			for _, c := range a.Candidates {
				got = append(got, c.ModID)
			}
		}
		slices.Sort(got)
		if it.Craftable() == nil || len(it.Ambiguous) != 1 || !slices.Equal(got, tc.want) {
			t.Errorf("%s: Craftable %v, ambiguous candidates %q; want %q", tc.name, it.Craftable(), got, tc.want)
		}
	}
}

// TestReadByHeaderKeepsTheHeadersSideAndTier: a group read in another order is held to its header as
// in the printed order: the Dread Pelt's hybrid under a Suffix header, or under another tier's name,
// is not read.
func TestReadByHeaderKeepsTheHeadersSideAndTier(t *testing.T) {
	pelt := itemText(t, "body_dread_pelt.txt")
	header := `{ Prefix Modifier "Crusader's" (Tier: 3) — Armour, Energy Shield }`
	for _, tc := range []struct{ header, reason string }{
		{`{ Suffix Modifier "Crusader's" (Tier: 3) — Armour, Energy Shield }`, "no suffix reads these lines"},
		{`{ Prefix Modifier "Knight's" (Tier: 3) — Armour, Energy Shield }`, `no prefix with a tier named "Knight's"`},
	} {
		it, err := engine(t).ReadText(strings.Replace(pelt, header, tc.header, 1))
		if err != nil {
			t.Fatal(err)
		}
		if it.Craftable() == nil || len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, tc.reason) {
			t.Errorf("%s: Craftable %v, unresolved %+v; want %q", tc.header, it.Craftable(), it.Unresolved, tc.reason)
		}
	}
}

// TestReadIgnoresRuneLinesThatDoNotCraft: a rune line takes no part in crafting unless it is one of the
// effects the engine must know (limits, pools, Aldur's conversions); any other rune line — with a
// number or without — is not a reason to refuse the item.
func TestReadIgnoresRuneLinesThatDoNotCraft(t *testing.T) {
	text := itemText(t, "bow_plague_thunder.txt")
	for _, line := range []string{"Bow Attacks fire an additional Arrow", "Socket-bound", "Gain 30 Mana per enemy killed"} {
		it, err := engine(t).ReadText(strings.Replace(text, "18% increased Physical Damage (rune)\n", "18% increased Physical Damage (rune)\n"+line+" (rune)\n", 1))
		if err != nil {
			t.Fatal(err)
		}
		if err := it.Craftable(); err != nil || len(it.UnreadEffects) != 0 {
			t.Errorf("%q (rune): Craftable %v, UnreadEffects %q", line, err, it.UnreadEffects)
		}
	}
	// The corrupted bow that carries it is refused for its corruption alone.
	it, err := engine(t).ReadText(itemText(t, "bow_corrupted_oblivion_branch.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(it.UnreadEffects) != 0 || !slices.ContainsFunc(it.Problems, func(p string) bool { return strings.Contains(p, "Corrupted") }) {
		t.Errorf("bow_corrupted_oblivion_branch: UnreadEffects %q, Problems %q", it.UnreadEffects, it.Problems)
	}
}

// TestEveryTiersOwnRollFitsIt: the roll check refuses no tier of the data on its own — every tier's
// rolls at both ends of its ranges, with the text's other numbers as written, fit it — except "of
// Bursting" (two bolts), whose roll the data's text ("Loads an additional bolt") cannot print.
func TestEveryTiersOwnRollFitsIt(t *testing.T) {
	got, err := engine(t).evalForTest(`(function () {
		var out = new Set();
		DATA.mods.forEach(function (m) {
			var tokens = (m.text || '').match(NUMBER) || [];
			var open = function (tok) { return tok.replace(/^[+-]/, '') === '#'; };
			m.tiers.forEach(function (t) {
				[0, 1].forEach(function (end) {
					var at = function (r) { return Math.max.apply(null, r) <= 0 && Math.min.apply(null, r) < 0 ? Math.abs(r[end]) : r[end]; };
					var k = 0;
					var values = t.ranges.length === tokens.length ? t.ranges.map(at)
						: tokens.map(function (tok) { return open(tok) && k < t.ranges.length ? at(t.ranges[k++]) : Number(tok); });
					if (!rollFits(m, t, values)) out.add(m.id + ' ' + t.name);
				});
			});
		});
		return JSON.stringify(Array.from(out));
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `["Crossbows/AdditionalAmmo of Bursting"]`; got != want {
		t.Errorf("tiers whose own roll does not fit: %s; want %s", got, want)
	}
}

// qualityRing is an advanced Topaz Ring at item level 82 with a catalyst's quality line (none when
// quality is ""), its lightning prefix printed as lightning, and a rarity prefix and an all-resistance
// suffix; tags false drops the headers' tags, as a converted trade listing has none.
func qualityRing(quality, lightning, rarity, allRes string, tags bool) string {
	var b strings.Builder
	b.WriteString("Item Class: Rings\nRarity: Rare\nSoul Finger\nTopaz Ring\n--------\n")
	if quality != "" {
		b.WriteString(quality + "\n--------\n")
	}
	b.WriteString("Requires: Level 60\n--------\nItem Level: 82\n--------\n{ Implicit Modifier }\n+33(20-30)% to Lightning Resistance\n--------\n")
	tag := func(s string) string {
		if !tags {
			return ""
		}
		return " — " + s
	}
	b.WriteString(`{ Prefix Modifier "Discharging" (Tier: 2)` + tag("Damage, Elemental, Lightning, Attack") + " }\n" + lightning + "\n")
	b.WriteString(rarity + "\n")
	b.WriteString(`{ Suffix Modifier "of the Kaleidoscope" (Tier: 3)` + tag("Elemental, Fire, Cold, Lightning, Resistance") + " }\n" + allRes + "\n")
	return b.String()
}

const (
	lightning20 = "Quality (Lightning Modifiers): +20% (augmented)"
	attack20    = "Quality (Attack Modifiers): +20% (augmented)"
	discharging = "Adds 3(1-3) to 60(48-59) Lightning damage to Attacks"
	collectors  = "{ Prefix Modifier \"Collector's\" (Tier: 2) }\n14(12-15)% increased Rarity of Items found"
	kaleido     = "+12(9-11)% to all Elemental Resistances"
	kaleidoIn   = "+10(9-11)% to all Elemental Resistances"
)

// TestReadCatalystQualityScalesTheRollCheck: a catalyst's quality multiplies the values of the
// modifiers that carry its tag by 1 + q/100, and the copy prints the value after quality beside the
// range before it ("Adds 3(1-3) to 60(48-59)"). Such a modifier's roll fits a tier when every value
// lies in [floor(lo × f), ceil(hi × f)]; any other modifier is checked as without quality. At 20 %,
// Discharging's [1,3] and [48,59] become [1,4] and [57,71]; the Kaleidoscope's [9,11] becomes
// [10,14] (the data tags all-resistance modifiers "lightning", not "attack"); Collector's (rarity,
// tag "drop") stays [12,15].
func TestReadCatalystQualityScalesTheRollCheck(t *testing.T) {
	e := engine(t)
	for _, tc := range []struct {
		name, text string
		reason     string // "" when the item reads
		scaled     map[string]bool
	}{
		{"Lightning 20 %", qualityRing(lightning20, discharging, collectors, kaleido, true), "",
			map[string]bool{"Rings/LightningDamage": true, "Rings/ItemFoundRarityIncreasePrefix": false, "Rings/AllResistances": true}},
		{"Lightning 20 %, no tags in the headers", qualityRing(lightning20, discharging, collectors, kaleido, false), "",
			map[string]bool{"Rings/LightningDamage": true, "Rings/ItemFoundRarityIncreasePrefix": false, "Rings/AllResistances": true}},
		{"72: one above ceil(59 × 1.2)", qualityRing(lightning20, "Adds 3(1-3) to 72(48-59) Lightning damage to Attacks", collectors, kaleido, true),
			`does not fit tier "Discharging"`, nil},
		{"56: one below floor(48 × 1.2)", qualityRing(lightning20, "Adds 3(1-3) to 56(48-59) Lightning damage to Attacks", collectors, kaleido, true),
			`does not fit tier "Discharging"`, nil},
		{"5: one above ceil(3 × 1.2)", qualityRing(lightning20, "Adds 5(1-3) to 60(48-59) Lightning damage to Attacks", collectors, kaleido, true),
			`does not fit tier "Discharging"`, nil},
		{"rarity without the tag, above its range", qualityRing(lightning20, discharging, strings.Replace(collectors, "14(12-15)", "16(12-15)", 1), kaleido, true),
			`does not fit tier "Collector's"`, nil},
		{"all resistances under Attack quality", qualityRing(attack20, discharging, collectors, kaleido, false),
			`does not fit tier "of the Kaleidoscope"`, nil},
		{"Attack 20 %, in range", qualityRing(attack20, discharging, collectors, kaleidoIn, false), "",
			map[string]bool{"Rings/LightningDamage": true, "Rings/ItemFoundRarityIncreasePrefix": false, "Rings/AllResistances": false}},
		// The bounds: floor(48 × 1.2) = 57 and ceil(11 × 1.2) = 14 (13.2 rounded up, not to nearest).
		{"57 and 14: the scaled bounds themselves", qualityRing(lightning20, "Adds 3(1-3) to 57(48-59) Lightning damage to Attacks", collectors,
			"+14(9-11)% to all Elemental Resistances", true), "",
			map[string]bool{"Rings/LightningDamage": true, "Rings/ItemFoundRarityIncreasePrefix": false, "Rings/AllResistances": true}},
		// The header's tags are the game's word and come first: a (made-up) Lightning tag on the rarity
		// prefix's header scales it, where the data's tag ("drop") would not.
		{"the header's tags win", qualityRing(lightning20, discharging, strings.Replace(strings.Replace(collectors, "(Tier: 2) }", "(Tier: 2) — Lightning }", 1), "14(12-15)", "16(12-15)", 1), kaleido, true), "",
			map[string]bool{"Rings/LightningDamage": true, "Rings/ItemFoundRarityIncreasePrefix": true, "Rings/AllResistances": true}},
		{"no quality: 60 is outside Discharging", qualityRing("", discharging, collectors, kaleidoIn, true), `does not fit tier "Discharging"`, nil},
		{"no quality, in range", qualityRing("", "Adds 3(1-3) to 59(48-59) Lightning damage to Attacks", collectors, kaleidoIn, true), "",
			map[string]bool{"Rings/LightningDamage": false, "Rings/ItemFoundRarityIncreasePrefix": false, "Rings/AllResistances": false}},
	} {
		it, err := e.ReadText(tc.text)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.reason != "" {
			if it.Craftable() == nil || len(it.Unresolved) != 1 || !strings.Contains(it.Unresolved[0].Reason, tc.reason) {
				t.Errorf("%s: Craftable %v, unresolved %+v; want the reason %q", tc.name, it.Craftable(), it.Unresolved, tc.reason)
			}
			continue
		}
		if err := it.Craftable(); err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		got := map[string]bool{}
		for _, p := range it.Mods {
			got[p.ModID] = p.Scaled
		}
		for id, want := range tc.scaled {
			if s, ok := got[id]; !ok || s != want {
				t.Errorf("%s: %s read %v, Scaled %v; want Scaled %v", tc.name, id, ok, s, want)
			}
		}
		if p := it.Mods[0]; p.ModID != "Rings/LightningDamage" || p.TierName != "Discharging" || p.Tier != 2 {
			t.Errorf("%s: the lightning prefix reads as %s %q (%d)", tc.name, p.ModID, p.TierName, p.Tier)
		}
	}
	it, err := e.ReadText(qualityRing(lightning20, discharging, collectors, kaleido, true))
	if err != nil {
		t.Fatal(err)
	}
	if it.CatalystType != "Lightning" || it.CatalystQuality != 20 {
		t.Errorf("CatalystType %q, CatalystQuality %d; want Lightning, 20", it.CatalystType, it.CatalystQuality)
	}
}

// TestReadPlainCopyWithCatalystQuality: on a plain copy the tier is found by the value, against the
// same scaled interval; when two tiers fit, the line is ambiguous. At 20 %: Shocking [1,2], [41,47] →
// [1,3], [49,57]; Discharging [1,3], [48,59] → [1,4], [57,71]; Electrocuting [1,4], [60,71] → [1,5],
// [72,86]. "Adds 3 to 60" is Discharging's alone; "Adds 2 to 57" is Shocking's and Discharging's.
func TestReadPlainCopyWithCatalystQuality(t *testing.T) {
	plain := func(line string) string {
		return "Item Class: Rings\nRarity: Rare\nSoul Finger\nTopaz Ring\n--------\n" + lightning20 +
			"\n--------\nRequires: Level 60\n--------\nItem Level: 82\n--------\n+33% to Lightning Resistance (implicit)\n--------\n" + line + "\n"
	}
	e := engine(t)
	it, err := e.ReadText(plain("Adds 3 to 60 Lightning damage to Attacks"))
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Mods) != 1 || it.Mods[0].ModID != "Rings/LightningDamage" || it.Mods[0].TierName != "Discharging" || !it.Mods[0].Scaled {
		t.Errorf("Adds 3 to 60: Mods %+v, Ambiguous %+v, Unresolved %+v; want Discharging, scaled", it.Mods, it.Ambiguous, it.Unresolved)
	}
	it, err = e.ReadText(plain("Adds 2 to 57 Lightning damage to Attacks"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	if len(it.Ambiguous) == 1 {
		for _, c := range it.Ambiguous[0].Candidates {
			names = append(names, c.TierName)
		}
	}
	if len(it.Mods) != 0 || len(it.Ambiguous) != 1 || it.Ambiguous[0].Kind != "tier" || strings.Join(names, ",") != "Shocking,Discharging" {
		t.Errorf("Adds 2 to 57: Mods %+v, Ambiguous %+v; want a tier ambiguity, Shocking or Discharging", it.Mods, it.Ambiguous)
	}
	// At item level 5 only Humming can roll ([1,1], [4,6]: [1,2], [4,8] at 20 %). The one rollable
	// tier is checked, not taken for granted as upstream's tiersFitting does: "Adds 1 to 3" is not
	// Humming, "Adds 1 to 4" is.
	low := func(line string) string {
		return strings.Replace(plain(line), "Item Level: 82", "Item Level: 5", 1)
	}
	it, err = e.ReadText(low("Adds 1 to 3 Lightning damage to Attacks"))
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Mods) != 0 || len(it.Ambiguous) != 0 || len(it.Unresolved) != 1 {
		t.Errorf("Adds 1 to 3 at item level 5: Mods %+v, Ambiguous %+v, Unresolved %+v; want it unread", it.Mods, it.Ambiguous, it.Unresolved)
	}
	it, err = e.ReadText(low("Adds 1 to 4 Lightning damage to Attacks"))
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Mods) != 1 || it.Mods[0].TierName != "Humming" || !it.Mods[0].Scaled {
		t.Errorf("Adds 1 to 4 at item level 5: Mods %+v, Ambiguous %+v, Unresolved %+v; want Humming, scaled", it.Mods, it.Ambiguous, it.Unresolved)
	}
}

// TestReadCatalystTagsOfAnEssenceModifier: the data gives Rings/Essence_LightningResistance no tags,
// so a catalyst's quality applies to it by the tags of the ring's ordinary modifier with the same text
// (Rings/LightningResistance: "lightning", …). Greater Essence of Grounding is [31,35]: [37,42] at
// 20 %, so +38 reads under Lightning quality and not under Attack quality.
func TestReadCatalystTagsOfAnEssenceModifier(t *testing.T) {
	const grounding = "{ Crafted Suffix Modifier \"of the Maelstrom\" (Tier: 3) }\n+38(31-35)% to Lightning Resistance\n"
	e := engine(t)
	it, err := e.ReadText(qualityRing(lightning20, discharging, collectors, kaleido, false) + grounding)
	if err != nil {
		t.Fatal(err)
	}
	if err := it.Craftable(); err != nil {
		t.Fatalf("Lightning 20 %%: %v", err)
	}
	last := it.Mods[len(it.Mods)-1]
	if last.ModID != "Rings/Essence_LightningResistance" || last.Essence != "Greater Essence of Grounding" || !last.Scaled {
		t.Errorf("Lightning 20 %%: the crafted suffix reads as %s (%s), Scaled %v", last.ModID, last.Essence, last.Scaled)
	}
	it, err = e.ReadText(qualityRing(attack20, discharging, collectors, kaleidoIn, false) + grounding)
	if err != nil {
		t.Fatal(err)
	}
	if it.Craftable() == nil || len(it.Unresolved) != 1 || it.Unresolved[0].Lines[0] != "+38% to Lightning Resistance" {
		t.Errorf("Attack 20 %%: Craftable %v, unresolved %+v; want the crafted suffix unread", it.Craftable(), it.Unresolved)
	}
}

// TestCatalystRules: a number the data's text writes without a range is scaled like a range (the
// Celestial Alloy's "+1 to Level of all Spell Skills" may print +1 or +2 at 20 %, not +3); a tag
// matches the catalyst's type whatever its case, with "_" as a space and without a trailing "s".
// Bounds are rounded at the modifier's precision, the most decimals among its tiers' bounds: Life
// Regeneration's of Immortality, [29.1, 33] at 20 %, is [34.9, 39.6] (not [34.9, 40]), so 34.9 is
// not also of Resurgence's ([23.1, 29] → [27.7, 34.8]); the ring's Leech of the Remora, [7, 7.9], is
// [8.4, 9.5] (not [8, 9.5]). A data tag ending in "_mod" (the desecrated modifiers' boss tags) is no
// tag: the twin's tags decide, and with no twin (every ring and amulet desecrated modifier) none do.
func TestCatalystRules(t *testing.T) {
	e := engine(t)
	const regen = `modOf('Amulets/LifeRegeneration')`
	const immortality = regen + `.tiers.find((t) => t.name === 'of Immortality')`
	const remora = `modOf('Rings/LifeLeechPermyriad'), modOf('Rings/LifeLeechPermyriad').tiers.find((t) => t.name === 'of the Remora')`
	const staff = `DATA.bases.get('Staves'), {}, 'Staves/Desecrated_SpellsFire2AdditionalProjectileChance'`
	const ulaman = `DATA.bases.get('Rings'), {}, 'Rings/Desecrated_LightningAndChaosDamageResistance'`
	for _, tc := range []struct{ expr, want string }{
		{`rollFits(` + regen + `, ` + immortality + `, [39.6], 20)`, "true"},
		{`rollFits(` + regen + `, ` + immortality + `, [39.7], 20)`, "false"},
		{`rollFits(` + regen + `, ` + immortality + `, [34.9], 20)`, "true"},
		{`rollFits(` + regen + `, ` + immortality + `, [34.8], 20)`, "false"},
		{`JSON.stringify(tierFitQ(` + regen + `, [34.9], 82, 20).names)`, `["of Immortality"]`},
		{`JSON.stringify(tierFitQ(` + regen + `, [34.8], 82, 20).names)`, `["of Resurgence"]`},
		{`rollFits(` + remora + `, [8.3], 20)`, "false"},
		{`rollFits(` + remora + `, [8.4], 20)`, "true"},
		{`rollFits(` + remora + `, [9.5], 20)`, "true"},
		{`rollFits(` + remora + `, [9.6], 20)`, "false"},
		{`JSON.stringify(catalystTags(` + staff + `))`, `["caster"]`},
		{`qualityOf(` + staff + `, { type: 'Caster', quality: 20 })`, "20"},
		{`JSON.stringify(catalystTags(` + ulaman + `))`, `[]`},
		{`qualityOf(` + ulaman + `, { type: 'Lightning', quality: 20 })`, "0"},
		{`rollFits(modOf('Wands/PerfectEssence_IncreasedMana'), modOf('Wands/PerfectEssence_IncreasedMana').tiers[0], [200, 1], 20)`, "true"},
		{`rollFits(modOf('Wands/PerfectEssence_IncreasedMana'), modOf('Wands/PerfectEssence_IncreasedMana').tiers[0], [200, 2], 20)`, "true"},
		{`rollFits(modOf('Wands/PerfectEssence_IncreasedMana'), modOf('Wands/PerfectEssence_IncreasedMana').tiers[0], [200, 3], 20)`, "false"},
		{`rollFits(modOf('Wands/PerfectEssence_IncreasedMana'), modOf('Wands/PerfectEssence_IncreasedMana').tiers[0], [227, 1], 20)`, "false"},
		{`rollFits(modOf('Wands/PerfectEssence_IncreasedMana'), modOf('Wands/PerfectEssence_IncreasedMana').tiers[0], [200, 1], 0)`, "false"},
		{`qualityOf(DATA.bases.get('Rings'), { tags: ['Defences'] }, 'Rings/LightningDamage', { type: 'Defence', quality: 20 })`, "20"},
		{`qualityOf(DATA.bases.get('Rings'), { tags: ['Energy Shield'] }, 'Rings/LightningDamage', { type: 'energy_shield', quality: 7 })`, "7"},
		{`qualityOf(DATA.bases.get('Rings'), {}, 'Rings/LightningDamage', { type: 'LIGHTNING', quality: 20 })`, "20"},
		{`qualityOf(DATA.bases.get('Rings'), {}, 'Rings/LightningDamage', { type: 'Elemental Damage', quality: 20 })`, "20"},
		{`qualityOf(DATA.bases.get('Rings'), {}, 'Rings/LightningDamage', { type: 'Damage Over Time', quality: 20 })`, "0"},
		{`qualityOf(DATA.bases.get('Rings'), {}, 'Rings/PerfectEssence_EssenceAbyss', { type: 'Lightning', quality: 20 })`, "0"},
	} {
		got, err := e.evalForTest(tc.expr)
		if err != nil || got != tc.want {
			t.Errorf("%s = %s (%v); want %s", tc.expr, got, err, tc.want)
		}
	}
}
