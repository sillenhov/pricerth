package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// NinjaBaseURL is poe.ninja.
const NinjaBaseURL = "https://poe.ninja"

// Ninja exchange overview types (currency-like items) and stash item overview
// types (uniques) for PoE2.
var (
	NinjaExchangeTypes = []string{
		"Currency", "Fragments", "Abyss", "UncutGems", "LineageSupportGems", "Essences",
		"SoulCores", "Idols", "Runes", "Ritual", "Expedition", "Delirium", "Breach",
		"Verisium", "Forgemarks",
	}
	NinjaUniqueTypes = []string{
		"UniqueWeapons", "UniqueArmours", "UniqueAccessories", "UniqueFlasks", "UniqueCharms",
		"UniqueJewels", "UniqueSanctumRelics", "UniqueTablets", "PrecursorTablets",
	}
)

// Ninja reads poe.ninja's PoE2 economy API.
type Ninja struct {
	Fetcher *Fetcher
	BaseURL string // NinjaBaseURL if empty
}

func (n *Ninja) base() string {
	if n.BaseURL != "" {
		return strings.TrimRight(n.BaseURL, "/")
	}
	return NinjaBaseURL
}

// NinjaCore is the reference block of a poe.ninja economy response. Rates map
// a currency id to how many of it one Primary is worth.
type NinjaCore struct {
	Items     []NinjaItem        `json:"items"`
	Rates     map[string]float64 `json:"rates"`
	Primary   string             `json:"primary"`
	Secondary string             `json:"secondary"`
}

// NinjaItem is item metadata (id, name, detail page slug).
type NinjaItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	DetailsID string `json:"detailsId"`
}

// per returns how many units of id one primary is worth.
func (c NinjaCore) per(id string) (float64, bool) {
	if id == c.Primary {
		return 1, true
	}
	r, ok := c.Rates[id]
	return r, ok && r > 0
}

// ToDivine converts a value in primary units to divines: one primary is
// worth per("divine") divines.
func (c NinjaCore) ToDivine(primaryValue float64) (float64, bool) {
	d, ok := c.per("divine")
	if !ok {
		return 0, false
	}
	return primaryValue * d, true
}

// PerDivine returns how many of id one divine is worth.
func (c NinjaCore) PerDivine(id string) float64 {
	d, ok1 := c.per("divine")
	x, ok2 := c.per(id)
	if !ok1 || !ok2 {
		return 0
	}
	return x / d
}

// NinjaExchangeOverview is /poe2/api/economy/exchange/current/overview.
type NinjaExchangeOverview struct {
	Core  NinjaCore           `json:"core"`
	Lines []NinjaExchangeLine `json:"lines"`
	Items []NinjaItem         `json:"items"`
}

// NinjaExchangeLine prices one currency-like item.
type NinjaExchangeLine struct {
	ID                 string  `json:"id"`
	PrimaryValue       float64 `json:"primaryValue"`
	VolumePrimaryValue float64 `json:"volumePrimaryValue"`
	MaxVolumeCurrency  string  `json:"maxVolumeCurrency"`
	MaxVolumeRate      float64 `json:"maxVolumeRate"`
}

// NinjaItemOverview is /poe2/api/economy/stash/current/item/overview.
type NinjaItemOverview struct {
	Core  NinjaCore       `json:"core"`
	Lines []NinjaItemLine `json:"lines"`
}

// NinjaItemLine prices one unique (one base / variant / corruption state).
type NinjaItemLine struct {
	ID           int     `json:"id"`
	Name         string  `json:"name"`
	BaseType     string  `json:"baseType"`
	Variant      string  `json:"variant"`
	Category     string  `json:"category"`
	DetailsID    string  `json:"detailsId"`
	PrimaryValue float64 `json:"primaryValue"`
	ListingCount int     `json:"listingCount"`
	Corrupted    bool    `json:"corrupted"`
}

