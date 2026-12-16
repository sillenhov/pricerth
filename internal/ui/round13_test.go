package ui

import (
	"errors"
	"reflect"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// The pricing's new facts (sockets above the class maximum, tablet uses, gem sockets,
// "Exceptional", the clearly-better-listing bound, the base type the trade site does not know).

// The band's comma list: the sockets only when above the class maximum, a
// tablet's uses, a gem's support sockets next to its level, "exceptional".
func TestBandFactsRound13(t *testing.T) {
	tablet := func(uses string) *parser.Item {
		return &parser.Item{Class: "Tablet", Rarity: parser.RarityRare, Name: "Planar Challenge",
			BaseType: "Delirium Precursor Tablet", ItemLevel: 84,
			Mods: []parser.Mod{{Text: "Adds Delirium to a Map\n" + uses, Type: parser.ModImplicit}}}
	}
	tests := []struct {
		name string
		it   *parser.Item
		want string
	}{
		{"body armour, 3 sockets", &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, Name: "Dread Pelt",
			BaseType: "Wolfskin Mantle", ItemLevel: 82, Quality: 23, Corrupted: true, RuneSockets: 3},
			"Wolfskin Mantle, level 82, 23% quality, 3 sockets, corrupted"},
		{"body armour, 2 sockets (its maximum)", &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, Name: "Dread Pelt",
			BaseType: "Wolfskin Mantle", ItemLevel: 82, RuneSockets: 2},
			"Wolfskin Mantle, level 82"},
		{"helmet, 2 sockets (one above)", &parser.Item{Class: "Helmets", Rarity: parser.RarityRare, Name: "Grim Visage",
			BaseType: "Soldier Greathelm", ItemLevel: 80, RuneSockets: 2},
			"Soldier Greathelm, level 80, 2 sockets"},
		{"ring: no sockets fact", &parser.Item{Class: "Rings", Rarity: parser.RarityRare, Name: "Skull Whorl",
			BaseType: "Topaz Ring", ItemLevel: 75},
			"Topaz Ring, level 75"},
		{"tablet, 10 uses", tablet("10 uses remaining"), "Delirium Precursor Tablet, level 84, 10 uses"},
		{"tablet, 1 use", tablet("1 use remaining"), "Delirium Precursor Tablet, level 84, 1 use"},
		{"gem, 5 sockets", &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Lightning Arrow",
			GemLevel: 20, Quality: 20, Corrupted: true, GemSockets: 5},
			"level 20, 5 sockets, 20% quality, corrupted"},
		{"gem, 1 socket", &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Lightning Arrow",
			GemLevel: 18, GemSockets: 1},
			"level 18, 1 socket"},
		{"gem, no sockets", &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Lightning Arrow",
			GemLevel: 20},
			"level 20"},
		{"exceptional", &parser.Item{Class: "Body Armours", Rarity: parser.RarityNormal, BaseType: "Wolfskin Mantle",
			ItemLevel: 82, RuneSockets: 3, Exceptional: true},
			"level 82, 3 sockets, exceptional"},
		{"exceptional, unidentified", &parser.Item{Class: "Gloves", Rarity: parser.RarityRare, BaseType: "Ringmail Gauntlets",
			ItemLevel: 81, Quality: 25, Exceptional: true, Unidentified: true},
			"level 81, 25% quality, exceptional, unidentified"},
	}
	for _, tt := range tests {
		vm := newViewModel(tt.it, "")
		if got := vm.band().text(); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

// The Sockets and Uses remaining rows: whole numbers, coloured by the
// backend's kind (more is better), first in the property block, next to
// the item level and quality on the info line.
func TestTooltipSocketsAndUses(t *testing.T) {
	sockets := price.Comparison{
		Props: []price.PropDiff{
			{Name: "Item Level", Mine: 82, Theirs: 80, Kind: price.DiffWorse},
			{Name: "Quality", Mine: 23, Theirs: 20, Kind: price.DiffWorse},
			{Name: "Armour", Mine: 640, Theirs: 640, Kind: price.DiffSame},
			{Name: "Energy Shield", Mine: 180, Theirs: 180, Kind: price.DiffSame},
			{Name: "Sockets", Mine: 3, Theirs: 2, Kind: price.DiffWorse},
		},
		Mods: []price.ModDiff{{Mine: m("+209 to maximum Life", 209), Theirs: m("+209 to maximum Life", 209), Kind: price.DiffSame}},
	}
	v := buildTooltip(peltEntry, peltMine, sockets, true, price.UnitDivine, testRates, testNow)
	want := []string{
		"Sockets | 3 | 2 | lower",
		"Armour | 640 | 640 | equal",
		"Energy Shield | 180 | 180 | equal",
		"Maximum Life | 209 | 209 | equal",
	}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("sockets rows:\n got %q\nwant %q", got, want)
	}

	// More sockets is better; a listing with sockets the user's item lacks.
	more := price.Comparison{Props: []price.PropDiff{
		{Name: "Armour", Mine: 640, Theirs: 700, Kind: price.DiffBetter},
		{Name: "Sockets", Mine: 2, Theirs: 3, Kind: price.DiffBetter},
	}}
	v = buildTooltip(peltEntry, peltMine, more, true, price.UnitDivine, testRates, testNow)
	want = []string{"Sockets | 2 | 3 | higher", "Armour | 640 | 700 | higher"}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("more sockets:\n got %q\nwant %q", got, want)
	}

	// A tablet: the Uses remaining row first; the implicit that holds the uses is not a second
	// row of the same number. The backend marks the implicit InProps (and trash).
	implicit := func(uses string, v float64) *price.ItemMod {
		return &price.ItemMod{Text: "Adds Delirium to a Map\n" + uses, Domain: "implicit", Value: v, InProps: true,
			Role: modvalue.Trash}
	}
	tab := price.Comparison{
		Props: []price.PropDiff{
			{Name: "Item Level", Mine: 84, Theirs: 82, Kind: price.DiffWorse},
			{Name: "Uses remaining", Mine: 10, Theirs: 3, Kind: price.DiffWorse},
		},
		Mods: []price.ModDiff{
			{Mine: implicit("10 uses remaining", 10), Theirs: implicit("3 uses remaining", 3), Kind: price.DiffWorse},
			{Mine: m("12% increased Quantity of Items found in your Maps", 12),
				Theirs: m("12% increased Quantity of Items found in your Maps", 12), Kind: price.DiffSame},
		},
	}
	v = buildTooltip(peltEntry, peltMine, tab, true, price.UnitDivine, testRates, testNow)
	want = []string{
		"Uses remaining | 10 | 3 | lower",
		"Quantity of Items found in your Maps | 12% | 12% | equal",
	}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("tablet rows:\n got %q\nwant %q", got, want)
	}
	// More uses is better; the row heads any other property.
	tab.Props = []price.PropDiff{{Name: "Item Level", Mine: 84, Theirs: 82, Kind: price.DiffWorse},
		{Name: "Map Tier", Mine: 1, Theirs: 1, Kind: price.DiffSame},
		{Name: "Uses remaining", Mine: 7, Theirs: 10, Kind: price.DiffBetter}}
	v = buildTooltip(peltEntry, peltMine, tab, true, price.UnitDivine, testRates, testNow)
	if got := rowsText(v.Rows); len(got) < 2 || got[0] != "Uses remaining | 7 | 10 | higher" || got[1] != "Map Tier | 1 | 1 | equal" {
		t.Errorf("more uses: %q", got)
	}
}

