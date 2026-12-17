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
	var root, ui map[string]json.RawMessage
	if err = json.Unmarshal(data, &root); err != nil || root == nil {
		return fmt.Errorf("expected a configuration object")
	}
	for k, v := range root {
		if strings.EqualFold(k, "ui") {
			if ui != nil {
				return fmt.Errorf("multiple UI sections in config.json")
			}
			if err = json.Unmarshal(v, &ui); err != nil {
				return err
			}
			delete(root, k)
		}
	}
	if ui == nil {
		ui = map[string]json.RawMessage{}
	}
	for k := range ui {
		switch strings.ToLower(k) {
		case "windows_hotkey", "close_on_mouse_move", "auto_update":
			delete(ui, k)
		}
	}
	ui["windows_hotkey"], _ = json.Marshal(key)
	ui["close_on_mouse_move"], _ = json.Marshal(closeOnMove)
	ui["auto_update"], _ = json.Marshal(autoUpdate)
	if root["ui"], err = json.Marshal(ui); err != nil {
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
