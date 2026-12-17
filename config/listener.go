package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pricerth/internal/filelock"
)

// SaveWindowsPreferences patches only the settings owned by the listener.
// Decode other fields as raw JSON so a save cannot drop a mod rule or
// coerce an unfamiliar integer to a floating-point number.
func SaveWindowsPreferences(key string, closeOnMove, autoUpdate bool) error {
	return patchConfig(func(root map[string]json.RawMessage) error {
		return patchSection(root, "ui", map[string]any{"windows_hotkey": key, "close_on_mouse_move": closeOnMove, "auto_update": autoUpdate})
	})
}

// SaveDataPreferences updates only local history and draft settings.
func SaveDataPreferences(history, searches, drafts bool, days int) error {
	if days < 1 || days > 365 {
		return fmt.Errorf("choose 1 to 365 days")
	}
	return patchConfig(func(root map[string]json.RawMessage) error {
		return patchValues(root, map[string]any{"history": history, "search_history": searches, "remember_items": drafts, "history_days": days})
	})
}

func SavePricingPreferences(unit string, budget float64, market, ninja, scout bool) error {
	if canonical, ok := unitAliases[unit]; !ok || canonical != unit || budget < 0 {
		return fmt.Errorf("check the price unit and crafting budget")
	}
	return patchConfig(func(root map[string]json.RawMessage) error {
		if err := patchValues(root, map[string]any{"unit": unit}); err != nil {
			return err
		}
		if err := patchSection(root, "sources", map[string]any{"poe_ninja": ninja, "poe2scout": scout}); err != nil {
			return err
		}
		return patchSection(root, "crafts", map[string]any{"budget_divine": budget, "check_market": market})
	})
}
func patchValues(root map[string]json.RawMessage, values map[string]any) error {
	for name, v := range values {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		for k := range root {
			if strings.EqualFold(k, name) {
				delete(root, k)
			}
		}
		root[name] = data
	}
	return nil
}
func patchSection(root map[string]json.RawMessage, section string, values map[string]any) error {
	var fields map[string]json.RawMessage
	found := false
	for k, raw := range root {
		if strings.EqualFold(k, section) {
			if found {
				return fmt.Errorf("multiple %s sections in config.json", section)
			}
			found = true
			if err := json.Unmarshal(raw, &fields); err != nil {
				return err
			}
			delete(root, k)
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	if err := patchValues(fields, values); err != nil {
		return err
	}
	return patchValues(root, map[string]any{section: fields})
}

func patchConfig(edit func(map[string]json.RawMessage) error) error {
	path := Path()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = filelock.Exclusive(lock); err != nil {
		return err
	}
	defer filelock.Unlock(lock)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data = []byte("{}")
	} else if err != nil {
		return err
	}
	var parsed Config
	if err = json.Unmarshal(data, &parsed); err != nil {
		return err
	}
	var root map[string]json.RawMessage
	if err = json.Unmarshal(data, &root); err != nil || root == nil {
		return fmt.Errorf("expected a configuration object")
	}
	if err = edit(root); err != nil {
		return err
	}
	if data, err = json.MarshalIndent(root, "", "  "); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".listener-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