// A corrupted item is compared as it is: no 20 % quality line, neither in
// the tooltip (the backend's Note is "") nor under "What buyers pay for".
func TestQualityNoteCorrupted(t *testing.T) {
	drivers := []price.Driver{{Label: "Armour", Amount: "640", Units: 1.2}, {Label: "Sockets", Amount: "3", Units: 1}}
	for _, tt := range []struct {
		corrupted bool
		want      string
	}{{false, textQualityDetails}, {true, ""}} {
		res := similarResult()
		res.Mine = &price.ItemSummary{Quality: 12, Corrupted: tt.corrupted}
		res.Drivers = drivers
		if got := driversNote(final(res)); got != tt.want {
			t.Errorf("corrupted %v: note %q, want %q", tt.corrupted, got, tt.want)
		}
	}
	mine := *peltMine
	mine.Corrupted = true
	v := buildTooltip(peltEntry, &mine, price.Comparison{Props: []price.PropDiff{{Name: "Armour", Mine: 620, Theirs: 700,
		Kind: price.DiffBetter}}}, true, price.UnitDivine, testRates, testNow)
	if v.Note != "" {
		t.Errorf("tooltip note %q", v.Note)
	}
}

// The two new drivers read like the others: the backend's amount as it is.
func TestDriversRound13(t *testing.T) {
	res := similarResult()
	res.Drivers = []price.Driver{{Label: "Sockets", Amount: "3", Units: 1}, {Label: "Quality above 20%", Amount: "27%", Units: 0.3}}
	var got []string
	for _, l := range final(res).driverLines() {
		got = append(got, l.Label+" | "+l.Amount)
	}
	if want := []string{"Sockets | 3", "Quality above 20% | 27%"}; !reflect.DeepEqual(got, want) {
		t.Errorf("drivers %q", got)
	}
}

// The search with one socket fewer and a thin-pool warning, as Details
// writes them.
func TestSocketSearchTexts(t *testing.T) {
	for in, want := range map[string]string{
		"with one socket fewer: 6 listings, ~40.0 exalted (used)": "With one socket fewer: 6 found, about 40 ex, used for the price.",
		"all stats: 5 listings":                                   "All stats: 5 found.",
	} {
		if got := searchLine(in, testRates); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	w := "only 2 listings resemble your item (5 found)"
	if got, want := sentence(w), "Only 2 listings resemble your item (5 found)."; got != want {
		t.Errorf("warning %q", got)
	}
}

// No price because the trade site does not know the base type: the
// sentence says so, from the trade source's note.
func TestNoPriceUnknownBase(t *testing.T) {
	note := `the trade site does not know the base type "Advanced Wolfskin Mantle"`
	for _, src := range []price.SourceResult{
		{Source: price.SourceTrade, Err: errors.New("trade search: HTTP 400: Unknown item base type"), Note: note},
		{Source: price.SourceTrade, Note: note},
	} {
		res := &price.Result{Rates: testRates, Diagnostics: []string{"no source could price this item"},
			Sources: []price.SourceResult{src}}
		a := final(res).answer()
		want := `The trade site does not know the base type "Advanced Wolfskin Mantle".`
		if a.Kind != answerMessage || a.Title != "No price found" || a.Sentence != want {
			t.Errorf("err %v: %+v", src.Err, a)
		}
	}
	// A quote in the type comes back unescaped.
	res := &price.Result{Rates: testRates, Sources: []price.SourceResult{{Source: price.SourceTrade,
		Err: errors.New("400"), Note: `the trade site does not know the base type "Odd \"Mantle\""`}}}
	if a := final(res).answer(); a.Sentence != `The trade site does not know the base type "Odd "Mantle"".` {
		t.Errorf("quoted: %q", a.Sentence)
	}
}
