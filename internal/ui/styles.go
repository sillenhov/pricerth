package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Design tokens (overlay spec §4) and the GTK4 stylesheet built from them.

// Colours.
const (
	colSoot      = "#15181C" // panel background
	colSlate     = "#1E2329" // raised surfaces: band base, hovered row, key-caps, tooltip
	colSeam      = "#2E353D" // the two hairlines, key-cap outline
	colBone      = "#E6DFD0" // primary text, the price numeral
	colAsh       = "#C5BEAF" // secondary text
	colBrass     = "#DFB969" // unit word, key-cap letters, open panel's underline, focus ring
	colVerdigris = "#83CEAB" // a compared value higher than yours
	colRust      = "#F08C78" // a compared value lower than yours, cautions' marker
)

// rarityColours are the item name colours, by rarityClass.
var rarityColours = []struct{ class, hex string }{
	{"normal", "#D4D4D4"},
	{"magic", "#AEAFFF"},
	{"rare", "#FFFF77"},
	{"unique", "#F39956"},
	{"currency", "#D2C29C"},
	{"gem", "#52CEC7"},
}

// bandTint is how much of the rarity colour is mixed into the band's Slate.
const bandTint = 0.10

// Prefer a regular-width interface face. Keep the bundled fallback for
// installations without a desktop font collection.
const (
	fontSerifSC = `"Vollkorn SC", "Vollkorn", serif`
	fontSerif   = `"Vollkorn", serif`
	fontSans    = `"Noto Sans", "DejaVu Sans", "Barlow Semi Condensed", sans-serif`
)

// Widths (spec §4.3).
const (
	overlayWidth     = 440 // the window
	overlayWideWidth = 540 // while a panel is open
	padX             = 18  // left and right padding of every block
)

// Motion (spec §4.4): the price fades in once; panels open and close at
// once.
const priceFadeMs = 150

func hexRGB(hex string) (r, g, b float64) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)
}

// rgb01 is a colour as cairo wants it.
func rgb01(hex string) (r, g, b float64) {
	r, g, b = hexRGB(hex)
	return r / 255, g / 255, b / 255
}

// mixHex is base mixed with t of over: mixHex(Slate, rare, bandTint).
func mixHex(base, over string, t float64) string {
	br, bg, bb := hexRGB(base)
	or, og, ob := hexRGB(over)
	mix := func(a, b float64) int { return int(math.Round(a*(1-t) + b*t)) }
	return fmt.Sprintf("#%02X%02X%02X", mix(br, or), mix(bg, og), mix(bb, ob))
}

// cssStyle is the stylesheet. GTK's CSS: content-box sizes, no flexbox.
var cssStyle = buildCSS()

func buildCSS() string {
	var b strings.Builder
	r := strings.NewReplacer(
		"SOOT", colSoot, "SLATE", colSlate, "SEAM", colSeam, "BONE", colBone, "ASH", colAsh,
		"BRASS", colBrass, "VERDIGRIS", colVerdigris, "RUST", colRust,
		"SERIFSC", fontSerifSC, "SERIF", fontSerif, "SANS", fontSans,
		"PADX", strconv.Itoa(padX), "FADEMS", strconv.Itoa(priceFadeMs),
	)
	b.WriteString(r.Replace(baseCSS + targetCSS))
	for _, c := range rarityColours {
		fmt.Fprintf(&b, ".band.%s { background-color: %s; }\n", c.class, mixHex(colSlate, c.hex, bandTint))
		fmt.Fprintf(&b, ".item-name.%s, .tip-title.%s { color: %s; }\n", c.class, c.class, c.hex)
	}
	return b.String()
}

