package ui

import (
	"reflect"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/price"
)

func TestCompareSummaryText(t *testing.T) {
	tests := []struct {
		c    price.Comparison
		want string
	}{
		{price.Comparison{Better: 3, Worse: 1, Missing: 2, Extra: 1}, "vs yours: 3 better · 1 worse · 2 missing · 1 extra"},
		{price.Comparison{Better: 2, Extra: 1}, "vs yours: 2 better · 1 extra"},
		{price.Comparison{Worse: 4}, "vs yours: 4 worse"},
		{price.Comparison{}, "same as yours"},
	}
	for _, tt := range tests {
		if got := compareSummaryText(tt.c); got != tt.want {
			t.Errorf("%+v = %q, want %q", tt.c, got, tt.want)
		}
	}
}

func TestDeltaText(t *testing.T) {
	tests := []struct {
		a, b float64
		want string
	}{
		{74, 81, "74 → 81 (+7)"},
		{81, 74, "81 → 74 (−7)"},
		{1.5, 2.25, "1.5 → 2.25 (+0.75)"},
		{10, 12.5, "10 → 12.5 (+2.5)"},
		{-5, 3, "-5 → 3 (+8)"},
	}
	for _, tt := range tests {
		if got := deltaText(tt.a, tt.b); got != tt.want {
			t.Errorf("deltaText(%v,%v) = %q, want %q", tt.a, tt.b, got, tt.want)
		}
	}
}

var (
	tipNow  = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	tipMine = &price.ItemSummary{BaseType: "Archon Crown", ItemLevel: 82}
	tipItem = &price.ItemSummary{
		Name: "Doom Visor", BaseType: "Archon Crown", Rarity: "Rare", ItemLevel: 84, Quality: 20, Corrupted: true,
		Props: []price.ItemProp{{Name: "Energy Shield", Value: 120}},
		Mods:  []price.ItemMod{{Text: "+81 to maximum Life", Domain: "explicit", Value: 81, Tier: "P2"}},
	}
	tipEntry = price.Listing{
		Amount: 2, Currency: "divine", Divine: 2, Seller: "alice", Indexed: tipNow.Add(-12 * time.Minute),
		Status: price.ListingUsed, Item: tipItem,
	}
)

func tipComparison() price.Comparison {
	life := &price.ItemMod{Text: "+74 to maximum Life", Domain: "explicit", Value: 74, Tier: "P3"}
	theirLife := &tipItem.Mods[0]
	rune_ := &price.ItemMod{Text: "+10% to Fire Resistance", Domain: "rune", Value: 10}
	mana := &price.ItemMod{Text: "+30 to maximum Mana", Domain: "explicit", Value: 30}
	only := &price.ItemMod{Text: "+12% to Chaos Resistance", Domain: "desecrated", Value: 12, Tier: "S1"}
	return price.Comparison{
		Props: []price.PropDiff{
			{Name: "Item Level", Mine: 82, Theirs: 84, Kind: price.DiffBetter},
			{Name: "Quality", Mine: 20, Theirs: 20, Kind: price.DiffSame},
			{Name: "Energy Shield", Mine: 130, Theirs: 120, Kind: price.DiffWorse},
			{Name: "Spirit", Mine: 0, Theirs: 30, Kind: price.DiffExtra},
			{Name: "Armour", Mine: 40, Theirs: 0, Kind: price.DiffMissing},
		},
		Mods: []price.ModDiff{
			{Mine: life, Theirs: theirLife, Kind: price.DiffBetter, Delta: 7},
			{Mine: rune_, Kind: price.DiffMissing},
			{Mine: mana, Theirs: mana, Kind: price.DiffSame},
			{Theirs: only, Kind: price.DiffExtra},
		},
		Better: 1, Missing: 1, Extra: 1, Match: 0.92,
	}
}