// ExchangeOverview fetches one exchange overview type. The Response says whether it is a stale
// copy and how old.
func (n *Ninja) ExchangeOverview(ctx context.Context, league, typ string) (*NinjaExchangeOverview, *Response, error) {
	u := fmt.Sprintf("%s/poe2/api/economy/exchange/current/overview?league=%s&type=%s", n.base(), url.QueryEscape(league), url.QueryEscape(typ))
	var out NinjaExchangeOverview
	r, err := n.Fetcher.GetJSON(ctx, u, &out)
	if err != nil {
		return nil, nil, err
	}
	return &out, r, nil
}

// ItemOverview fetches one stash item overview type. The Response says whether it is a stale
// copy and how old.
func (n *Ninja) ItemOverview(ctx context.Context, league, typ string) (*NinjaItemOverview, *Response, error) {
	u := fmt.Sprintf("%s/poe2/api/economy/stash/current/item/overview?league=%s&type=%s", n.base(), url.QueryEscape(league), url.QueryEscape(typ))
	var out NinjaItemOverview
	r, err := n.Fetcher.GetJSON(ctx, u, &out)
	if err != nil {
		return nil, nil, err
	}
	return &out, r, nil
}

// Rates reads divine/exalted/chaos rates and every currency's divine value
// from the Currency overview.
func (n *Ninja) Rates(ctx context.Context, league string) (*Rates, error) {
	ov, resp, err := n.ExchangeOverview(ctx, league, "Currency")
	if err != nil {
		return nil, err
	}
	r := &Rates{
		Source:           NameNinja,
		ExaltedPerDivine: ov.Core.PerDivine("exalted"),
		ChaosPerDivine:   ov.Core.PerDivine("chaos"),
		Values:           map[string]float64{},
		Stale:            resp.Stale,
	}
	if r.ExaltedPerDivine <= 0 {
		return nil, fmt.Errorf("poe.ninja: no exalted rate in core %+v", ov.Core.Rates)
	}
	for _, l := range ov.Lines {
		if d, ok := ov.Core.ToDivine(l.PrimaryValue); ok && d > 0 {
			r.Values[l.ID] = d
		}
	}
	r.Values["divine"] = 1
	return r, nil
}

