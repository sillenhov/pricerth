package ui

// cssStyle is the overlay's GTK4 stylesheet: a dark, bronze-framed panel in the
// spirit of Path of Exile's item tooltips, with the price as the largest text.
const cssStyle = `
window.pricerth {
    background-color: transparent;
}

.overlay {
    background-color: rgba(13, 11, 9, 0.98);
    border: 1px solid #6b5634;
    border-radius: 6px;
    box-shadow: inset 0 0 0 1px rgba(255, 220, 160, 0.05);
    color: #d8cfbd;
    font-family: "Noto Sans", "DejaVu Sans", "Cantarell", sans-serif;
}

/* ---- header: item name in its rarity colour ---- */

.header {
    padding: 10px 14px 8px 14px;
    background-image: linear-gradient(to bottom, rgba(70, 52, 30, 0.45), rgba(13, 11, 9, 0));
    border-bottom: 1px solid #3a2e1e;
    border-radius: 6px 6px 0 0;
}

.item-name {
    font-family: "Fontin SmallCaps", "Fontin", "Noto Serif", "DejaVu Serif", serif;
    font-size: 16px;
    font-weight: bold;
    color: #c8c8c8;
}
.item-name.unique   { color: #af6025; }
.item-name.rare     { color: #ffff77; }
.item-name.magic    { color: #8888ff; }
.item-name.gem      { color: #1ba29b; }
.item-name.currency { color: #aa9e82; }
.item-name.card     { color: #0ebaff; }
.item-name.normal   { color: #c8c8c8; }
.item-name.plain    { color: #d8cfbd; }

.item-sub {
    font-size: 11px;
    color: #8f8574;
}

.badge {
    font-size: 9px;
    font-weight: bold;
    letter-spacing: 1px;
    padding: 0 4px;
    border-radius: 3px;
    border: 1px solid #4a3f30;
    color: #b8ab92;
}
.badge-corrupted, .badge-twice-corrupted { color: #e0453a; border-color: #7a2620; }
.badge-sanctified { color: #e8d48a; border-color: #6b5a26; }
.badge-mirrored   { color: #9fd0ff; border-color: #2e5070; }
.badge-fractured  { color: #a29162; border-color: #5a4e30; }
.badge-unidentified { color: #d0644f; border-color: #6a3228; }

/* ---- body ---- */

.body {
    padding: 10px 14px 10px 14px;
}

.status-text {
    font-size: 13px;
    font-style: italic;
    color: #9a8f7c;
}

.headline {
    margin-bottom: 4px;
}

.headline-value {
    font-family: "Fontin SmallCaps", "Fontin", "Noto Serif", "DejaVu Serif", serif;
    font-size: 34px;
    font-weight: bold;
    color: #f4e7c5;
}

.headline-unit {
    font-family: "Fontin SmallCaps", "Fontin", "Noto Serif", "DejaVu Serif", serif;
    font-size: 17px;
    color: #c9a961;
}
.headline-unit.unit-divine  { color: #e2c06a; }
.headline-unit.unit-exalted { color: #cbbfa6; }
.headline-unit.unit-chaos   { color: #c98d5a; }

.headline-none {
    font-family: "Fontin SmallCaps", "Fontin", "Noto Serif", "DejaVu Serif", serif;
    font-size: 20px;
    color: #9a8f7c;
}

.per-unit {
    font-size: 12px;
    color: #b8a57a;
}

.summary {
    font-size: 12px;
    color: #9a8f7c;
}

.confidence { font-size: 12px; font-weight: bold; }
.conf-high   { color: #7fbf6a; }
.conf-medium { color: #d9a441; }
.conf-low    { color: #d0644f; }
.conf-none   { color: #7a7266; }

.error-text {
    font-size: 13px;
    color: #e07060;
}

/* ---- per-source rows ---- */

.sources {
    margin-top: 4px;
    padding-top: 7px;
    border-top: 1px solid #2c241a;
}

.dot { font-size: 10px; }
.dot-failed { color: #d0644f; font-weight: bold; }
.dot-empty  { color: #6b6356; }

.src-name {
    font-size: 12px;
    color: #cfc6b4;
}

.src-price {
    font-size: 12px;
    font-weight: bold;
    color: #ebdfc3;
    font-feature-settings: "tnum";
}

.src-detail {
    font-size: 11px;
    color: #857c6d;
}
.src-detail.src-error { color: #c86a58; }

.src-note {
    font-size: 11px;
    font-style: italic;
    color: #918775;
    margin-top: -2px;
    margin-bottom: 2px;
}

/* ---- warnings ---- */

.warnings {
    margin-top: 4px;
}

.warning {
    font-size: 11px;
    color: #c99a4a;
}

/* ---- button ---- */

button.trade-button {
    margin-top: 6px;
    padding: 4px 10px;
    min-height: 0;
    background-image: none;
    background-color: #2a2117;
    border: 1px solid #6b5634;
    border-radius: 4px;
    box-shadow: none;
    color: #ead9ad;
    font-size: 12px;
    font-weight: bold;
}
button.trade-button:hover {
    background-color: #3b2e1e;
    border-color: #9a7c48;
    color: #fff1cc;
}
button.trade-button:active {
    background-color: #1c160f;
}

/* ---- equivalents and listings ---- */

.equiv-sign { font-size: 12px; color: #8f8574; }

button.equiv-button, button.listings-toggle {
    padding: 0 3px;
    min-height: 0;
    min-width: 0;
    background-image: none;
    background-color: transparent;
    border: none;
    box-shadow: none;
    color: #c9a961;
    font-size: 12px;
}
button.equiv-button:hover, button.listings-toggle:hover {
    background-color: #2a2117;
    color: #fff1cc;
}
button.listings-toggle { font-weight: bold; padding-left: 0; }

.listings {
    margin-top: 2px;
}

.verdict-summary { font-size: 12px; font-weight: bold; color: #d9a441; margin-top: 2px; }
.listing-more { font-size: 10px; font-style: italic; color: #6b6356; }
.listing-verdict { font-size: 11px; font-weight: bold; color: #cfc6b4; }
.l-head { font-size: 9px; letter-spacing: 1px; color: #6b6356; }
.l-value {
    font-size: 12px;
    font-weight: bold;
    color: #ebdfc3;
    font-feature-settings: "tnum";
}
.l-match { font-size: 12px; font-weight: bold; font-feature-settings: "tnum"; }
.match-high { color: #7fbf6a; }
.match-mid  { color: #d9a441; }
.match-low  { color: #d0644f; }
.l-arrow { font-size: 11px; color: #d8cfbd; }
.arrow-better { color: #7fbf6a; }
.arrow-worse  { color: #d0644f; }
.l-age, .l-stock { font-size: 11px; color: #857c6d; }
.l-tag { font-size: 9px; font-weight: bold; color: #c99a4a; }
.l-dim { opacity: 0.5; }
.l-strike { text-decoration: line-through; }

scrolledwindow undershoot, scrolledwindow overshoot { background: none; }

/* ---- listing tooltip ---- */

.tip { padding: 8px 10px; color: #d8cfbd; font-size: 11px; }
.tip-inline { margin-top: 6px; border: 1px solid #3a2e1e; border-radius: 4px; }
.tip-title { font-size: 14px; font-weight: bold; color: #c8c8c8; }
.tip-title.unique { color: #af6025; }
.tip-title.rare   { color: #ffff77; }
.tip-title.magic  { color: #8888ff; }
.tip-sub, .tip-meta { font-size: 11px; color: #8f8574; }
.tip-meta { color: #b8a57a; }
.tip-summary { font-size: 12px; font-weight: bold; color: #e2c06a; margin-top: 2px; }
.tip-props { margin-top: 4px; padding-top: 4px; border-top: 1px solid #2c241a; }
.tip-mods  { margin-top: 4px; padding-top: 4px; border-top: 1px solid #2c241a; }
.tip-prop-name { color: #9a8f7c; }
.tip-prop-mine { color: #857c6d; font-feature-settings: "tnum"; }
.tip-prop-theirs { font-weight: bold; font-feature-settings: "tnum"; }
.tip-mod { color: #d8cfbd; }
.tip-tag { font-size: 9px; color: #c99a4a; border: 1px solid #4a3f30; border-radius: 3px; padding: 0 3px; }
.tip-delta { font-feature-settings: "tnum"; }
.tip-banner { font-size: 12px; font-weight: bold; color: #d0644f; }
.tip-tag-key { color: #e2a83a; border-color: #8a6a28; font-weight: bold; }
.tip-tag-trash { color: #6b6356; }
.tip-trash { opacity: 0.45; text-decoration: line-through; }
.tip-dim { opacity: 0.5; }
.diff-better { color: #7fbf6a; }
.diff-worse, .diff-missing { color: #d0644f; }
.diff-extra { color: #6fb0d8; }
.diff-same { color: #d8cfbd; }
.diff-absent { color: #6b6356; }

/* ---- footer ---- */

.footer {
    padding: 5px 14px 7px 14px;
    border-top: 1px solid #2a241c;
}

.footer-text {
    font-size: 10px;
    color: #6b6356;
}

tooltip, tooltip.background {
    background-color: rgba(13, 11, 9, 0.97);
    border: 1px solid #6b5634;
    color: #d8cfbd;
}
`
