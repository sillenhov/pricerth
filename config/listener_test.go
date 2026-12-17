package config

import (
	"os"
	"strings"
	"testing"
)

func TestListenerSavePreservesOtherSettings(t *testing.T) {
	writeConfig(t, `{"league":"Solo","extension":9007199254740993,"UI":{"WINDOWS_HOTKEY":"Alt+X","future":42,"position":"fixed","fixed_x":54}}`)
	if err := SaveWindowsPreferences("Alt+F9", false, true); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || c.League != "Solo" || c.UI.Position != "fixed" || c.UI.FixedX != 54 || Enabled(c.UI.CloseOnMouseMove) || !c.UI.AutoUpdate || c.UI.WindowsHotkey != "Alt+F9" {
		t.Fatal(c, err)
	}
	raw, _ := os.ReadFile(Path())
	if !strings.Contains(string(raw), "9007199254740993") || !strings.Contains(string(raw), "future") || strings.Contains(string(raw), "Alt+X") {
		t.Fatal(string(raw))
	}
}
func TestListenerPreferencesDefaultAndInvalid(t *testing.T) {
	writeConfig(t, "")
	if err := SaveWindowsPreferences("Ctrl+Shift+F", true, false); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || c.UI.AutoUpdate || !Enabled(c.UI.CloseOnMouseMove) {
		t.Fatal(c, err)
	}
	for _, raw := range []string{"{", "null", `{"ui":23}`} {
		writeConfig(t, raw)
		if err := SaveWindowsPreferences("Alt+F9", true, true); err == nil {
			t.Fatal("overwrote invalid file")
		}
		data, _ := os.ReadFile(Path())
		if string(data) != raw {
			t.Fatal("changed invalid config")
		}
	}
}

func TestDataAndPricingPreferencesAreScoped(t *testing.T) {
	writeConfig(t, `{"league":"Solo","other":9007199254740993,"ui":{"windows_hotkey":"Alt+X"},"Crafts":{"future":"keep"},"Sources":{"extension":42}}`)
	if err := SaveDataPreferences(true, false, true, 90); err != nil {
		t.Fatal(err)
	}
	if err := SavePricingPreferences("divine", 4.25, false, true, false); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil || cfg.League != "Solo" || cfg.HistoryDays != 90 || Enabled(cfg.SearchHistory) || cfg.Unit != "divine" || cfg.UI.WindowsHotkey != "Alt+X" || cfg.Crafts.BudgetDivine != 4.25 || Enabled(cfg.Crafts.CheckMarket) || Enabled(cfg.Sources.Poe2Scout) {
		t.Fatal(err, cfg)
	}
	raw, _ := os.ReadFile(Path())
	for _, key := range []string{"9007199254740993", "future", "extension"} {
		if !strings.Contains(string(raw), key) {
			t.Fatal("dropped field", string(raw))
		}
	}
	if SaveDataPreferences(true, true, true, 0) == nil || SavePricingPreferences("", -1, false, true, false) == nil {
		t.Fatal("invalid setting")
	}
}
