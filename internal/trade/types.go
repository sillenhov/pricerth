package trade

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// ---- search request -------------------------------------------------------

// SearchRequest is the body of POST /api/trade2/search/poe2/{league}.
type SearchRequest struct {
	Query Query `json:"query"`
	Sort  Sort  `json:"sort"`
}

// Query is the "query" object of a search.
type Query struct {
	Status  *Option                 `json:"status,omitempty"`
	Name    string                  `json:"name,omitempty"`
	Type    string                  `json:"type,omitempty"`
	Term    string                  `json:"term,omitempty"`
	Stats   []StatGroup             `json:"stats,omitempty"`
	Filters map[string]*FilterGroup `json:"filters,omitempty"`
}

// Listing statuses (status_filters.status options in 1.0).
const (
	// StatusSecurable ("Instant Buyout") is what every item search asks for: the trade site's
	// and the in-game Market's default, and only listings that can be bought at once (no item
	// search asks for any other status).
	StatusSecurable = "securable"
	// StatusOnline ("In Person (Online)") is used by the bulk exchange.
	StatusOnline = "online"
)

// Option is an {"option": "..."} value.
type Option struct {
	Option string `json:"option"`
}

// Sort is the sort order of a search.
type Sort struct {
	Price string `json:"price,omitempty"` // "asc"
}

// Filter group ids (1.0, see testdata/filters.json). socket_filters no longer exists.
const (
	GroupType      = "type_filters"
	GroupEquipment = "equipment_filters"
	GroupReq       = "req_filters"
	GroupMap       = "map_filters"
	GroupMisc      = "misc_filters"
	GroupTrade     = "trade_filters"
)

// FilterGroup is one entry of query.filters.
type FilterGroup struct {
	Disabled bool              `json:"disabled"`
	Filters  map[string]Filter `json:"filters"`
}

// Filter is one filter value: an option or a min/max range.
type Filter struct {
	Option string   `json:"option,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
}

// SetFilter sets filter id in group, creating the group as needed.
func (q *Query) SetFilter(group, id string, f Filter) {
	if q.Filters == nil {
		q.Filters = map[string]*FilterGroup{}
	}
	g := q.Filters[group]
	if g == nil {
		g = &FilterGroup{Filters: map[string]Filter{}}
		q.Filters[group] = g
	}
	g.Filters[id] = f
}

// OptionFilter returns an {"option": v} filter.
func OptionFilter(v string) Filter { return Filter{Option: v} }

// BoolFilter returns {"option":"true"} or {"option":"false"}.
func BoolFilter(b bool) Filter {
	if b {
		return Filter{Option: "true"}
	}
	return Filter{Option: "false"}
}

// RangeFilter returns a min/max filter; nil bounds are omitted.
func RangeFilter(min, max *float64) Filter { return Filter{Min: min, Max: max} }

// F returns a pointer to v (for Min/Max fields).
func F(v float64) *float64 { return &v }

// StatGroup is one entry of query.stats ("and", "count", "not", "if", "weight").
type StatGroup struct {
	Type     string       `json:"type"`
	Filters  []StatFilter `json:"filters"`
	Value    *StatValue   `json:"value,omitempty"`
	Disabled bool         `json:"disabled,omitempty"`
}

// StatFilter is one stat inside a StatGroup.
type StatFilter struct {
	ID       string     `json:"id"`
	Value    *StatValue `json:"value,omitempty"`
	Disabled bool       `json:"disabled,omitempty"`
}

// StatValue bounds a stat (or the count of a "count" group).
type StatValue struct {
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Option int      `json:"option,omitempty"`
}

// ---- search / fetch responses ----------------------------------------------

// SearchResponse is the answer of a search.
type SearchResponse struct {
	ID         string   `json:"id"`
	Complexity *int     `json:"complexity,omitempty"`
	Result     []string `json:"result"`
	Total      int      `json:"total"`
	Inexact    bool     `json:"inexact,omitempty"`
}

// FetchResponse is the answer of GET /api/trade2/fetch/{ids}.
// Entries can be null when a listing disappeared between search and fetch,
// or marked gone when it was sold or removed.
type FetchResponse struct {
	Result []*FetchResult `json:"result"`
	// Unreadable counts the listings of the answer that did not decode (a field of an unexpected
	// type); they are left out.
	Unreadable int `json:"-"`
}

// UnmarshalJSON decodes the listings one by one, so one that does not
// decode is skipped and counted and the others of the answer are kept.
func (r *FetchResponse) UnmarshalJSON(b []byte) error {
	var raw struct {
		Result []json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	r.Result, r.Unreadable = make([]*FetchResult, 0, len(raw.Result)), 0
	for _, m := range raw.Result {
		if bytes.Equal(bytes.TrimSpace(m), []byte("null")) {
			r.Result = append(r.Result, nil)
			continue
		}
		var f FetchResult
		if err := json.Unmarshal(m, &f); err != nil {
			r.Unreadable++
			continue
		}
		r.Result = append(r.Result, &f)
	}
	return nil
}

// FetchResult is one fetched listing.
type FetchResult struct {
	ID      string      `json:"id"`
	Listing Listing     `json:"listing"`
	Item    ItemDetails `json:"item"`
	// Gone marks a listing that was sold or removed since the search;
	// Client.Fetch drops these.
	Gone bool `json:"gone"`
}

// Listing is the trade side of a fetched result.
type Listing struct {
	Method  string  `json:"method"`
	Indexed string  `json:"indexed"`
	Account Account `json:"account"`
	Price   *Price  `json:"price"`
}

// Account is the seller account. Client.Fetch and Client.Exchange replace
// Name by its SellerKey: no account name is kept past the decoding.
type Account struct {
	Name   string `json:"name"`
	Online *struct {
		League string `json:"league,omitempty"`
		Status string `json:"status,omitempty"`
	} `json:"online,omitempty"`
}

// Price is a listing's asking price.
type Price struct {
	Type     string  `json:"type"` // "~price", "~b/o"
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"` // trade currency id: "exalted", "divine", "chaos", "alch", ...
}