func TestTooltipModel(t *testing.T) {
	v := buildTooltip(tipEntry, tipMine, tipComparison(), price.UnitDivine, testRates, tipNow)
	if !v.OK || v.Title != "Doom Visor" || v.RarityClass != "rare" || v.Base != "Archon Crown" {
		t.Fatalf("header: %+v", v)
	}
	if v.Info != "ilvl 84 · 20% quality · Corrupted" {
		t.Errorf("info %q", v.Info)
	}
	if v.Meta != "2.00 divine · 12m · alice" {
		t.Errorf("meta %q", v.Meta)
	}
	if v.Summary != "92% match · vs yours: 1 better · 1 missing · 1 extra" {
		t.Errorf("summary %q", v.Summary)
	}
	// Props.
	wantProps := []tipProp{
		{"Item Level", "82", "84", "better"},
		{"Quality", "20", "20", "same"},
		{"Energy Shield", "130", "120", "worse"},
		{"Spirit", "—", "30", "absent"},
		{"Armour", "40", "—", "absent"},
	}
	if !reflect.DeepEqual(v.Props, wantProps) {
		t.Errorf("props %+v", v.Props)
	}
	if len(v.Mods) != 4 {
		t.Fatalf("mods %+v", v.Mods)
	}
	m := v.Mods[0]
	if m.Text != "+81 to maximum Life" || m.Class != "better" || m.Delta != "74 → 81 (+7)" || !reflect.DeepEqual(m.Tags, []string{"P2"}) {
		t.Errorf("mod0 %+v", m)
	}
	m = v.Mods[1] // missing: the user's text, dimmed
	if m.Text != "+10% to Fire Resistance" || m.Class != "missing" || !m.Dim || m.Delta != "" ||
		!reflect.DeepEqual(m.Tags, []string{"rune", "not on theirs"}) {
		t.Errorf("mod1 %+v", m)
	}
	if m = v.Mods[2]; m.Class != "same" || m.Delta != "30 → 30" || len(m.Tags) != 0 {
		t.Errorf("mod2 %+v", m)
	}
	m = v.Mods[3]
	if m.Class != "extra" || !reflect.DeepEqual(m.Tags, []string{"desecrated", "S1", "only theirs"}) {
		t.Errorf("mod3 %+v", m)
	}
}

func TestTooltipModelWithoutMine(t *testing.T) {
	v := buildTooltip(tipEntry, nil, price.Comparison{}, price.UnitDivine, testRates, tipNow)
	if !v.OK || v.Summary != "" {
		t.Fatalf("%+v", v)
	}
	if !reflect.DeepEqual(v.Props, []tipProp{{"Energy Shield", "", "120", ""}}) {
		t.Errorf("props %+v", v.Props)
	}
	if len(v.Mods) != 1 || v.Mods[0].Class != "" || v.Mods[0].Delta != "" || v.Mods[0].Text != "+81 to maximum Life" {
		t.Errorf("mods %+v", v.Mods)
	}
	// tooltipModel itself: the stub/real Compare must not panic with or without mine.
	_ = tooltipModel(tipEntry, nil, price.UnitDivine, testRates, tipNow)
	_ = tooltipModel(tipEntry, tipMine, price.UnitDivine, testRates, tipNow)
}

func TestTooltipNoItem(t *testing.T) {
	e := tipEntry
	e.Item = nil
	if v := tooltipModel(e, tipMine, price.UnitDivine, testRates, tipNow); v.OK {
		t.Error("entry without Item must have no tooltip")
	}
}

func TestTooltipWidthBudget(t *testing.T) {
	// Every line of the tooltip is bounded in characters; at the widest
	// glyph width plus padding that stays within tooltipMaxWidth.
	if px := int(float64(tipCharBudget)*tipWidestCharPx) + tipPaddingPx; px > tooltipMaxWidth {
		t.Fatalf("budget %d chars = %d px > %d", tipCharBudget, px, tooltipMaxWidth)
	}
	worst := tipMod{
		Text:  "+12% to Chaos Resistance",
		Tags:  []string{"desecrated", "S1"},
		Delta: deltaText(1200.25, 1500),
	}
	if n := tipLineChars(worst); n > tipCharBudget {
		t.Errorf("tags+delta line is %d chars, budget %d", n, tipCharBudget)
	}
	long := tipMod{Tags: []string{"desecrated", "S1", "not on theirs"}} // extra/missing mods have no delta
	if n := tipLineChars(long); n > tipCharBudget {
		t.Errorf("long line is %d chars, budget %d", n, tipCharBudget)
	}
	if tipTitleChars > tipCharBudget {
		t.Error("title budget")
	}
}

