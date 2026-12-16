package ui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/clipboard"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// craftText is the panel's lines as "kind|indent|text|cost|gain".
func craftText(lines []CraftLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, craftKindNames[l.Kind]+"|"+itoa(l.Indent)+"|"+l.Text+"|"+l.Cost+"|"+itoa(l.Gain))
	}
	return out
}

var craftKindNames = map[CraftLineKind]string{
	CraftVerdict: "verdict", CraftHeading: "heading", CraftStep: "step", CraftDetail: "detail",
	CraftNote: "note", CraftProgress: "progress", CraftFact: "fact", craftStatus: "status",
}

// Crafts are offered exactly when the overlay was given a callback (main.go gives one when
// craft.Offered says yes); the overlay has no class rule of its own.
func TestCraftsOffered(t *testing.T) {
	items := []*parser.Item{
		rareRing(),
		{Class: "Rings", Rarity: parser.RarityMagic, BaseType: "Sapphire Ring of the Penguin"},
		{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate"},
		{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb"},
		{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Fireball"},
		{Class: "Divination Cards", Rarity: "Divination Card", BaseType: "The Wolf"},
	}
	for _, it := range items {
		for _, callback := range []bool{true, false} {
			vm := newViewModel(it, "")
			vm.crafts = callback
			if got := vm.craftsOffered(); got != callback {
				t.Errorf("%s, callback %v: offered %v", it.BaseType, callback, got)
			}
		}
	}
	// Never without an item.
	e := errorViewModel(fmt.Errorf("wrapped: %w", clipboard.ErrNoText), "")
	e.crafts = true
	if e.craftsOffered() {
		t.Error("offered with no item")
	}
}

func TestCraftsAction(t *testing.T) {
	// Not before the check is done.
	vm := newViewModel(rareRing(), "")
	vm.crafts = true
	if vm.canCraft() {
		t.Error("crafts while waiting")
	}
	// Done without a price: still offered (the advisor does not need one).
	np := final(&price.Result{})
	np.crafts = true
	if got := actionKeys(np.actions()); got != "S Crafts|I Details >" {
		t.Errorf("no price: %q", got)
	}
	// Not on a failed check, even for an item that could have crafts.
	e := errorViewModel(errors.New("boom"), "")
	e.item = rareRing()
	e.crafts = true
	if !e.craftsOffered() {
		t.Fatal("the item itself could have crafts")
	}
	if e.canCraft() || e.panelAvailable(panelCrafts) {
		t.Error("crafts on a failed check")
	}
	// Not after a check that ended without a result: the advisor is never
	// called with nil.
	ended := newViewModel(rareRing(), "")
	ended.crafts = true
	ended.applyFinal(nil)
	if ended.canCraft() {
		t.Error("crafts after a check without a result")
	}
	// One rule decides, the caller's (craft.Offered in main.go): with a callback S is offered
	// whatever the item, without one never.
	for _, it := range []*parser.Item{
		{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb"},
		{Class: "Skill Gems", Rarity: "Gem", BaseType: "Uncut Skill Gem"},
		{Class: "Rings", Rarity: parser.RarityUnique, Name: "Andvarius", BaseType: "Gold Ring"},
	} {
		for _, offered := range []bool{true, false} {
			vm := newViewModel(it, "")
			vm.crafts = offered
			vm.applyFinal(&price.Result{Headline: ex(196), HeadlineSource: price.SourceNinja, Rates: testRates})
			if vm.canCraft() != offered {
				t.Errorf("%s, callback %v: canCraft %v", it.BaseType, offered, vm.canCraft())
			}
		}
	}
}

// Spec §7.3: the progress line sits where the verdict will be until advice
// arrives; advice so far is shown with the status line last; the finished
// advice replaces both.
func TestCraftsRun(t *testing.T) {
	vm := final(similarResult())
	vm.crafts = true
	if !vm.togglePanel(panelCrafts) || vm.Panel != panelCrafts {
		t.Fatal("open crafts")
	}
	run, ok := vm.craftStart()
	if !ok {
		t.Fatal("first opening does not run the advisor")
	}
	if _, ok := vm.craftStart(); ok {
		t.Error("runs again while running")
	}
	if got := craftText(vm.craftLines()); !reflect.DeepEqual(got, []string{"progress|0|Working out the crafts…||0"}) {
		t.Errorf("before a report: %q", got)
	}
	vm.craftReport(run, CraftStatus{Text: "Valuing outcomes (2 of 5)…"})
	if got := craftText(vm.craftLines()); !reflect.DeepEqual(got, []string{"progress|0|Valuing outcomes (2 of 5)…||0"}) {
		t.Errorf("status: %q", got)
	}

	sofar := &CraftAdvice{Lines: []CraftLine{
		{Kind: CraftVerdict, Text: "Best so far: Exalted Orb with Omen of Dextral Exaltation."},
		{Kind: CraftFact, Text: "Cost", Cost: "0.07 div"},
	}}
	vm.craftReport(run, CraftStatus{Text: "Searching the trade site (1 of 3)…", Advice: sofar})
	want := []string{
		"verdict|0|Best so far: Exalted Orb with Omen of Dextral Exaltation.||0",
		"fact|0|Cost|0.07 div|0",
		"status|0|Searching the trade site (1 of 3)…||0",
	}
	if got := craftText(vm.craftLines()); !reflect.DeepEqual(got, want) {
		t.Errorf("so far:\n got %q\nwant %q", got, want)
	}
	// A status without advice keeps the advice so far.
	vm.craftReport(run, CraftStatus{Text: "Searching the trade site (2 of 3)…"})
	if got := craftText(vm.craftLines()); len(got) != 3 || got[2] != "status|0|Searching the trade site (2 of 3)…||0" {
		t.Errorf("status after advice: %q", got)
	}

	advice := CraftAdvice{Lines: []CraftLine{
		{Kind: CraftVerdict, Text: "Best next step: Exalted Orb with Omen of Dextral Exaltation."},
		{Kind: CraftFact, Text: "Worth after, on average", Cost: "0.47 div", Gain: 1},
		{Kind: CraftHeading, Text: "Loses on average"},
		{Kind: CraftStep, Text: "Divine Orb", Cost: "−0.64 div", Gain: -1, Details: []string{"Cost\t0.08 div"}},
	}}
	vm.craftDone(run, advice)
	if got, want := craftText(vm.craftLines()), craftText(advice.Lines); !reflect.DeepEqual(got, want) {
		t.Errorf("done:\n got %q\nwant %q", got, want)
	}
	// A report after the answer changes nothing.
	vm.craftReport(run, CraftStatus{Text: "late"})
	if got := craftText(vm.craftLines()); len(got) != 4 {
		t.Errorf("late report: %q", got)
	}
	// Closing and opening again does not run it again.
	vm.togglePanel(panelCrafts)
	vm.togglePanel(panelCrafts)
	if _, ok := vm.craftStart(); ok {
		t.Error("ran again after a finished run")
	}

	// A run that asks for a retry (cancelled) runs again on the next
	// opening; so does one that returned nothing.
	vm.craft.advice.Retry = true
	run2, ok := vm.craftStart()
	if !ok || run2 == run {
		t.Errorf("no new run after Retry: %d, %v", run2, ok)
	}
	vm.craftDone(run2, CraftAdvice{})
	if got := craftText(vm.craftLines()); !reflect.DeepEqual(got, []string{"note|0|No craft advice for this item.||0"}) {
		t.Errorf("empty: %q", got)
	}
	if _, ok := vm.craftStart(); !ok {
		t.Error("no retry after an empty run")
	}
}

// After a run that asked for a retry, the next opening starts a new run; a late report or answer
// of the old run is dropped.
func TestCraftsStaleRun(t *testing.T) {
	vm := final(similarResult())
	vm.crafts = true
	vm.togglePanel(panelCrafts)
	run1, _ := vm.craftStart()
	vm.craftDone(run1, CraftAdvice{Retry: true})
	run2, ok := vm.craftStart()
	if !ok || run2 == run1 {
		t.Fatalf("second run: %d, %v", run2, ok)
	}
	vm.craftReport(run1, CraftStatus{Text: "stale from run 1", Advice: &CraftAdvice{Lines: []CraftLine{{Kind: CraftVerdict, Text: "old"}}}})
	if got := craftText(vm.craftLines()); !reflect.DeepEqual(got, []string{"progress|0|Working out the crafts…||0"}) {
		t.Errorf("run 1's report in run 2: %q", got)
	}
	vm.craftDone(run1, CraftAdvice{Lines: []CraftLine{{Kind: CraftVerdict, Text: "old"}}})
	if vm.craft.run != craftRunning {
		t.Errorf("run 1's answer ended run 2: %+v", vm.craft)
	}
	vm.craftReport(run2, CraftStatus{Text: "Valuing outcomes (1 of 5)…"})
	if got := craftText(vm.craftLines()); !reflect.DeepEqual(got, []string{"progress|0|Valuing outcomes (1 of 5)…||0"}) {
		t.Errorf("run 2's report: %q", got)
	}
}

// What the panel shows is a deep copy: an advisor that reuses its lines and their Details after
// reporting does not change it.
func TestCraftsCopiesAdvice(t *testing.T) {
	vm := final(similarResult())
	vm.crafts = true
	vm.togglePanel(panelCrafts)
	run, _ := vm.craftStart()
	details := []string{"Cost\t0.08 div"}
	sofar := &CraftAdvice{Lines: []CraftLine{{Kind: CraftStep, Text: "Divine Orb", Cost: "0.08 div", Details: details}}}
	vm.craftReport(run, CraftStatus{Advice: sofar})
	details[0] = "changed"
	sofar.Lines[0].Text = "changed"
	if l := vm.craftLines()[0]; l.Text != "Divine Orb" || l.Details[0] != "Cost\t0.08 div" {
		t.Errorf("so far follows the advisor's buffers: %+v", l)
	}
	done := CraftAdvice{Lines: []CraftLine{{Kind: CraftStep, Text: "Exalted Orb", Details: details}}}
	vm.craftDone(run, done)
	details[0] = "changed again"
	if l := vm.craftLines()[0]; l.Details[0] != "changed" {
		t.Errorf("answer follows the advisor's buffers: %+v", l)
	}
}

// A step's Details on hover: one line each; "label<TAB>value" is a fact.
func TestCraftTip(t *testing.T) {
	got := craftTip([]string{
		"Cost\t0.07 div",
		"Exalted Orb 0.01 div and Omen of Dextral Exaltation 0.06 div.",
		"Worth after, on average\t0.47 div",
		"",
	})
	want := []craftTipLine{
		{Label: "Cost", Value: "0.07 div"},
		{Label: "Exalted Orb 0.01 div and Omen of Dextral Exaltation 0.06 div."},
		{Label: "Worth after, on average", Value: "0.47 div"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if craftTip(nil) != nil {
		t.Error("no details: no tooltip")
	}
}

// The kind sets the indent (fact, detail and step 14 px); a larger Indent
// indents further.
func TestCraftIndent(t *testing.T) {
	tests := []struct {
		l    CraftLine
		want int
	}{
		{CraftLine{Kind: CraftVerdict}, 0},
		{CraftLine{Kind: CraftHeading}, 0},
		{CraftLine{Kind: CraftNote}, 0},
		{CraftLine{Kind: CraftFact}, 14},
		{CraftLine{Kind: CraftDetail}, 14},
		{CraftLine{Kind: CraftStep}, 14},
		{CraftLine{Kind: CraftStep, Indent: 1}, 14},
		{CraftLine{Kind: CraftDetail, Indent: 2}, 28},
	}
	for _, tt := range tests {
		if got := craftIndentPx(tt.l); got != tt.want {
			t.Errorf("%+v: %d, want %d", tt.l, got, tt.want)
		}
	}
}

// The Keys legend lists S only when the Crafts action exists.
func TestKeysLegendCrafts(t *testing.T) {
	cur := newViewModel(&parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb"}, "")
	cur.crafts = false // main.go gives no callback for currency
	cur.applyFinal(&price.Result{Headline: ex(196), Basis: price.BasisMarket, HeadlineSource: price.SourceNinja, Rates: testRates,
		TradeURL: "https://www.pathofexile.com/trade2/exchange/poe2/X/abc"})
	if got := cur.keyLines()[0].Cells[0]; got != "O trade site · I details" {
		t.Errorf("currency legend: %q", got)
	}
	ring := final(similarResult())
	ring.crafts = true
	if got := ring.keyLines()[0].Cells[0]; got != "L listings · S crafts · O trade site · I details" {
		t.Errorf("ring legend: %q", got)
	}
}

// A step's tooltip starts with the row's own text and, at the right, its right-hand text in its
// tone.
func TestCraftTipTitle(t *testing.T) {
	loss := CraftLine{Kind: CraftStep, Text: "Exalted Orb", Cost: "−1 ex", Gain: -1,
		Details: []string{"Cost\t1 ex", "Worth now\t1 ex", "No outcome makes a profit."}}
	v, ok := craftTipFor(loss)
	want := craftTipView{Title: "Exalted Orb", Right: "−1 ex", Gain: -1, Lines: []craftTipLine{
		{Label: "Cost", Value: "1 ex"}, {Label: "Worth now", Value: "1 ex"}, {Label: "No outcome makes a profit."}}}
	if !ok || !reflect.DeepEqual(v, want) {
		t.Errorf("loss row: %+v %v\nwant %+v", v, ok, want)
	}
	nv := CraftLine{Kind: CraftStep, Text: "Greater Exalted Orb with Omen of Sinistral Exaltation", Cost: "54% not valued",
		Details: []string{"Cost\t5.67 ex"}}
	if v, ok := craftTipFor(nv); !ok || v.Title != nv.Text || v.Right != "54% not valued" || v.Gain != 0 {
		t.Errorf("not valued row: %+v %v", v, ok)
	}
	// A row without details has no tooltip, title or not.
	if _, ok := craftTipFor(CraftLine{Kind: CraftStep, Text: "Reforge", Cost: "nothing to mark"}); ok {
		t.Error("a row without details has a tooltip")
	}
}

// A step row carries the listing row's class, so the same hover mark (the Slate band of
// .lrow:hover, .hovered in screenshots) marks it, set and cleared by GTK's hover state like a
// listing row's.
func TestCraftRowHoverMark(t *testing.T) {
	if got := craftRowClasses(CraftStep); !slices.Contains(got, "lrow") {
		t.Errorf("step row classes %q: no lrow", got)
	}
	for _, k := range []CraftLineKind{CraftVerdict, CraftFact, CraftDetail, CraftHeading, CraftNote, CraftProgress} {
		if slices.Contains(craftRowClasses(k), "lrow") {
			t.Errorf("kind %d is marked on hover", k)
		}
	}
	if css := buildCSS(); !strings.Contains(css, ".lrow:hover, .lrow.hovered { background-color: "+colSlate+"; }") {
		t.Error("the listing rows' hover rule is not in the stylesheet")
	}
}

func TestProfitAndRiskBesideVerdict(t *testing.T) {
	input := CraftAdvice{Lines: []CraftLine{
		{Kind: CraftVerdict, Text: "Recommendation"},
		{Kind: CraftDetail, Text: "Floor"},
		{Kind: CraftFact, Text: "Cost"},
		{Kind: CraftDetail, Text: "Breakdown"},
		{Kind: CraftFact, Text: "Profit", Summary: true},
		{Kind: CraftFact, Text: "Odds", Summary: true},
		{Kind: CraftFact, Text: "Downside", Summary: true},
		{Kind: CraftHeading, Text: "Other steps"},
	}}
	got := cloneAdvice(input)
	for i, index := range []int{0, 1, 4, 5, 6, 2, 3, 7} {
		if got.Lines[i].Text != input.Lines[index].Text {
			t.Fatalf("row %d: %v", i, got.Lines)
		}
	}
}

func TestCraftPages(t *testing.T) {
	vm := &viewModel{Panel: panelCrafts, Unit: price.UnitDivine}
	lines := []CraftLine{
		{Kind: CraftVerdict, Text: "Keep it."},
		{Kind: CraftStep, Text: "Divine Orb", Page: "Rolls"},
		{Kind: CraftStep, Text: "Incurable Hide", Page: "Marks", Cost: "1 div", Details: []string{"Example"}},
		{Kind: CraftStep, Text: "Vaal Orb", Page: "Finish"},
		{Kind: CraftStep, Text: "Ancient Rib", Page: "Bones"},
		{Kind: CraftStep, Text: "Blocked", Page: "Rolls"},
	}
	other := slices.Clone(lines)
	other[2].Cost = "20 ex"
	a := CraftAdvice{Lines: lines, ByUnit: map[price.Unit][]CraftLine{price.UnitExalted: other}}
	run, _ := vm.craftStart()
	vm.craftDone(run, a)
	lines[0].Text = "changed"
	other[2].Details[0] = "changed"
	if got := vm.craftPages(); !slices.Equal(got, []string{"", "Rolls", "Marks", "Finish", "Bones"}) {
		t.Fatalf("tabs %v", got)
	}
	if got := vm.craftPageLines(); len(got) != 1 || got[0].Text != "Keep it." {
		t.Fatalf("advice %v", got)
	}
	if !vm.selectCraftPage(1) || len(vm.craftPageLines()) != 2 || !vm.selectCraftPage(2) {
		t.Fatal("failed to isolate pages")
	}
	vm.Unit = price.UnitExalted
	if got := vm.craftPageLines(); len(got) != 1 || got[0].Cost != "20 ex" || got[0].Details[0] != "Example" {
		t.Fatalf("unit or copy %v", got)
	}
	if _, ok := vm.craftStart(); ok || vm.selectCraftPage(5) || vm.selectCraftPage(-1) {
		t.Error("unexpected run or selection")
	}
	vm.Panel = panelListings
	if vm.selectCraftPage(0) {
		t.Error("intercepted number outside Crafts")
	}
	for i := range 5 {
		if cmd, _ := ordinaryKey(uint('1' + i)); cmd != keyCraftFirst+keyCommand(i) {
			t.Errorf("shortcut %d: %v", i, cmd)
		}
	}
}