const baseCSS = `
window.rune-layer, window.rune-layer > * { background: transparent; box-shadow: none; border: 0; }
window.pricerth { background-color: transparent; }
scrolledwindow.clamp, scrolledwindow.clamp > viewport { background: none; }
scrolledwindow undershoot, scrolledwindow overshoot { background: none; }

.overlay {
    background-color: SOOT;
    border: 1px solid SEAM;
    border-radius: 6px;
    color: BONE;
    font-family: SANS;
    font-size: 15px;
    font-weight: 400;
}

/* ---- band ---- */
.band {
    background-color: SLATE;
    border-bottom: 1px solid SEAM;
    border-radius: 6px 6px 0 0;
    padding: 10px PADXpx 10px PADXpx;
}
.item-name { font-family: SERIFSC; font-weight: 600; font-size: 18px; }
.item-name.plain { color: ASH; font-family: SANS; } /* "pricerth": lower case, not small caps */
.band-facts { color: ASH; font-family: SANS; font-size: 15px; }

/* ---- answer ---- */
.answer { padding: 10px PADXpx 10px PADXpx; }
.qualifier { color: BONE; font-size: 18px; font-weight: 600; }
.numeral {
    font-family: SANS;
    font-weight: 700;
    font-size: 46px;
    line-height: 1.0;
    color: BONE;
    font-feature-settings: "lnum" 1, "pnum" 1;
}
.unit-word { color: BRASS; font-size: 18px; font-weight: 600; }
@keyframes pricefade { from { opacity: 0; } to { opacity: 1; } }
.fade-in { animation: pricefade FADEMSms ease-out; }

button.other-unit {
    background: none; border: none; box-shadow: none; border-radius: 0;
    padding: 0; margin: 0; min-height: 0; min-width: 0;
}
button.other-unit label {
    color: ASH; font-size: 16px; font-weight: 500;
    font-feature-settings: "lnum" 1, "tnum" 1;
}
button.other-unit:hover label { color: BONE; }

.meaning { color: BONE; font-size: 16px; font-weight: 500; line-height: 1.25; }
.evidence { color: ASH; font-size: 15px; line-height: 1.25; font-feature-settings: "tnum" 1; }
.checking { color: ASH; font-size: 16px; font-weight: 500; }
.small-headline { font-family: SANS; font-weight: 700; font-size: 24px; color: BONE; }
.message { color: BONE; font-size: 16px; font-weight: 500; line-height: 1.25; }
.hint { color: ASH; font-size: 15px; line-height: 1.25; }

.asks { border-top: 1px solid SEAM; padding-top: 7px; padding-bottom: 4px; }
.ask-heading { color: ASH; font-size: 15px; font-weight: 500; padding-bottom: 2px; }
.ask-label, .ask-count { color: BONE; font-size: 16px; font-feature-settings: "tnum" 1; }
.ask-price { color: BONE; font-size: 17px; font-weight: 600; font-feature-settings: "tnum" 1; }
.own-ask { color: VERDIGRIS; font-size: 16px; font-weight: 500; }
.trust { border-top: 1px solid SEAM; padding-top: 7px; margin-top: 2px; }
.trust-level { color: BRASS; font-size: 16px; font-weight: 600; }
.trust-text { color: ASH; font-size: 16px; }

.caution { color: BONE; font-size: 15px; line-height: 1.25; }
.caution-mark { background-color: RUST; min-width: 5px; min-height: 5px; }

/* ---- actions ---- */
.actions {
    border-top: 1px solid SEAM;
    min-height: 40px;
    padding: 0 10px 0 10px;
}
button.action {
    background: none; border: none; box-shadow: none; border-radius: 0;
    padding: 0 8px; margin: 0; min-height: 40px; min-width: 0;
}
.compact button.action { padding: 0 4px; }
button.target-button.pin-control { min-width: 65px; }
.filter-panel { padding: 0 PADXpx; }
.filter-row { padding: 4px 5px 4px 6px; border-bottom: 1px solid SEAM; }
.filter-row.modified { background: SLATE; box-shadow: inset 3px 0 BRASS; }
.filter-head { padding: 3px 5px 3px 6px; border-bottom: 1px solid SEAM; }
button.target-button.filter-adjust { min-width: 18px; }
button.filter-adjust .target-button-label { font-size: 18px; }
.filter-panel button:disabled { opacity: 0.53; }
.pin-active { color: VERDIGRIS; font-size: 15px; font-weight: 600; }
button.close-control { min-width: 17px; }
button.close-control .target-button-label { font-size: 19px; }
button.action .action-label { color: ASH; font-size: 15px; font-weight: 500; }
button.action:hover .action-label, button.action.open .action-label { color: BONE; }
button.action.open { box-shadow: inset 0 -2px BRASS; }
.keycap {
    min-width: 16px; min-height: 16px;
    background-color: SLATE;
    border: 1px solid SEAM;
    border-radius: 3px;
    color: BRASS;
    font-size: 14px;
    font-weight: 500;
}

/* ---- panels ---- */
.panel { padding: 8px 0 12px 0; }
.group-heading { color: BRASS; font-size: 15px; font-weight: 600; }
.lhead { min-height: 26px; padding: 0 PADXpx 0 PADXpx; }
.lrow { min-height: 26px; padding: 0 PADXpx 0 0; }
.lrow:hover, .lrow.hovered { background-color: SLATE; } /* .hovered: the row a screenshot shows the tooltip of */
.sets-bar { min-width: 3px; margin-right: 15px; }
.sets-bar.on { background-color: BRASS; }
.l-price { color: BONE; font-size: 16px; font-weight: 600; font-feature-settings: "lnum" 1, "tnum" 1; }
.l-unit { color: ASH; font-size: 14px; }
.l-gap, .l-match, .l-age { color: ASH; }
.l-match, .l-age { font-weight: 500; font-feature-settings: "lnum" 1, "tnum" 1; }
.l-age.stuck { color: BONE; }
.l-unsold { color: ASH; font-size: 14px; }
.lrow.left-out label { color: ASH; }
.more-below { color: ASH; min-height: 26px; padding: 0 PADXpx 0 PADXpx; }
.more-below.fold { background-color: SOOT; } /* over the bottom of the scrolled area */

.details { padding: 0 PADXpx 0 PADXpx; }
.detail-heading { color: BRASS; font-size: 15px; font-weight: 600; margin-top: 8px; }
.detail-text { color: ASH; font-size: 15px; line-height: 1.25; font-feature-settings: "tnum" 1; }

.drv-label { color: BONE; font-size: 15px; }
.drv-key { color: BRASS; font-size: 14px; }
.drv-amount { color: ASH; font-size: 15px; font-feature-settings: "lnum" 1, "tnum" 1; }
.drv-ignored { color: ASH; font-size: 14px; }

.crafts { padding: 0; } /* each line has padX itself; a step row (lrow) spans the panel for its hover band */
.craft-nav { padding: 0 16px 10px 16px; }
button.craft-tab {
    background: none; box-shadow: none; border: 1px solid SEAM;
    border-radius: 4px; padding: 0 4px; margin: 0; min-height: 30px; min-width: 0;
}
button.craft-tab:hover, button.craft-tab.selected { background-color: SLATE; }
button.craft-tab.selected { border-color: BRASS; }
.craft-tab-label { font-size: 15px; font-weight: 500; color: ASH; }
button.craft-tab:hover .craft-tab-label { color: BONE; }
button.craft-tab.selected .craft-tab-label { color: BRASS; font-weight: 600; }
.craft-hint { color: ASH; font-size: 15px; line-height: 1.22; }
.craft-verdict { color: BONE; font-size: 17px; font-weight: 600; line-height: 1.25; }
.craft-progress { color: ASH; font-size: 16px; }
.craft-status { color: ASH; font-size: 15px; }
.craft-heading { color: BRASS; font-size: 15px; font-weight: 600; }
.craft-step { color: BONE; font-size: 16px; font-weight: 500; line-height: 1.24; }
.craft-fact { color: ASH; font-size: 15px; }
.craft-detail { color: ASH; font-size: 15px; line-height: 1.25; }
.craft-note { color: ASH; font-size: 14px; line-height: 1.25; }
.craft-value { color: BONE; font-size: 15px; font-feature-settings: "lnum" 1, "tnum" 1; }
.craft-cost { color: BONE; font-size: 16px; font-weight: 500; font-feature-settings: "lnum" 1, "tnum" 1; }
.craft-value.gain, .craft-cost.gain { color: VERDIGRIS; }
.craft-value.loss, .craft-cost.loss { color: RUST; }
.craft-tip-line { color: ASH; font-size: 15px; }
.craft-tip-value { color: BONE; font-size: 15px; font-feature-settings: "lnum" 1, "tnum" 1; }

/* ---- comparison tooltip ---- */
/* The hover popover only places the frame: no theme box around it. */
popover.hover-tip, popover.hover-tip > contents {
    background: none;
    border: none;
    border-radius: 0;
    box-shadow: none;
    margin: 0;
    padding: 0;
    min-width: 0;
    min-height: 0;
}
popover.hover-tip > arrow { background: none; border: none; min-width: 0; min-height: 0; }
.tip {
    background-color: SLATE;
    padding: 12px 14px 12px 14px;
    font-family: SANS;
    font-size: 15px;
    color: BONE;
}
.tip-inline { border: 1px solid SEAM; }
.tip-title { font-family: SERIFSC; font-weight: 600; font-size: 16px; }
.tip-price { color: BONE; font-feature-settings: "lnum" 1, "tnum" 1; }
.tip-info { color: ASH; }
.tip-table { margin-top: 10px; }
.tip-colhead { color: BRASS; font-weight: 600; font-size: 14px; }
.tip-label { color: BONE; }
.tip-yours { color: ASH; font-feature-settings: "lnum" 1, "tnum" 1; }
.tip-theirs { color: ASH; font-feature-settings: "lnum" 1, "tnum" 1; }
.tip-theirs.higher, .tip-theirs.lower { font-weight: 600; }
.tip-theirs.higher { color: VERDIGRIS; }
.tip-theirs.lower { color: RUST; }
.tip-reason { color: BONE; margin-top: 10px; }
.listing-header { padding: 0 PADXpx 4px PADXpx; border-bottom: 1px solid SEAM; }
.listing-header label { color: ASH; font-size: 14px; font-weight: 600; }
button.other-unit .keycap { font-size: 14px; color: BRASS; }
.craft-summary .craft-fact { color: BONE; font-weight: 500; }
.craft-summary .craft-value { font-size: 16px; font-weight: 600; }
.craft-summary-end { border-bottom: 1px solid SEAM; padding-bottom: 5px; margin-bottom: 4px; }
.more-below.fold { color: BRASS; font-weight: 500; }
.tip-note { color: ASH; font-size: 14px; margin-top: 8px; }
`