func TestTooltipPassesMineAndItemToCompare(t *testing.T) {
	var gotMine, gotTheirs *price.ItemSummary
	calls := 0
	spy := func(mine, theirs *price.ItemSummary) price.Comparison {
		gotMine, gotTheirs = mine, theirs
		calls++
		return price.Comparison{Better: 1}
	}
	v := tooltipModelWith(spy, tipEntry, tipMine, price.UnitDivine, testRates, tipNow)
	if calls != 1 || gotMine != tipMine || gotTheirs != tipEntry.Item {
		t.Errorf("calls=%d mine=%p theirs=%p", calls, gotMine, gotTheirs)
	}
	if v.Summary != "0% match · vs yours: 1 better" {
		t.Errorf("summary %q", v.Summary)
	}
	// Without mine the compare function is not called.
	calls = 0
	tooltipModelWith(spy, tipEntry, nil, price.UnitDivine, testRates, tipNow)
	if calls != 0 {
		t.Error("compare called without mine")
	}
}

func glanceEntries() []price.Listing {
	return []price.Listing{
		{Amount: 1, Currency: "divine", Divine: 1, Seller: "a", Status: price.ListingUsed, Item: tipItem},
		{Amount: 2, Currency: "divine", Divine: 2, Seller: "b", Status: price.ListingUsed, Item: tipItem},
		{Amount: 3, Currency: "divine", Divine: 3, Seller: "c", Status: price.ListingUsed, Item: tipItem},
		{Amount: 4, Currency: "divine", Divine: 4, Seller: "d", Status: price.ListingUsed, Item: tipItem},
		{Amount: 5, Currency: "divine", Divine: 5, Seller: "e", Status: price.ListingUsed}, // no item
	}
}

func TestListingRowsMatch(t *testing.T) {
	results := []price.Comparison{
		{Match: 0.92, Better: 3, Worse: 1},
		{Match: 0.6, Worse: 2},
		{Match: 0.3, Missing: 2},
		{Match: 1}, // identical: even
	}
	i := 0
	cmp := func(mine, theirs *price.ItemSummary) price.Comparison { c := results[i]; i++; return scored(c) }
	rows := listingRows(glanceEntries(), tipMine, cmp, price.UnitDivine, testRates, tipNow)
	want := []struct{ match, class, arrow string }{
		{"92%", "high", "▲"}, {"60%", "mid", "▼"}, {"30%", "low", "▼"}, {"100%", "high", "="}, {"", "", ""},
	}
	for k, w := range want {
		r := rows[k]
		if r.Match != w.match || r.MatchClass != w.class || r.Arrow != w.arrow {
			t.Errorf("row %d: %+v, want %+v", k, r, w)
		}
	}
	// Seller and "listed as" are not part of the row any more.
	if rows[0].Value != "1.00 divine" {
		t.Errorf("value %q", rows[0].Value)
	}
	// Without Result.Mine: blank cells, compare not consulted.
	for _, r := range listingRows(glanceEntries(), nil, cmp, price.UnitDivine, testRates, tipNow) {
		if r.Match != "" || r.Arrow != "" {
			t.Errorf("no mine: %+v", r)
		}
	}
	// Exchange offers show stock instead.
	ex := listingRows([]price.Listing{{Amount: 1, Currency: "exalted", Divine: 0.01, Stock: 1200, Seller: "x"}}, tipMine, cmp, price.UnitDivine, testRates, tipNow)
	if ex[0].Stock != "1,200 in stock" || ex[0].Match != "" {
		t.Errorf("exchange %+v", ex[0])
	}
}

func TestListingHeader(t *testing.T) {
	if got := listingHeader(); !reflect.DeepEqual(got, []string{"price", "match", "age"}) {
		t.Errorf("%q", got)
	}
}

func TestTooltipHeaderListedAs(t *testing.T) {
	e := tipEntry
	e.Currency, e.CurrencyName, e.Amount = "exalted", "Exalted Orb", 100
	v := buildTooltip(e, tipMine, tipComparison(), price.UnitDivine, testRates, tipNow)
	if v.Listed != "listed as 100 Exalted Orb" || v.Meta != "2.00 divine · 12m · alice" {
		t.Errorf("listed %q meta %q", v.Listed, v.Meta)
	}
	v = buildTooltip(tipEntry, tipMine, tipComparison(), price.UnitDivine, testRates, tipNow) // listed in divine
	if v.Listed != "" {
		t.Errorf("same currency: %q", v.Listed)
	}
}

