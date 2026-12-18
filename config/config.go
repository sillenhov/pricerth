package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Config holds the application configuration read from Path().
// A missing file means all defaults.
type Config struct {
	// League is the trade league id. Empty = auto-detect the current challenge league.
	League string `json:"league"`
	// Unit forces the headline unit: "divine", "exalted", "chaos". Empty = auto.
	Unit string `json:"unit"`
	// Contact is appended to the User-Agent, e.g. "you@example.com" or a URL, as
	// poe.ninja and GGG ask API clients to identify themselves. Empty = none.
	Contact string `json:"contact"`
	// Sources toggles third-party price sources.
	Sources SourcesConfig `json:"sources"`
	// History controls local, anonymized estimate snapshots.
	HistoryDays   int          `json:"history_days,omitempty"`
	SearchHistory *bool        `json:"search_history,omitempty"`
	RememberItems *bool        `json:"remember_items,omitempty"`
	History       *bool        `json:"history"`
	Crafts        CraftsConfig `json:"crafts"`
	// UI holds overlay options.
	UI UIConfig `json:"ui"`
	// Mods extends the built-in key / valuable / minor / trash mod rules (internal/modvalue).
	Mods ModsConfig `json:"mods"`

	// Warnings lists values Load had to correct (see Validate). Not part of the file.
	Warnings []string `json:"-"`
}

type CraftsConfig struct {
	BudgetDivine float64 `json:"budget_divine"` // zero means unlimited
	CheckMarket  *bool   `json:"check_market"`
}

// SourcesConfig toggles price sources.
type SourcesConfig struct {
	PoeNinja  *bool `json:"poe_ninja"` // nil = enabled
	Poe2Scout *bool `json:"poe2scout"` // nil = enabled
}

// UIConfig holds overlay options.
type UIConfig struct {
	// AutoRuneshapes checks for the panel while the game has focus. nil = true.
	AutoRuneshapes *bool `json:"auto_runeshapes,omitempty"`
	// WindowsHotkey is read on listener startup. Linux uses the compositor binding.
	WindowsHotkey string `json:"windows_hotkey,omitempty"`
	AutoUpdate    bool   `json:"auto_update,omitempty"`
	// CloseOnMouseMove closes the overlay when the cursor moves more than CloseDistance px. nil = true.
	CloseOnMouseMove *bool `json:"close_on_mouse_move"`
	// CloseDistance in pixels; 0 = 50.
	CloseDistance int `json:"close_distance"`
	// Position: "cursor" (default) or "fixed".
	Position string `json:"position"`
	// FixedX/FixedY are used when Position is "fixed".
	FixedX int `json:"fixed_x"`
	FixedY int `json:"fixed_y"`
}

// ModsConfig tunes how mods are valued (see internal/modvalue). Patterns are
// mod texts with numbers written "#" ("*" matches any text; an optional
// "Class: " or "Class, Class: " prefix limits one to item classes, "!Class: "
// to every other class). A pattern here beats a built-in one; between these
// lists normal beats key (so normal can carve an exception out of a wider key
// pattern), key beats trash, trash beats valuable and valuable beats minor.
// Pass them to modvalue.NewFromLists.
type ModsConfig struct {
	// Key mods are mandatory when comparing and always searched (extends the built-ins).
	Key []string `json:"key"`
	// Trash mods are worth less than an open slot and never searched (extends the built-ins).
	Trash []string `json:"trash"`
	// Normal makes mods normal, overriding the built-in lists and the other
	// lists here.
	Normal []string `json:"normal"`
	// OpenSlotValue is the worth of an empty affix slot; 0 = default (0.3).
	OpenSlotValue float64 `json:"open_slot_value"`
	// Valuable mods are ones the market pays for well beyond their tier: they
	// count two tiers better when deciding whether a mod is too weak to
	// search, come first in the search and are given up last (extends the
	// built-ins).
	Valuable []string `json:"valuable"`
	// Minor mods are real stats with little demand: searched last and given
	// up first, half weight when comparing (extends the built-ins).
	Minor []string `json:"minor"`
}

// Enabled reports whether an optional toggle is on (nil = default on).
func Enabled(b *bool) bool { return b == nil || *b }

// Default returns the default configuration.
func Default() *Config {
	return &Config{}
}

// Path returns the config file path.
func Path() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "pricerth", "config.json")
}

// CacheDir returns the application's directory in the user's cache.
func CacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".cache")
	}
	return filepath.Join(dir, "pricerth")
}

// Load reads the config file; a missing file returns Default() and no error.
func Load() (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return Default(), err
	}
	cfg.Warnings = cfg.Validate()
	return cfg, nil
}

// unitAliases maps accepted spellings of the headline unit to its id.
var unitAliases = map[string]string{
	"": "", "auto": "",
	"divine": "divine", "div": "divine", "divines": "divine", "divine orb": "divine",
	"exalted": "exalted", "exalt": "exalted", "exalts": "exalted", "ex": "exalted", "exalted orb": "exalted",
	"chaos": "chaos", "c": "chaos", "chaos orb": "chaos",
}

// Validate normalises c in place (trimmed league, canonical unit and position)
// and resets invalid values to their defaults, returning one warning per reset.
// An unknown unit becomes "" (automatic).
func (c *Config) Validate() []string {
	var warnings []string
	c.League = strings.TrimSpace(c.League)
	if c.HistoryDays < 0 || c.HistoryDays > 365 {
		c.HistoryDays = 0
		warnings = append(warnings, "config: history_days must be between 1 and 365. Using 30 days.")
	}
	if c.Crafts.BudgetDivine < 0 {
		c.Crafts.BudgetDivine = 0
		warnings = append(warnings, "config: crafts.budget_divine must be non-negative. No budget applied.")
	}

	u := strings.ToLower(strings.TrimSpace(c.Unit))
	if id, ok := unitAliases[u]; ok {
		c.Unit = id
	} else {
		warnings = append(warnings, fmt.Sprintf("config: unknown unit %q (use divine, exalted or chaos); using automatic unit", c.Unit))
		c.Unit = ""
	}

	switch p := strings.ToLower(strings.TrimSpace(c.UI.Position)); p {
	case "", "cursor", "fixed":
		c.UI.Position = p
	default:
		warnings = append(warnings, fmt.Sprintf("config: unknown ui.position %q (use cursor or fixed); using cursor", c.UI.Position))
		c.UI.Position = ""
	}
	if c.UI.CloseDistance < 0 {
		warnings = append(warnings, fmt.Sprintf("config: ui.close_distance %d is negative; using the default", c.UI.CloseDistance))
		c.UI.CloseDistance = 0
	}

	if c.Mods.OpenSlotValue < 0 {
		warnings = append(warnings, fmt.Sprintf("config: mods.open_slot_value %v is negative; using the default", c.Mods.OpenSlotValue))
		c.Mods.OpenSlotValue = 0
	}

	// The contact goes into the User-Agent header: no control characters.
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(c.Contact))
	if clean != strings.TrimSpace(c.Contact) {
		warnings = append(warnings, "config: contact contained control characters; removed them")
	}
	c.Contact = clean
	return warnings
}

// UserAgent returns the User-Agent to send.
func (c *Config) UserAgent() string {
	platform := "Linux"
	if runtime.GOOS == "windows" {
		platform = "Windows"
	}
	ua := "pricerth/2.0 (PoE2 price checker for " + platform
	if c.Contact != "" {
		ua += "; contact: " + c.Contact
	}
	return ua + ")"
}
