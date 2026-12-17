package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pricerth/config"
)

func TestWindowsShortcut(t *testing.T) {
	for input, want := range map[string]shortcut{
		"":                      {"Ctrl+Shift+F", 6, 'F'},
		" shift + control + p ": {"Ctrl+Shift+P", 6, 'P'},
		"ALT+1":                 {"Alt+1", 1, '1'},
		"Alt+Ctrl+Shift+F11":    {"Ctrl+Alt+Shift+F11", 7, 0x7a},
		"Ctrl+F2":               {"Ctrl+F2", 2, 0x71},
		"F1":                    {"F1", 0, 0x70},
		"f8":                    {"F8", 0, 0x77},
	} {
		got, err := parseShortcut(input)
		if err != nil || got != want {
			t.Errorf("%q => %+v, %v, want %+v", input, got, err, want)
		}
	}
	for _, invalid := range []string{"Ctrl+Alt+C", "Alt+Control+c", "F", "Shift+S", "Ctrl+F12", "F2", "F3", "Ctrl+", "Ctrl++F", "Win+F", "Ctrl+Ctrl+F", "Alt+Tab", "F0", "F01", "Ctrl+F+K"} {
		if _, err := parseShortcut(invalid); err == nil {
			t.Errorf("registered %q", invalid)
		}
	}
}

func TestWindowsListenerUsesSavedPreference(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(config.Path()), 0700); err != nil {
		t.Fatal(err)
	}
	save := func(value string) {
		t.Helper()
		if err := os.WriteFile(config.Path(), []byte(`{"ui":{"windows_hotkey":"`+value+`"}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("Alt+F9")
	for _, args := range [][]string{nil, {"hotkey"}} {
		if s, err := listenerShortcut(args); err != nil || s.label != "Alt+F9" {
			t.Fatal(s, err)
		}
	}
	save("Ctrl+Alt+C")
	if _, err := listenerShortcut(nil); err == nil || !strings.Contains(err.Error(), "ui.windows_hotkey") {
		t.Fatal("bad config should explain which key failed")
	}
	if s, err := listenerShortcut([]string{"hotkey", "Ctrl+Shift+G"}); err != nil || s.label != "Ctrl+Shift+G" {
		t.Fatal(s, err)
	}
}
