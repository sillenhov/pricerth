package sources

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Source names (match the price.Source* constants).
const (
	NameNinja = "poe.ninja"
	NameScout = "poe2scout"
)

// ErrNotFound means the source does not price the item.
var ErrNotFound = errors.New("item not found")

// Quote is a third-party price for one item.
type Quote struct {
	Source string
	// Divine is the value of one item in divine orbs.
	Divine float64
	// ExaltedPerDivine / ChaosPerDivine are the rates of the same response,
	// for display in other units (0 if unknown).
	ExaltedPerDivine float64
	ChaosPerDivine   float64
	// Listings backing the price (0 = unknown).
	Listings int
	// Volume traded, in divines (0 = unknown).
	Volume float64
	// Name says what was matched, e.g. "Tidebreaker, Runeforged Pointed Maul".
	Name string
	// URL is a page a human can open.
	URL string
	// Stale is set when the source was down and an expired cached copy was used.
	Stale bool
	// StaleAge is that copy's age; 0 when not stale or unknown.
	StaleAge time.Duration
}

// Rates are currency conversion rates from one source.
type Rates struct {
	Source           string
	ExaltedPerDivine float64
	ChaosPerDivine   float64
	// Values maps trade currency ids ("alch", "chaos", ...) to their value in divines.
	Values map[string]float64
	Stale  bool
}

// flexFloat accepts a JSON number, a numeric string or null.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if s == "" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		*f = flexFloat(v)
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

// fold normalises names for comparison.
func fold(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// kebab turns "UniqueWeapons" into "unique-weapons".
func kebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}