func TestTooltipSummaryWithMatch(t *testing.T) {
	c := price.Comparison{Match: 0.92, Better: 3, Worse: 1}
	v := buildTooltip(tipEntry, tipMine, c, price.UnitDivine, testRates, tipNow)
	if v.Summary != "92% match · vs yours: 3 better · 1 worse" {
		t.Errorf("%q", v.Summary)
	}
	v = buildTooltip(tipEntry, tipMine, price.Comparison{Match: 1}, price.UnitDivine, testRates, tipNow)
	if v.Summary != "100% match · same as yours" {
		t.Errorf("%q", v.Summary)
	}
}

func verdictEntries(n int, status price.ListingStatus) []price.Listing {
	var out []price.Listing
	for i := 0; i < n; i++ {
		out = append(out, price.Listing{Amount: float64(2 + i), Currency: "divine", Divine: float64(2 + i), Status: status, Item: tipItem})
	}
	return out
}

func fixedCmp(c price.Comparison) compareFunc {
	c = scored(c)
	return func(mine, theirs *price.ItemSummary) price.Comparison { return c }
}

// scored sets c.Score from its counts (unit weights, no slots), as the backend's
// weighted Score would for normal mods, so Direction() agrees with the counts.
func scored(c price.Comparison) price.Comparison {
	if c.Score == 0 {
		c.Score = float64(c.Better + c.Extra - c.Worse - c.Missing)
	}
	return c
}

func TestListingVerdict(t *testing.T) {
	better := fixedCmp(price.Comparison{Better: 3})
	worse := fixedCmp(price.Comparison{Worse: 3})
	even := fixedCmp(price.Comparison{})
	e7 := verdictEntries(7, price.ListingUsed)
	if got := listingVerdict(e7, tipMine, better, price.UnitDivine, testRates); got != "vs yours: 7 ▲ better · 0 ▼ worse · 0 = even — yours likely under 2.00 divine" {
		t.Errorf("better: %q", got)
	}
	if got := listingVerdict(e7, tipMine, worse, price.UnitDivine, testRates); got != "vs yours: 0 ▲ better · 7 ▼ worse · 0 = even — yours likely over 8.00 divine" {
		t.Errorf("worse: %q", got)
	}
	// Unit switch: the price follows the display unit.
	if got := listingVerdict(e7, tipMine, better, price.UnitChaos, testRates); got != "vs yours: 7 ▲ better · 0 ▼ worse · 0 = even — yours likely under 33.1 chaos" {
		t.Errorf("chaos: %q", got)
	}
	if got := listingVerdict(e7, tipMine, even, price.UnitDivine, testRates); got != "vs yours: 0 ▲ better · 0 ▼ worse · 7 = even" {
		t.Errorf("even: %q", got)
	}
	// Mixed: 4 better of 7 = 57 % -> no suffix.
	i := 0
	mixed := func(mine, theirs *price.ItemSummary) price.Comparison {
		i++
		if i <= 4 {
			return scored(price.Comparison{Better: 1})
		}
		return scored(price.Comparison{Worse: 1})
	}
	if got := listingVerdict(e7, tipMine, mixed, price.UnitDivine, testRates); got != "vs yours: 4 ▲ better · 3 ▼ worse · 0 = even" {
		t.Errorf("mixed: %q", got)
	}
	// Fewer than 3 used, or no Mine: no line.
	if got := listingVerdict(verdictEntries(2, price.ListingUsed), tipMine, better, price.UnitDivine, testRates); got != "" {
		t.Errorf("2 used: %q", got)
	}
	if got := listingVerdict(e7, nil, better, price.UnitDivine, testRates); got != "" {
		t.Errorf("no mine: %q", got)
	}
	// Bait, dup and above rows are not counted.
	mix := append(verdictEntries(2, price.ListingUsed), verdictEntries(3, price.ListingBait)...)
	mix = append(mix, verdictEntries(2, price.ListingDuplicate)...)
	if got := listingVerdict(mix, tipMine, better, price.UnitDivine, testRates); got != "" {
		t.Errorf("excluded rows counted: %q", got)
	}
	// Entries without an item are not counted.
	noItem := verdictEntries(5, price.ListingUsed)
	for k := range noItem {
		noItem[k].Item = nil
	}
	if got := listingVerdict(noItem, tipMine, better, price.UnitDivine, testRates); got != "" {
		t.Errorf("no items: %q", got)
	}
}

