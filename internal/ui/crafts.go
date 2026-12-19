package ui

import (
	"context"
	"slices"
	"strings"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

// The Crafts panel's content (overlay spec §7.3). The craft advisor fills a
// CraftAdvice; the overlay only lays it out. Pure; no GTK.

// CraftLineKind says how a Crafts line looks (overlay spec §7.3; the craft
// spec §9 gives the words).
type CraftLineKind int

const (
	// CraftVerdict is the verdict: Bone 15 Medium, wraps.
	CraftVerdict CraftLineKind = iota
	// CraftHeading is a section heading ("Loses on average"):
	// sentence case, Ash 13 SemiBold.
	CraftHeading
	// CraftStep is a wrapping action with its cost or net figure on the
	// right. A short hint stays visible and Details appear on hover.
	CraftStep
	// CraftDetail is a line of text under the verdict: Ash 14, wraps.
	CraftDetail
	// CraftNote is a note at the end: Ash 12, wraps.
	CraftNote
	// CraftProgress is the status line while the advisor runs and nothing
	// is known yet, where the verdict will be: Ash 15. The overlay makes it
	// from the advisor's status text.
	CraftProgress
	// CraftFact is a label (Text, Ash 14) and a value (Cost, Bone 14, or
	// Verdigris/Rust by Gain) on one line.
	CraftFact
)

// craftStatus is the status line under advice so far (Ash 14, last); the
// overlay makes it.
const craftStatus CraftLineKind = 100

// CraftLine is one line of the Crafts panel.
type CraftLine struct {
	Page, Hint string // destination tab and second line under the action
	Kind       CraftLineKind
	Summary    bool   // expected profit or odds beneath the recommendation
	Text       string // fact: the label; step: the title
	// Indent indents the line by steps of 14 px; fact, detail and step lines
	// are indented one step whatever it says.
	Indent int
	Cost   string // the right column: a fact's value, a step's figure or words
	Gain   int    // +1 Cost is a gain (Verdigris), −1 a loss (Rust), 0 neither
	// Details are a step's lines, shown on hover; "label\tvalue" is laid out
	// as a fact.
	Details []string
}

// CraftAdvice is what the craft advisor returns for the panel.
type CraftAdvice struct {
	UpgradeOnly bool // a change of rarity has no supported resale estimate
	Finishes    []FinishPrice
	Lines       []CraftLine
	ByUnit      map[price.Unit][]CraftLine // same estimates, converted with the original rates
	// Retry runs the advisor again the next time the panel opens (the run
	// ended without advice, e.g. cancelled).
	Retry bool
}

// CraftStatus is the advisor's report while it runs: the status line, and
// the advice so far when there is new advice (nil otherwise).
type CraftStatus struct {
	Text   string
	Advice *CraftAdvice
}

// CraftsFunc runs the craft advisor for the checked item. It is called in a
// goroutine when the Crafts panel opens (again on a later opening only after
// an empty answer or one with Retry), with a context that closing the
// overlay cancels, and never with a nil result: Crafts is not offered when
// the check ended without one. The result is shared with the overlay, which
// keeps reading it: the advisor must only read it. report may be called any
// number of times, from any goroutine, until the function returns; later
// calls are ignored. The overlay copies what report is given before report
// returns, so the advisor may reuse its values.
type CraftsFunc func(ctx context.Context, res *price.Result, report func(CraftStatus)) CraftAdvice

// Text the overlay itself puts in the panel.
const (
	craftsStarting = "Working out the crafts…" // craft spec §9.4, before the first report
	craftsNone     = "No craft advice for this item."
)

type craftRun int

const (
	craftIdle craftRun = iota
	craftRunning
	craftDone
)

// craftState is the advisor's run as the panel shows it.
type craftState struct {
	page   string
	run    craftRun
	id     int          // the run's number (viewModel.runs)
	status string       // the latest status line
	sofar  *CraftAdvice // the latest advice handed over while running
	advice CraftAdvice  // the answer
}

// craftsOffered reports whether the overlay offers crafts for this item:
// exactly when it was given a crafts callback (Options.Crafts) for an item.
// Which items get one is the caller's rule (craft.Offered in main.go), not
// the overlay's.
func (vm *viewModel) craftsOffered() bool {
	return vm.crafts && vm.item != nil && !vm.noItem
}

// canCraft reports whether the Crafts action is shown: offered, and the
// check is done (with or without a price) and did not fail.
func (vm *viewModel) canCraft() bool {
	if !vm.craftsOffered() {
		return false
	}
	switch vm.state() {
	case stateFinal, stateNoPrice:
		// Not after a check that ended without a result: the advisor is
		// never called with a nil result.
		return vm.res != nil
	}
	return false
}

// priceAdvice is shown next to the estimate. The player starts the
// advisor explicitly because a thin market may require more trade searches.
func (vm *viewModel) priceAdvice() (action, verdict string) {
	if !vm.canCraft() || vm.quest() {
		return "", ""
	}
	if vm.craft.run == craftRunning {
		return "Checking craft value…", ""
	}
	if vm.craft.run != craftDone {
		if !vm.targets {
			return "Check craft options", ""
		}
		preview := craft.PreparationHint(vm.item, vm.mine())
		if preview != "" {
			preview = "Preview · " + preview
		}
		return "Check craft value", preview
	}
	if vm.craft.advice.Retry || len(vm.craft.advice.Lines) == 0 {
		return "Retry craft advice", ""
	}
	for _, line := range vm.craftLines() {
		switch line.Kind {
		case CraftVerdict:
			if verdict != "" {
				return "View craft advice", verdict
			}
			verdict = line.Text
			if vm.craft.advice.UpgradeOnly {
				return "View craft advice", verdict + " · resale value unknown"
			}
		case CraftFact:
			if verdict != "" && line.Summary && line.Cost != "" {
				return "View craft advice", verdict + "  " + line.Text + " " + line.Cost
			}
		case CraftHeading, CraftStep:
			return "View craft advice", verdict
		}
	}
	return "View craft advice", verdict
}

func (vm *viewModel) priceCard() bool {
	return !vm.desk.open && vm.Panel == panelNone && vm.state() == stateFinal
}

// craftStart reports whether the advisor must run now (the panel was opened):
// on the first opening, and again after a run that asked for a retry or
// returned nothing. It marks the run as started and numbers it: reports and
// answers carry that number, and an older run's are dropped.
func (vm *viewModel) craftStart() (run int, ok bool) {
	c := &vm.craft
	switch {
	case c.run == craftRunning:
		return 0, false
	case c.run == craftDone && !c.advice.Retry && len(c.advice.Lines) > 0:
		return 0, false
	}
	vm.runs++
	*c = craftState{run: craftRunning, id: vm.runs}
	return vm.runs, true
}

// craftReport takes a report from the advisor's run number run.
func (vm *viewModel) craftReport(run int, st CraftStatus) {
	c := &vm.craft
	if c.run != craftRunning || c.id != run {
		return
	}
	if st.Text != "" {
		c.status = st.Text
	}
	if st.Advice != nil {
		a := cloneAdvice(*st.Advice)
		c.sofar = &a
	}
}

// craftDone stores the answer of the advisor's run number run.
func (vm *viewModel) craftDone(run int, a CraftAdvice) {
	if vm.craft.run != craftRunning || vm.craft.id != run {
		return
	}
	page := vm.craft.page
	vm.craft = craftState{run: craftDone, id: run, advice: cloneAdvice(a)}
	if page != "" && slices.Contains(vm.craftPages(), page) {
		vm.craft.page = page
	}
}

// cloneAdvice is a deep copy of a: its lines and each line's Details, so an
// advisor that reuses its buffers does not change what the panel shows.
func cloneAdvice(a CraftAdvice) CraftAdvice {
	if a.ByUnit != nil {
		units := make(map[price.Unit][]CraftLine, len(a.ByUnit))
		for unit, ls := range a.ByUnit {
			units[unit] = cloneCraftLines(ls)
		}
		a.ByUnit = units
	}
	a.Finishes = slices.Clone(a.Finishes)
	a.Lines = cloneCraftLines(a.Lines)
	return a
}

func cloneCraftLines(in []CraftLine) []CraftLine {
	if in == nil {
		return nil
	}
	lines := make([]CraftLine, len(in))
	for i, l := range in {
		if l.Details != nil {
			l.Details = append([]string(nil), l.Details...)
		}
		lines[i] = l
	}
	// Keep any qualifications on the verdict first. Promote the net and
	// both probabilities together, ahead of the detailed cost breakdown.
	first := len(lines)
	for i, l := range lines {
		if l.Kind == CraftHeading || l.Kind == CraftStep {
			break
		}
		if l.Kind == CraftFact && first == len(lines) {
			first = i
		}
		if l.Kind == CraftFact && l.Summary {
			copy(lines[first+1:i+1], lines[first:i])
			lines[first] = l
			first++
		}
	}
	return lines
}

func (a CraftAdvice) inUnit(u price.Unit) []CraftLine {
	if ls := a.ByUnit[u]; len(ls) > 0 {
		return ls
	}
	return a.Lines
}

// craftLines is what the Crafts panel shows now.
func (vm *viewModel) craftLines() []CraftLine {
	c := vm.craft
	status := c.status
	if status == "" {
		status = craftsStarting
	}
	switch {
	case c.run != craftDone && c.sofar != nil:
		out := append([]CraftLine(nil), c.sofar.inUnit(vm.Unit)...)
		return append(out, CraftLine{Kind: craftStatus, Text: status})
	case c.run != craftDone:
		return []CraftLine{{Kind: CraftProgress, Text: status}}
	case len(c.advice.Lines) == 0:
		return []CraftLine{{Kind: CraftNote, Text: craftsNone}}
	}
	return c.advice.inUnit(vm.Unit)
}

// Keep the selector outside the scroll area. Pages are ordered by the
// advisor and exist only if this item actually has a choice there.
func (vm *viewModel) craftPages() []string {
	var pages []string
	for _, l := range vm.craftLines() {
		if l.Kind != craftStatus && !slices.Contains(pages, l.Page) {
			pages = append(pages, l.Page)
		}
	}
	return pages
}

func (vm *viewModel) craftPageLines() []CraftLine {
	var out []CraftLine
	for _, l := range vm.craftLines() {
		if l.Page == vm.craft.page || l.Kind == craftStatus {
			out = append(out, l)
		}
	}
	return out
}

func (vm *viewModel) selectCraftPage(index int) bool {
	if !vm.showingCrafts() {
		return false
	}
	pages := vm.craftPages()
	if index < 0 || index >= len(pages) || len(pages) < 2 {
		return false
	}
	vm.craft.page = pages[index]
	return true
}

// craftIndentPx is a line's indent: the kind's own (one step for fact,
// detail and step lines), or Indent steps when that is more.
func craftIndentPx(l CraftLine) int {
	steps := l.Indent
	switch l.Kind {
	case CraftFact, CraftDetail, CraftStep:
		if steps < 1 {
			steps = 1
		}
	}
	if steps < 0 {
		steps = 0
	}
	return steps * indentPx
}

// craftTipLine is a line of a step's hover tooltip: text alone, or a label
// and a value laid out as a fact.
type craftTipLine struct {
	Label string
	Value string
}

// craftTip is a step's Details as tooltip lines; nil when it has none.
func craftTip(details []string) []craftTipLine {
	var out []craftTipLine
	for _, d := range details {
		label, value, _ := strings.Cut(d, "\t")
		label, value = strings.TrimSpace(label), strings.TrimSpace(value)
		if label == "" && value == "" {
			continue
		}
		out = append(out, craftTipLine{Label: label, Value: value})
	}
	return out
}

// craftTipView is a step's hover tooltip: the row's text and right-hand
// text as its title line, then the step's Details.
type craftTipView struct {
	Title string
	Right string
	Gain  int
	Lines []craftTipLine
}

// craftTipFor is the tooltip of step row l; false when it has no Details.
func craftTipFor(l CraftLine) (craftTipView, bool) {
	lines := craftTip(l.Details)
	if len(lines) == 0 {
		return craftTipView{}, false
	}
	return craftTipView{Title: l.Text, Right: l.Cost, Gain: l.Gain, Lines: lines}, true
}

// craftRowClasses are the CSS classes of a line of kind k. A step row also
// has the listing row's class (lrow): the same hover mark, a Slate band
// across the panel while the pointer is on it (.hovered in screenshots).
func craftRowClasses(k CraftLineKind) []string {
	if k == CraftStep {
		return []string{craftClasses[k] + "-row", "lrow"}
	}
	return nil
}

// indentPx is one step of indent in the Details and Crafts panels.
const indentPx = 14

var craftClasses = map[CraftLineKind]string{
	CraftVerdict:  "craft-verdict",
	CraftHeading:  "craft-heading",
	CraftStep:     "craft-step",
	CraftDetail:   "craft-detail",
	CraftNote:     "craft-note",
	CraftProgress: "craft-progress",
	CraftFact:     "craft-fact",
	craftStatus:   "craft-status",
}

type FinishPrice struct {
	Name, Summary, Materials string
	Cost                     float64
	Known                    bool
	Samples                  int
	Low, High, Limit         float64
	Second                   string
	SecondCost               float64
	SecondKnown              bool
	Values                   []float64
}