// ItemDetails is the subset of the fetched item that pricing uses.
type ItemDetails struct {
	Mirrored       bool           `json:"mirrored,omitempty"`
	Duplicated     bool           `json:"duplicated,omitempty"`
	Sanctified     bool           `json:"sanctified,omitempty"`
	Unmodifiable   bool           `json:"unmodifiable,omitempty"`
	Unidentified   bool           `json:"unidentified,omitempty"`
	Name           string         `json:"name"`
	TypeLine       string         `json:"typeLine"`
	BaseType       string         `json:"baseType"`
	Rarity         string         `json:"rarity"`
	ItemLevel      int            `json:"ilvl"`
	Corrupted      bool           `json:"corrupted,omitempty"`
	TwiceCorrupted bool           `json:"twiceCorrupted,omitempty"`
	StackSize      int            `json:"stackSize,omitempty"`
	Properties     []ItemProperty `json:"properties,omitempty"`
	Extended       ItemExtended   `json:"extended"`
	// Sockets is one entry per socket ({"group":0,"type":"rune"}); only their number is used.
	Sockets       []json.RawMessage `json:"sockets,omitempty"`
	SocketedItems []json.RawMessage `json:"socketedItems,omitempty"`
	// Mods holds every "*Mods" array of the item by its key
	// ("implicitMods", "explicitMods", "fracturedMods", ...).
	Mods map[string][]ItemMod `json:"-"`
}

// UnmarshalJSON reads the fixed fields and every key ending in "Mods".
func (d *ItemDetails) UnmarshalJSON(b []byte) error {
	type plain ItemDetails
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	for k, v := range raw {
		if !strings.HasSuffix(k, "Mods") {
			continue
		}
		var mods []ItemMod
		if err := json.Unmarshal(v, &mods); err != nil {
			continue // an unexpected shape loses that array, not the listing
		}
		if p.Mods == nil {
			p.Mods = map[string][]ItemMod{}
		}
		mods = slices.DeleteFunc(mods, func(m ItemMod) bool { return m.Description == "" })
		p.Mods[k] = mods
	}
	*d = ItemDetails(p)
	return nil
}

// ItemProperty is one item property ("[EnergyShield|Energy Shield]": "37").
type ItemProperty struct {
	Name   string          `json:"name"`
	Values []PropertyValue `json:"values"`
}

// PropertyValue is one value of a property: ["37", 1] (text, display kind).
type PropertyValue struct {
	Text string
	Kind int
}

// UnmarshalJSON reads the [text, kind] pair.
func (v *PropertyValue) UnmarshalJSON(b []byte) error {
	var pair []json.RawMessage
	if err := json.Unmarshal(b, &pair); err != nil || len(pair) == 0 {
		return nil
	}
	json.Unmarshal(pair[0], &v.Text)
	if len(pair) > 1 {
		json.Unmarshal(pair[1], &v.Kind)
	}
	return nil
}

// ItemMod is one modifier line: an object with description, domain, hash and
// the mod tiers, or a plain string (Description only).
type ItemMod struct {
	Description string // the line, with the trade site's [A|B] markup
	Domain      string // "explicit", "fractured", ...; "" for plain strings
	Hash        string // "stat.explicit.stat_123"; "" for plain strings
	Tier        string // "P5" / "S3" of the first mod entry; "" if none
	// Affixes are all the mods behind the line (a line can merge stats of
	// several affixes: a prefix and a suffix, or a hybrid).
	Affixes []ModAffix
}

