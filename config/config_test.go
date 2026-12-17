package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	if body == "" {
		return
	}
	p := filepath.Join(dir, "pricerth", "config.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMissingFileIsDefault(t *testing.T) {
	writeConfig(t, "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.League != "" || cfg.Unit != "" || len(cfg.Warnings) != 0 || !Enabled(cfg.Sources.PoeNinja) {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestLoadValid(t *testing.T) {
	writeConfig(t, `{"league":" Conquerors of Wraeclast ","unit":"Exalted","contact":"me@example.com",
		"sources":{"poe_ninja":false},"ui":{"position":"fixed","fixed_x":10,"fixed_y":20,"close_distance":80,"windows_hotkey":"Ctrl+Shift+P"}}`)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.League != "Conquerors of Wraeclast" || cfg.Unit != "exalted" || len(cfg.Warnings) != 0 {
		t.Errorf("cfg = %+v", cfg)
	}
	if Enabled(cfg.Sources.PoeNinja) || !Enabled(cfg.Sources.Poe2Scout) {
		t.Errorf("sources = %+v", cfg.Sources)
	}
	if cfg.UI.Position != "fixed" || cfg.UI.FixedX != 10 || cfg.UI.CloseDistance != 80 || cfg.UI.WindowsHotkey != "Ctrl+Shift+P" {
		t.Errorf("ui = %+v", cfg.UI)
	}
	platform := "Linux"
	if runtime.GOOS == "windows" {
		platform = "Windows"
	}
	if ua := cfg.UserAgent(); ua != "pricerth/2.0 (PoE2 price checker for "+platform+"; contact: me@example.com)" {
		t.Errorf("UserAgent = %q", ua)
	}
}

func TestLoadBadJSON(t *testing.T) {
	writeConfig(t, `{"league": `)
	cfg, err := Load()
	if err == nil || cfg == nil || cfg.League != "" {
		t.Fatalf("cfg = %+v, err = %v", cfg, err)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name     string
		in       Config
		unit     string
		position string
		distance int
		contact  string
		warn     string // substring of the only warning; "" = no warning
	}{
		{name: "auto", in: Config{Unit: ""}},
		{name: "auto word", in: Config{Unit: "Auto"}},
		{name: "divine alias", in: Config{Unit: "div"}, unit: "divine"},
		{name: "exalt alias", in: Config{Unit: " exalt "}, unit: "exalted"},
		{name: "chaos", in: Config{Unit: "CHAOS"}, unit: "chaos"},
		{name: "unknown unit", in: Config{Unit: "mirror"}, warn: `unknown unit "mirror"`},
		{name: "unknown position", in: Config{UI: UIConfig{Position: "center"}}, warn: `unknown ui.position "center"`},
		{name: "cursor position", in: Config{UI: UIConfig{Position: "Cursor"}}, position: "cursor"},
		{name: "negative distance", in: Config{UI: UIConfig{CloseDistance: -5}}, warn: "ui.close_distance"},
		{name: "contact newline", in: Config{Contact: "me@x.org\r\nX-Evil: 1"}, contact: "me@x.orgX-Evil: 1", warn: "contact"},
	}
	for _, c := range cases {
		cfg := c.in
		w := cfg.Validate()
		if cfg.Unit != c.unit || cfg.UI.Position != c.position || cfg.UI.CloseDistance != c.distance || cfg.Contact != c.contact {
			t.Errorf("%s: cfg = %+v", c.name, cfg)
		}
		switch {
		case c.warn == "" && len(w) != 0:
			t.Errorf("%s: unexpected warnings %v", c.name, w)
		case c.warn != "" && (len(w) != 1 || !strings.Contains(w[0], c.warn)):
			t.Errorf("%s: warnings = %v, want %q", c.name, w, c.warn)
		}
	}
}

func TestLoadKeepsWarnings(t *testing.T) {
	writeConfig(t, `{"unit":"mirror"}`)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Unit != "" || len(cfg.Warnings) != 1 {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestEnabled(t *testing.T) {
	f, tr := false, true
	if !Enabled(nil) || Enabled(&f) || !Enabled(&tr) {
		t.Error("Enabled")
	}
}

func TestLoadMods(t *testing.T) {
	writeConfig(t, `{"mods":{"key":["#% increased Spirit"],"trash":["a"],"normal":["b"],"open_slot_value":0.7}}`)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.Mods
	if len(m.Key) != 1 || m.Key[0] != "#% increased Spirit" || len(m.Trash) != 1 || len(m.Normal) != 1 || m.OpenSlotValue != 0.7 || len(cfg.Warnings) != 0 {
		t.Errorf("mods = %+v, warnings %v", m, cfg.Warnings)
	}
	writeConfig(t, `{"mods":{"valuable":["x"]}}`)
	cfg, _ = Load()
	if len(cfg.Mods.Valuable) != 1 || cfg.Mods.Valuable[0] != "x" || len(cfg.Warnings) != 0 {
		t.Errorf("valuable mods = %+v, warnings %v", cfg.Mods, cfg.Warnings)
	}
	writeConfig(t, `{"mods":{"minor":["# to Accuracy Rating","y"]}}`)
	cfg, _ = Load()
	if len(cfg.Mods.Minor) != 2 || cfg.Mods.Minor[0] != "# to Accuracy Rating" || len(cfg.Warnings) != 0 {
		t.Errorf("minor mods = %+v, warnings %v", cfg.Mods, cfg.Warnings)
	}
	writeConfig(t, `{"mods":{"open_slot_value":-2}}`)
	cfg, _ = Load()
	if cfg.Mods.OpenSlotValue != 0 || len(cfg.Warnings) != 1 || !strings.Contains(cfg.Warnings[0], "open_slot_value") {
		t.Errorf("mods = %+v, warnings %v", cfg.Mods, cfg.Warnings)
	}
}

func TestPlannerAndHistorySettings(t *testing.T) {
	cfg := Config{}
	if !Enabled(cfg.History) || !Enabled(cfg.Crafts.CheckMarket) || cfg.Crafts.BudgetDivine != 0 {
		t.Fatal("unexpected defaults")
	}
	cfg.Crafts.BudgetDivine = -.2
	if len(cfg.Validate()) == 0 || cfg.Crafts.BudgetDivine != 0 {
		t.Fatal("negative budget")
	}
}

func TestLoadPlannerControls(t *testing.T) {
	writeConfig(t, `{"history":false,"crafts":{"budget_divine":0.25,"check_market":false}}`)
	cfg, err := Load()
	if err != nil || Enabled(cfg.History) || Enabled(cfg.Crafts.CheckMarket) || cfg.Crafts.BudgetDivine != .25 {
		t.Fatalf("config %+v err %v", cfg, err)
	}
}
