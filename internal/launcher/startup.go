// Package launcher manages only the launchers explicitly enabled by the user.
package launcher

import (
	"fmt"
	"os"
	"path/filepath"
)

type entry struct{ path, text string }

// Never adopt a shortcut created or edited outside this package.
func (e entry) exists() (bool, error) {
	info, err := os.Lstat(e.path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode().IsRegular() && info.Size() == int64(len(e.text)) {
		data, err := os.ReadFile(e.path)
		if err != nil {
			return false, err
		}
		if string(data) == e.text {
			return true, nil
		}
	}
	return false, fmt.Errorf("another launcher exists at %s", e.path)
}

func (e entry) set(enabled bool) error {
	current, err := e.exists()
	if err != nil || current == enabled {
		return err
	}
	if !enabled {
		return os.Remove(e.path)
	}
	if err := os.MkdirAll(filepath.Dir(e.path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(e.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(e.text)
	if closer := file.Close(); err == nil {
		err = closer
	}
	if err != nil {
		os.Remove(e.path)
	}
	return err
}

// Startup reports the current state without creating files or starting the app.
func Startup() (bool, error) {
	e, err := startupEntry(false)
	if err != nil {
		return false, err
	}
	return e.exists()
}

func SetStartup(enabled bool) error {
	e, err := startupEntry(enabled)
	if err != nil {
		return err
	}
	return e.set(enabled)
}