func TestTooltipSameModShowsValues(t *testing.T) {
	m := &price.ItemMod{Text: "18% increased Cast Speed", Domain: "explicit", Value: 18}
	c := price.Comparison{Match: 1, Mods: []price.ModDiff{{Mine: m, Theirs: m, Kind: price.DiffSame}}}
	v := buildTooltip(tipEntry, tipMine, c, price.UnitDivine, testRates, tipNow)
	if len(v.Mods) != 1 || v.Mods[0].Delta != "18 → 18" || v.Mods[0].Class != "same" {
		t.Errorf("%+v", v.Mods)
	}
	z := &price.ItemMod{Text: "Cannot be Frozen", Domain: "explicit"}
	c = price.Comparison{Mods: []price.ModDiff{{Mine: z, Theirs: z, Kind: price.DiffSame}}}
	if v = buildTooltip(tipEntry, tipMine, c, price.UnitDivine, testRates, tipNow); v.Mods[0].Delta != "" {
		t.Errorf("valueless mod: %q", v.Mods[0].Delta)
	}
}

func TestListingHeaderFor(t *testing.T) {
	if got := listingHeaderFor([]price.Listing{{Stock: 200}}); !reflect.DeepEqual(got, []string{"price", "stock", "age"}) {
		t.Errorf("exchange %q", got)
	}
	if got := listingHeaderFor(glanceEntries()); !reflect.DeepEqual(got, []string{"price", "match", "age"}) {
		t.Errorf("trade %q", got)
	}
}

func TestPNGAllowed(t *testing.T) {
	tests := []struct {
		png, backend string
		want         bool
	}{
		{"", "", true}, {"", "wayland", true},
		{"/x.png", "broadway", true},
		{"/x.png", "", false}, {"/x.png", "wayland", false}, {"/x.png", "x11,broadway", false},
	}
	for _, tt := range tests {
		if got := pngAllowed(tt.png, tt.backend); got != tt.want {
			t.Errorf("pngAllowed(%q,%q) = %v, want %v", tt.png, tt.backend, got, tt.want)
		}
	}
}

// seqCmp returns a compare func whose k-th call yields dirs[k] (+1, -1, 0).
func seqCmp(dirs ...int) compareFunc {
	i := 0
	return func(mine, theirs *price.ItemSummary) price.Comparison {
		d := dirs[i%len(dirs)]
		i++
		switch {
		case d > 0:
			return scored(price.Comparison{Better: 1})
		case d < 0:
			return scored(price.Comparison{Worse: 1})
		}
		return price.Comparison{}
	}
}

func TestVerdictBoundary(t *testing.T) {
	e4 := verdictEntries(4, price.ListingUsed)
	// 3 of 4 better = 75 %: suffix.
	if got := listingVerdict(e4, tipMine, seqCmp(1, 1, 1, -1), price.UnitDivine, testRates); got != "vs yours: 3 ▲ better · 1 ▼ worse · 0 = even — yours likely under 2.00 divine" {
		t.Errorf("3/4 better: %q", got)
	}
	// 3 of 4 worse: suffix, dearest used price.
	if got := listingVerdict(e4, tipMine, seqCmp(-1, -1, -1, 1), price.UnitDivine, testRates); got != "vs yours: 1 ▲ better · 3 ▼ worse · 0 = even — yours likely over 5.00 divine" {
		t.Errorf("3/4 worse: %q", got)
	}
	// 2 of 4: none. 2 of 3 (67 %): none.
	if got := listingVerdict(e4, tipMine, seqCmp(1, 1, -1, -1), price.UnitDivine, testRates); got != "vs yours: 2 ▲ better · 2 ▼ worse · 0 = even" {
		t.Errorf("2/4: %q", got)
	}
	if got := listingVerdict(verdictEntries(3, price.ListingUsed), tipMine, seqCmp(1, 1, -1), price.UnitDivine, testRates); got != "vs yours: 2 ▲ better · 1 ▼ worse · 0 = even" {
		t.Errorf("2/3: %q", got)
	}
}