// ModAffix is one affix behind an item mod line.
type ModAffix struct {
	Name string // e.g. "Prior's"
	Tier string // "P5" / "S3"
}

// UnmarshalJSON accepts both shapes.
func (m *ItemMod) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*m = ItemMod{Description: s}
		return nil
	}
	var o struct {
		Description string `json:"description"`
		Domain      string `json:"domain"`
		Hash        string `json:"hash"`
		Mods        []struct {
			Name string `json:"name"`
			Tier string `json:"tier"`
		} `json:"mods"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	*m = ItemMod{Description: o.Description, Domain: o.Domain, Hash: o.Hash}
	if len(o.Mods) > 0 {
		m.Tier = o.Mods[0].Tier
	}
	for _, a := range o.Mods {
		m.Affixes = append(m.Affixes, ModAffix{Name: a.Name, Tier: a.Tier})
	}
	return nil
}

// ItemExtended is the "extended" block of a fetched item.
type ItemExtended struct {
	// Hashes are the stat ids per mod group, in the order of the group's
	// "*Mods" array: {"explicit": ["explicit.stat_123", ...]}.
	Hashes map[string][]string
}

// UnmarshalJSON reads extended.hashes ({"explicit": [["id", [indices]], ...]}).
func (e *ItemExtended) UnmarshalJSON(b []byte) error {
	var o struct {
		Hashes map[string][][]json.RawMessage `json:"hashes"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return nil // keep the listing without hashes
	}
	for group, entries := range o.Hashes {
		ids := make([]string, len(entries))
		for i, ent := range entries {
			if len(ent) > 0 {
				json.Unmarshal(ent[0], &ids[i])
			}
		}
		if e.Hashes == nil {
			e.Hashes = map[string][]string{}
		}
		e.Hashes[group] = ids
	}
	return nil
}

// ---- bulk exchange ---------------------------------------------------------

// ExchangeRequest is the body of POST /api/trade2/exchange/poe2/{league}.
type ExchangeRequest struct {
	Engine string        `json:"engine"`
	Query  ExchangeQuery `json:"query"`
	Sort   ExchangeSort  `json:"sort"`
}

// ExchangeQuery says what the buyer has (pays with) and wants.
type ExchangeQuery struct {
	Status  Option   `json:"status"`
	Have    []string `json:"have"`
	Want    []string `json:"want"`
	Minimum int      `json:"minimum,omitempty"`
}

// ExchangeSort orders offers; {"have":"asc"} = cheapest first.
type ExchangeSort struct {
	Have string `json:"have"`
}

// NewExchangeRequest returns an online, cheapest-first exchange request.
func NewExchangeRequest(have, want string) *ExchangeRequest {
	return &ExchangeRequest{
		Engine: "new",
		Query: ExchangeQuery{
			Status: Option{Option: StatusOnline},
			Have:   []string{have},
			Want:   []string{want},
		},
		Sort: ExchangeSort{Have: "asc"},
	}
}

// ExchangeResponse is the answer of an exchange query.
type ExchangeResponse struct {
	ID     string          `json:"id"`
	Total  int             `json:"total"`
	Result ExchangeResults `json:"result"`
}

// ExchangeResults is keyed by listing id. The API sends an object, or [] when empty.
type ExchangeResults map[string]*ExchangeResult

// UnmarshalJSON accepts an object, an empty array or null.
func (r *ExchangeResults) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*r = nil
		return nil
	}
	if b[0] == '[' {
		var arr []*ExchangeResult
		if err := json.Unmarshal(b, &arr); err != nil {
			return fmt.Errorf("exchange result array: %w", err)
		}
		m := make(map[string]*ExchangeResult, len(arr))
		for i, e := range arr {
			if e != nil {
				k := e.ID
				if k == "" {
					k = fmt.Sprint(i)
				}
				m[k] = e
			}
		}
		*r = m
		return nil
	}
	m := map[string]*ExchangeResult{}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*r = m
	return nil
}

// ExchangeResult is one seller.
type ExchangeResult struct {
	ID      string          `json:"id"`
	Listing ExchangeListing `json:"listing"`
}

// ExchangeListing holds a seller's offers.
type ExchangeListing struct {
	Indexed string          `json:"indexed"`
	Account Account         `json:"account"`
	Offers  []ExchangeOffer `json:"offers"`
}

// ExchangeOffer is one ratio: the buyer pays Exchange to receive Item.
type ExchangeOffer struct {
	Exchange ExchangeSide `json:"exchange"`
	Item     ExchangeSide `json:"item"`
}

// ExchangeSide is one side of an offer.
type ExchangeSide struct {
	Currency string  `json:"currency"`
	Amount   float64 `json:"amount"`
	Stock    int     `json:"stock,omitempty"`
}