const targetCSS = `
.history-bar trough { min-height: 9px; background: SOOT; border: 0; border-radius: 3px; }
.history-bar progress { margin: 0; min-width: 0; min-height: 9px; background: VERDIGRIS; border: 0; border-radius: 3px; }
.history-bar.active progress { background: BRASS; }
.desk-callout { color: VERDIGRIS; background-color: SLATE; font-size: 17px; font-weight: 600; line-height: 1.25; padding: 10px 12px; border-left: 3px solid VERDIGRIS; border-radius: 4px; }
.overlay.large .desk-callout { font-size: 20px; }
.workspace-nav { padding: 8px 14px; }
.workspace-nav button.target-button { padding: 4px 6px; min-height: 23px; }
.workspace-pane .target-amount, .numeral { font-feature-settings: "tnum" 1; }
.overlay button:focus-visible, .overlay entry:focus-within { outline: 2px solid BONE; outline-offset: 1px; }
.workspace-nav button:focus-visible, .workspace-pane button:focus-visible, .workspace-pane entry:focus-within { outline: 2px solid BONE; outline-offset: 1px; }
.workspace-pane .target-warning, .workspace-pane .target-text { line-height: 1.32; }
.workspace-pane .target-head { font-weight: 650; }
button.slot {border-radius: 4px; background: SLATE; padding: 5px 3px; border: 1px solid #49515b;}
button.slot:hover, button.slot.active, button.slot:focus-visible {border-color: BRASS;box-shadow:inset 0 0 0 1px BRASS;}
button.slot .target-caption {color: BRASS;}
button.gear {padding: 10px 12px; border-color:#907746;}
.gear .item-magic {color:#b4bdff;}
.gear .item-rare {color:#ffff91;}
.slot .target-button-label {font-size:16px; font-weight:600;}
.gear .target-button-label {font-size:19px;}
.overlay.large .slot .target-button-label {font-size:19px;}
.workspace-nav button.target-grade.active { background: BRASS; border-color: BRASS; }
.workspace-nav button.target-grade.active .target-button-label { color: SOOT; font-weight: 600; }
.workspace-pane .target-caption { color: BONE; line-height: 1.32; }
.workspace-pane .target-amount { font-size: 17px; font-feature-settings: "tnum" 1; }
.workspace-pane .target-caption, .workspace-pane .target-text, .workspace-pane .target-button-label, .workspace-pane .target-warning, .workspace-nav .target-button-label { font-size: 16px; }
.workspace-pane .target-head { font-size: 18px; margin-top: 6px; }
.workspace-pane button.desk-primary { background: BRASS; border-color: BRASS; padding: 6px 10px; }
.workspace-pane button.desk-primary:hover { background: BONE; }
.workspace-pane .desk-primary .target-button-label { color: SOOT; font-weight: 600; }
.workspace-pane entry.target-search placeholder { opacity: 1; color: ASH; }
.workspace-pane entry.target-search, .workspace-pane entry.target-search text { font-size: 16px; }
.workspace-pane, .workspace-pane.target-left { padding: 14px 18px; }
.overlay.dim { opacity: 0.94; }
.overlay.large .target-caption, .overlay.large .target-text, .overlay.large .target-step-text, .overlay.large .target-amount,
.overlay.large .target-button-label, .overlay.large .target-current, .overlay.large entry.target-search, .overlay.large .target-warning { font-size: 18px; }
.overlay.large .target-head, .overlay.large .target-side, .overlay.large .target-title { font-size: 20px; }
.workspace-pane.fixed-gear { padding-bottom: 0; }
.target-panel { border-top: 1px solid SEAM; }
.target-left { padding: 10px 0 0 18px; border-right: 1px solid SEAM; }
.target-right { padding: 10px 12px 0 14px; }
.target-body { padding-right: 16px; }
.target-title { color: BONE; font-size: 19px; font-weight: 600; }
.target-head, .target-side { color: BRASS; font-size: 16px; font-weight: 600; margin-top: 4px; }
.target-caption { color: ASH; font-size: 15px; line-height: 1.24; }
.target-amount { color: BONE; font-size: 16px; font-weight: 600; font-feature-settings: "tnum" 1; }
.target-index { min-width: 22px; min-height: 22px; color: BRASS; background: SLATE; border-radius: 4px; font-weight: 600; }
.target-step { padding: 3px 0; }
.target-step-text { color: BONE; font-weight: 500; font-size: 16px; line-height: 1.23; }
.target-facts { background-color: SLATE; border-radius: 4px; padding: 9px 10px; margin: 4px 0; }
.target-warning { color: BRASS; font-size: 15px; line-height: 1.2; }
entry.target-search {
  background: SLATE; color: BONE; border: 1px solid SEAM; border-radius: 5px;
  padding: 0 9px; min-height: 34px; font: inherit; outline: none; box-shadow: none;
}
entry.target-search:focus-within { border-color: BRASS; }
entry.target-search text { color: BONE; }
entry.target-search placeholder { color: ASH; }
button.target-button {
  background: none; border: 1px solid transparent; padding: 2px 6px; border-radius: 4px; box-shadow: none; min-height: 24px; min-width: 0;
}
button.target-button { border-color: SEAM; background-color: SLATE; }
button.target-button:hover, button.target-grade.active { border-color: BRASS; background-color: SLATE; }
.target-button-label { color: BONE; font-size: 15px; font-weight: 500; }
.target-tier .target-button-label,.target-grade.active .target-button-label { color: BRASS; }
.target-picked { background-color: SLATE; border-radius: 4px; padding: 3px 5px 3px 0; }
.target-choice { padding: 2px 3px 2px 7px; border-bottom: 1px solid SEAM; }
button.intent-keep { border-color: VERDIGRIS; }
button.intent-keep .target-button-label { color: VERDIGRIS; }
button.intent-remove { border-color: RUST; }
button.intent-remove .target-button-label { color: RUST; }
button.intent-add { border-color: BRASS; }
button.intent-add .target-button-label { color: BRASS; }
.target-text { color: BONE; font-size: 15px; line-height: 1.18; }
.target-current { color: VERDIGRIS; font-size: 14px; font-weight: 500; }
`