func TestVerdictSummary(t *testing.T) {
	e7 := verdictEntries(7, price.ListingUsed)
	if got := verdictSummary(e7, tipMine, seqCmp(1), price.UnitDivine, testRates); got != "most listings beat yours — likely under 2.00 divine" {
		t.Errorf("better: %q", got)
	}
	if got := verdictSummary(e7, tipMine, seqCmp(-1), price.UnitDivine, testRates); got != "yours beats most listings — likely over 8.00 divine" {
		t.Errorf("worse: %q", got)
	}
	// Follows the display unit.
	if got := verdictSummary(e7, tipMine, seqCmp(1), price.UnitChaos, testRates); got != "most listings beat yours — likely under 33.1 chaos" {
		t.Errorf("chaos: %q", got)
	}
	if got := verdictSummary(e7, tipMine, seqCmp(1, -1), price.UnitDivine, testRates); got != "" {
		t.Errorf("mixed: %q", got)
	}
	if got := verdictSummary(e7, tipMine, seqCmp(0), price.UnitDivine, testRates); got != "" {
		t.Errorf("even: %q", got)
	}
	if got := verdictSummary(verdictEntries(2, price.ListingUsed), tipMine, seqCmp(1), price.UnitDivine, testRates); got != "" {
		t.Errorf("<3: %q", got)
	}
	if got := verdictSummary(e7, nil, seqCmp(1), price.UnitDivine, testRates); got != "" {
		t.Errorf("no mine: %q", got)
	}
}

func TestListingRowsIncomparable(t *testing.T) {
	entries := []price.Listing{
		{Amount: 1, Currency: "divine", Divine: 1, Status: price.ListingIncomparable, Item: tipItem},
		{Amount: 2, Currency: "divine", Divine: 2, Status: price.ListingUsed, Item: tipItem},
		{Amount: 3, Currency: "divine", Divine: 3, Status: price.ListingUsed, Item: tipItem},
	}
	// Entry 1 is incomparable by status; entry 2 by its Comparison.
	cmp := func(mine, theirs *price.ItemSummary) price.Comparison { return price.Comparison{Match: 0.9, Better: 2} }
	calls := 0
	cmp2 := func(mine, theirs *price.ItemSummary) price.Comparison {
		calls++
		if calls == 2 {
			return price.Comparison{Incomparable: true, Reason: "+2 to Level of all Spell Skills", Match: 0.4}
		}
		return cmp(mine, theirs)
	}
	rows := listingRows(entries, tipMine, cmp2, price.UnitDivine, testRates, tipNow)
	for i, r := range rows[:2] {
		if !r.Dim || r.Match != "✗" || r.MatchClass != "low" || r.Arrow != "" || r.ArrowClass != "" || r.Tag != "no key mod" {
			t.Errorf("row %d: %+v", i, r)
		}
	}
	if rows[2].Match != "90%" || rows[2].Tag != "" || rows[2].Dim {
		t.Errorf("comparable row: %+v", rows[2])
	}
	// Without Mine the status alone still marks the row.
	rows = listingRows(entries[:1], nil, nil, price.UnitDivine, testRates, tipNow)
	if rows[0].Match != "✗" || rows[0].Tag != "no key mod" || !rows[0].Dim {
		t.Errorf("no mine: %+v", rows[0])
	}
	// Excluded from the verdict counts, by status and by Comparison.
	three := verdictEntries(3, price.ListingUsed)
	inc := func(mine, theirs *price.ItemSummary) price.Comparison { return price.Comparison{Incomparable: true} }
	if got := listingVerdict(three, tipMine, inc, price.UnitDivine, testRates); got != "" {
		t.Errorf("incomparable counted: %q", got)
	}
	three[0].Status = price.ListingIncomparable
	if got := listingVerdict(three, tipMine, better3(), price.UnitDivine, testRates); got != "" {
		t.Errorf("incomparable status counted: %q", got)
	}
}

func better3() compareFunc { return fixedCmp(price.Comparison{Better: 3}) }