// Currency prices a currency-like item by exchange id (or, if id is empty, by
// name). category is the item's /data/static exchange category (e.g.
// "Ritual"; "" if unknown): when it maps to a poe.ninja overview type, that
// overview is asked first, which normally makes this one request. Otherwise,
// or if the item is not there, the overview types its class/name suggest are
// tried, then the others. Every response is cached, so a scan costs requests
// only once per cache period.
func (n *Ninja) Currency(ctx context.Context, league, id, name, class, category string) (*Quote, error) {
	types := ninjaExchangeTypesFor(name, class)
	if t := NinjaExchangeType(category, id); t != "" {
		types = withRest([]string{t}, types)
	}
	var firstErr error
	searched := 0
	for _, typ := range types {
		ov, resp, err := n.ExchangeOverview(ctx, league, typ)
		if err != nil {
			if stop := scanError(ctx, err); stop != nil {
				return nil, stop
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		searched++
		lineID := id
		if lineID == "" {
			lineID = findItemID(ov.Items, name)
			if lineID == "" {
				lineID = findItemID(ov.Core.Items, name)
			}
		}
		if lineID == "" {
			continue
		}
		for _, l := range ov.Lines {
			if l.ID != lineID {
				continue
			}
			d, ok := ov.Core.ToDivine(l.PrimaryValue)
			if !ok || d <= 0 {
				return nil, fmt.Errorf("poe.ninja: %s has no usable value", lineID)
			}
			vol, _ := ov.Core.ToDivine(l.VolumePrimaryValue)
			q := &Quote{
				Source:           NameNinja,
				Divine:           d,
				ExaltedPerDivine: ov.Core.PerDivine("exalted"),
				ChaosPerDivine:   ov.Core.PerDivine("chaos"),
				Volume:           vol,
				Name:             itemName(ov, lineID),
				URL:              NinjaExchangePageURL(league, typ, knownDetailsID(ov, lineID), knownName(ov, lineID)),
				Stale:            resp.Stale,
				StaleAge:         resp.Age,
			}
			return q, nil
		}
	}
	return nil, notFoundOr(searched, firstErr)
}

// Unique prices a unique by name and exact base type. Runeforged /
// Runemastered bases are separate lines with very different prices, so a
// line with another base is never used when the item's base is known. The
// line with the same corruption state is preferred.
func (n *Ninja) Unique(ctx context.Context, league, name, baseType, class string, corrupted bool) (*Quote, error) {
	var firstErr error
	searched := 0
	for _, typ := range ninjaUniqueTypesFor(class) {
		ov, resp, err := n.ItemOverview(ctx, league, typ)
		if err != nil {
			if stop := scanError(ctx, err); stop != nil {
				return nil, stop
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		searched++
		l := pickUniqueLine(ov.Lines, name, baseType, corrupted)
		if l == nil {
			continue
		}
		d, ok := ov.Core.ToDivine(l.PrimaryValue)
		if !ok || d <= 0 {
			return nil, fmt.Errorf("poe.ninja: %s has no usable value", l.Name)
		}
		label := l.Name + ", " + l.BaseType
		if l.Variant != "" {
			label += " (" + l.Variant + ")"
		}
		if l.Corrupted != corrupted {
			if l.Corrupted {
				label += " (corrupted)"
			} else {
				label += " (uncorrupted)"
			}
		}
		return &Quote{
			Source:           NameNinja,
			Divine:           d,
			ExaltedPerDivine: ov.Core.PerDivine("exalted"),
			ChaosPerDivine:   ov.Core.PerDivine("chaos"),
			Listings:         l.ListingCount,
			Name:             label,
			URL:              uniquePageURL(league, typ, l.DetailsID),
			Stale:            resp.Stale,
			StaleAge:         resp.Age,
		}, nil
	}
	return nil, notFoundOr(searched, firstErr)
}

// notFoundOr is ErrNotFound when at least one overview was searched, else the
// first error (the source is down rather than missing the item).
func notFoundOr(searched int, firstErr error) error {
	if searched > 0 || firstErr == nil {
		return ErrNotFound
	}
	return firstErr
}

// scanError decides whether a failed overview stops a type scan: HTTP errors
// for one type (e.g. 404) do not, network errors and cancellation do.
func scanError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var he *HTTPError
	if errors.As(err, &he) {
		return nil
	}
	return err
}

func pickUniqueLine(lines []NinjaItemLine, name, baseType string, corrupted bool) *NinjaItemLine {
	var cands []*NinjaItemLine
	for i := range lines {
		if fold(lines[i].Name) == fold(name) {
			cands = append(cands, &lines[i])
		}
	}
	if baseType != "" {
		var exact []*NinjaItemLine
		for _, c := range cands {
			if fold(c.BaseType) == fold(baseType) {
				exact = append(exact, c)
			}
		}
		cands = exact
	} else if len(cands) > 1 {
		// Several bases and no base to choose by: refuse to guess.
		bases := map[string]bool{}
		for _, c := range cands {
			bases[fold(c.BaseType)] = true
		}
		if len(bases) > 1 {
			return nil
		}
	}
	var best *NinjaItemLine
	for _, c := range cands {
		switch {
		case best == nil:
			best = c
		case (c.Corrupted == corrupted) != (best.Corrupted == corrupted):
			if c.Corrupted == corrupted {
				best = c
			}
		case c.ListingCount > best.ListingCount:
			best = c
		}
	}
	return best
}

func findItemID(items []NinjaItem, name string) string {
	for _, it := range items {
		if name != "" && fold(it.Name) == fold(name) {
			return it.ID
		}
	}
	return ""
}

// itemName is the display name of exchange id, or id itself if unknown.
func itemName(ov *NinjaExchangeOverview, id string) string {
	if n := knownName(ov, id); n != "" {
		return n
	}
	return id
}

// knownDetailsID is poe.ninja's page slug for exchange id from the
// overview's items, or "".
func knownDetailsID(ov *NinjaExchangeOverview, id string) string {
	for _, it := range append(ov.Items, ov.Core.Items...) {
		if it.ID == id && it.DetailsID != "" {
			return it.DetailsID
		}
	}
	return ""
}

// knownName is the display name of exchange id from the overview, or "".
func knownName(ov *NinjaExchangeOverview, id string) string {
	for _, it := range append(ov.Items, ov.Core.Items...) {
		if it.ID == id && it.Name != "" {
			return it.Name
		}
	}
	return ""
}

// uniquePageURL is the poe.ninja page of a unique line: the kebab-cased
// overview type and the line's detailsId, e.g.
// …/unique-armours/kaoms-heart-conqueror-plate.
func uniquePageURL(league, typ, details string) string {
	u := fmt.Sprintf("%s/poe2/economy/%s/%s", NinjaBaseURL, NinjaLeagueSlug(league), kebab(typ))
	if details != "" {
		u += "/" + details
	}
	return u
}

// ninjaExchangePages maps exchange overview types to poe.ninja page names
// (verified live). Types not listed (Breach, Verisium, Forgemarks) have no
// known page.
var ninjaExchangePages = map[string]string{
	"Currency":           "currency",
	"Fragments":          "fragments",
	"Abyss":              "abyssal-bones",
	"UncutGems":          "uncut-gems",
	"LineageSupportGems": "lineage-support-gems",
	"Essences":           "essences",
	"SoulCores":          "soul-cores",
	"Idols":              "idols",
	"Runes":              "runes",
	"Ritual":             "omens",
	"Expedition":         "expedition",
	"Delirium":           "liquid-emotions",
}

// NinjaExchangePageURL is the poe.ninja page of an exchange item,
// <league-slug>/<page>/<item-slug>, e.g. …/omens/omen-of-refreshment. The
// item slug is detailsID, poe.ninja's own (e.g. "uncut-skill-gem-level-12"
// for id "uncut-skill-gem-12"), or else NinjaItemSlug(name). "" if the
// type's page or both are unknown.
func NinjaExchangePageURL(league, typ, detailsID, name string) string {
	page, ok := ninjaExchangePages[typ]
	slug := detailsID
	if slug == "" {
		slug = NinjaItemSlug(name)
	}
	if !ok || slug == "" {
		return ""
	}
	return fmt.Sprintf("%s/poe2/economy/%s/%s/%s", NinjaBaseURL, NinjaLeagueSlug(league), page, slug)
}

// NinjaItemSlug is poe.ninja's URL slug for an item name: lowercased,
// apostrophes removed, every run of other non-alphanumerics replaced by "-"
// ("Artificer's Orb" → "artificers-orb").
func NinjaItemSlug(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r == '\'' || r == '’':
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			if gap && b.Len() > 0 {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(r)
		default:
			gap = true
		}
	}
	return b.String()
}

// NinjaLeagueSlug turns a league name into poe.ninja's URL slug.
func NinjaLeagueSlug(league string) string {
	s := league
	suffix := ""
	if rest, ok := strings.CutPrefix(s, "HC "); ok {
		s, suffix = rest, "hc"
	}
	if rest, ok := strings.CutPrefix(s, "SSF "); ok {
		s, suffix = rest, suffix+"ssf"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String() + suffix
}

// ninjaExchangeTypesFor orders the exchange overview types so the likely ones
// for an item are tried first.
// ninjaStaticTypes maps /data/static exchange categories to poe.ninja
// exchange overview types where they differ or are not 1:1. Categories
// missing here and not in NinjaExchangeTypes (Waystones, Misc) are unmapped.
var ninjaStaticTypes = map[string]string{
	// The Vaal category holds Vaal orbs and infusers (in poe.ninja's
	// Currency overview) and soul cores (SoulCores, see NinjaExchangeType).
	"Vaal": "Currency",
}

// NinjaExchangeType returns the poe.ninja exchange overview type for an item
// in the /data/static exchange category, or "" if the category is unknown
// or unmapped.
func NinjaExchangeType(category, id string) string {
	switch {
	case category == "":
		return ""
	case category == "Vaal" && strings.Contains(id, "soul-core"):
		return "SoulCores"
	case category == "Fragments" && strings.HasPrefix(id, "idol-"):
		return "Idols"
	}
	if t, ok := ninjaStaticTypes[category]; ok {
		return t
	}
	for _, t := range NinjaExchangeTypes {
		if t == category {
			return t
		}
	}
	return ""
}

// MaterialCategory selects a single overview for a planned currency.
func MaterialCategory(name string) string { return ninjaExchangeTypesFor(name, "")[0] }

func ninjaExchangeTypesFor(name, class string) []string {
	n := fold(name)
	c := fold(class)
	var guess []string
	add := func(t ...string) { guess = append(guess, t...) }
	switch {
	case c == "omen" || strings.HasPrefix(n, "omen of"):
		add("Ritual")
	case strings.Contains(n, "essence"):
		add("Essences")
	case strings.Contains(n, "soul core"):
		add("SoulCores")
	case strings.Contains(c, "augment") || strings.HasSuffix(n, " rune") || strings.Contains(n, "rune of"):
		add("Runes", "SoulCores", "Idols")
	case strings.Contains(n, "idol"):
		add("Idols", "Fragments")
	case strings.Contains(c, "uncut") || strings.HasPrefix(n, "uncut "):
		add("UncutGems")
	case strings.Contains(c, "gem"):
		add("LineageSupportGems", "UncutGems")
	case strings.Contains(n, "catalyst") || strings.Contains(n, "breach"):
		add("Breach")
	case strings.Contains(n, "liquid") || strings.Contains(n, "distilled") || strings.Contains(n, "simulacrum"):
		add("Delirium")
	case strings.Contains(n, "jawbone") || strings.Contains(n, " rib") || strings.Contains(n, "collarbone") ||
		strings.Contains(n, "cranium") || strings.Contains(n, "vertebra") || strings.Contains(n, " bone"):
		add("Abyss")
	case strings.Contains(n, "verisium") || strings.Contains(n, "crest"):
		add("Verisium")
	case strings.Contains(n, " iron") || strings.Contains(n, " copper") || strings.Contains(n, "forgemark") || strings.Contains(n, "bloodmark"):
		add("Forgemarks")
	case strings.Contains(n, "logbook") || strings.Contains(n, "saga") || strings.Contains(n, "artifact") ||
		strings.Contains(n, "coinage") || strings.Contains(n, "exotic"):
		add("Expedition")
	case strings.Contains(c, "fragment") || strings.Contains(n, "splinter") || strings.Contains(n, "key") ||
		strings.Contains(n, "invitation"):
		add("Fragments", "Breach", "Delirium", "Ritual")
	}
	add("Currency")
	return withRest(guess, NinjaExchangeTypes)
}

// ninjaUniqueTypesFor orders the unique overview types by item class.
func ninjaUniqueTypesFor(class string) []string {
	c := fold(class)
	var guess []string
	switch {
	case c == "rings" || c == "amulets" || c == "belts":
		guess = []string{"UniqueAccessories"}
	case strings.Contains(c, "flask"):
		guess = []string{"UniqueFlasks"}
	case c == "charms":
		guess = []string{"UniqueCharms"}
	case c == "jewels":
		guess = []string{"UniqueJewels"}
	case c == "relics":
		guess = []string{"UniqueSanctumRelics"}
	case strings.Contains(c, "tablet"):
		guess = []string{"UniqueTablets", "PrecursorTablets"}
	case armourClasses[c]:
		guess = []string{"UniqueArmours"}
	case weaponClasses[c]:
		guess = []string{"UniqueWeapons"}
	}
	return withRest(guess, NinjaUniqueTypes)
}

var armourClasses = map[string]bool{
	"helmets": true, "body armours": true, "gloves": true, "boots": true, "shields": true,
	"foci": true, "bucklers": true, "quivers": true,
}

var weaponClasses = map[string]bool{
	"claws": true, "daggers": true, "wands": true, "one hand swords": true, "two hand swords": true,
	"one hand axes": true, "two hand axes": true, "one hand maces": true, "two hand maces": true,
	"sceptres": true, "spears": true, "flails": true, "bows": true, "crossbows": true, "staves": true,
	"quarterstaves": true, "talismans": true, "fishing rods": true, "traps": true,
}

// withRest returns first (deduplicated) followed by the rest of all.
func withRest(first, all []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range [][]string{first, all} {
		for _, t := range l {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}
