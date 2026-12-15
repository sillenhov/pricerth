package config

// CONTRACT FILE — shared by all workers.
// Owner: backend. Fields may be ADDED. Do not rename or remove fields without
// telling the controller.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config holds the application configuration, read from
// ~/.config/pricerth/config.json. A missing file means all defaults.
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
	// UI holds overlay options.
	UI UIConfig `json:"ui"`
	// Mods extends the built-in key / trash mod rules (internal/modvalue).
	Mods ModsConfig `json:"mods"`

	// Warnings lists values Load had to correct (see Validate). Not part of the file.
	Warnings []string `json:"-"`
}

// SourcesConfig toggles price sources.
type SourcesConfig struct {
	PoeNinja  *bool `json:"poe_ninja"` // nil = enabled
	Poe2Scout *bool `json:"poe2scout"` // nil = enabled
}

// UIConfig holds overlay options.
type UIConfig struct {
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
// "Class: " prefix limits one to an item class). Pass them to modvalue.New.
type ModsConfig struct {
	// Key mods are mandatory when comparing and always searched (extends the built-ins).
	Key []string `json:"key"`
	// Trash mods are worth less than an open slot and never searched (extends the built-ins).
	Trash []string `json:"trash"`
	// Normal removes mods from both lists (overrides the built-ins).
	Normal []string `json:"normal"`
	// OpenSlotValue is the worth of an empty affix slot; 0 = default (0.5).
	OpenSlotValue float64 `json:"open_slot_value"`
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

// CacheDir returns the cache directory (~/.cache/pricerth).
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
	ua := "pricerth/2.0 (PoE2 price checker for Linux"
	if c.Contact != "" {
		ua += "; contact: " + c.Contact
	}
	return ua + ")"
}