func TestTooltipIncomparableBanner(t *testing.T) {
	c := price.Comparison{Incomparable: true, Reason: "+2 to Level of all Spell Skills", Match: 0.3}
	v := buildTooltip(tipEntry, tipMine, c, price.UnitDivine, testRates, tipNow)
	if v.Banner != "✗ lacks +2 to Level of all Spell Skills — not comparable" {
		t.Errorf("banner %q", v.Banner)
	}
	if v := buildTooltip(tipEntry, tipMine, price.Comparison{Match: 1}, price.UnitDivine, testRates, tipNow); v.Banner != "" {
		t.Errorf("banner on a comparable listing: %q", v.Banner)
	}
}

func TestTooltipRoleTags(t *testing.T) {
	key := &price.ItemMod{Text: "+2 to Level of all Spell Skills", Domain: "explicit", Value: 2, Role: modvalue.Key, Tier: "P1"}
	trash := &price.ItemMod{Text: "+1 to Light Radius", Domain: "explicit", Value: 1, Role: modvalue.Trash}
	missingTrash := &price.ItemMod{Text: "+5% to Quality", Domain: "explicit", Role: modvalue.Trash}
	c := price.Comparison{Mods: []price.ModDiff{
		{Mine: key, Theirs: key, Kind: price.DiffSame},
		{Theirs: trash, Kind: price.DiffExtra},
		{Mine: missingTrash, Kind: price.DiffMissing},
	}}
	v := buildTooltip(tipEntry, tipMine, c, price.UnitDivine, testRates, tipNow)
	if !reflect.DeepEqual(v.Mods[0].Tags, []string{"P1", "key"}) || v.Mods[0].Trash {
		t.Errorf("key %+v", v.Mods[0])
	}
	if !reflect.DeepEqual(v.Mods[1].Tags, []string{"trash", "only theirs"}) || !v.Mods[1].Trash {
		t.Errorf("trash %+v", v.Mods[1])
	}
	if !v.Mods[2].Trash || v.Mods[2].Tags[0] != "trash" {
		t.Errorf("missing trash %+v", v.Mods[2])
	}
	// Without mine the roles still show.
	it := *tipItem
	it.Mods = []price.ItemMod{*key, *trash}
	e := tipEntry
	e.Item = &it
	v = buildTooltip(e, nil, price.Comparison{}, price.UnitDivine, testRates, tipNow)
	if !v.Mods[0].Key || !v.Mods[1].Trash || !reflect.DeepEqual(v.Mods[1].Tags, []string{"trash"}) {
		t.Errorf("no mine %+v", v.Mods)
	}
}

func TestTooltipSlotsLine(t *testing.T) {
	mine := &price.ItemSummary{OpenPrefixes: 1, OpenSuffixes: 1, SlotsKnown: true}
	it := *tipItem
	it.SlotsKnown = true
	e := tipEntry
	e.Item = &it
	v := buildTooltip(e, mine, price.Comparison{Match: 1}, price.UnitDivine, testRates, tipNow)
	if v.Slots != "open slots: yours 1P 1S · theirs 0P 0S" {
		t.Errorf("slots %q", v.Slots)
	}
	mine.SlotsKnown = false
	if v = buildTooltip(e, mine, price.Comparison{Match: 1}, price.UnitDivine, testRates, tipNow); v.Slots != "" {
		t.Errorf("mine unknown: %q", v.Slots)
	}
	mine.SlotsKnown, it.SlotsKnown = true, false
	if v = buildTooltip(e, mine, price.Comparison{Match: 1}, price.UnitDivine, testRates, tipNow); v.Slots != "" {
		t.Errorf("theirs unknown: %q", v.Slots)
	}
}

func TestCompareSummaryTrash(t *testing.T) {
	c := price.Comparison{Better: 1, Missing: 2, Extra: 3, Trash: 1}
	if got := compareSummaryText(c); got != "vs yours: 1 better · 2 missing · 3 extra · 1 trash" {
		t.Errorf("%q", got)
	}
	if got := compareSummaryText(price.Comparison{Better: 1}); got != "vs yours: 1 better" {
		t.Errorf("no trash: %q", got)
	}
	v := buildTooltip(tipEntry, tipMine, price.Comparison{Match: 0.44, Better: 1, Missing: 2, Extra: 3, Trash: 1}, price.UnitDivine, testRates, tipNow)
	if v.Summary != "44% match · vs yours: 1 better · 2 missing · 3 extra · 1 trash" {
		t.Errorf("%q", v.Summary)
	}
}
