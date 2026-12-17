package launcher

import (
	"debug/buildinfo"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Use a fixed command so that a directory name is never interpolated into
// a script at install time. Start without arguments for the tray listener.
const launch = "@echo off\r\nsetlocal DisableDelayedExpansion\r\nstart \"\" \"%LOCALAPPDATA%\\Programs\\Pricerth\\pricerth.exe\"\r\n"

type layout struct {
	binary        string
	menu, startup entry
}

func locations() (layout, error) {
	app, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(app) || !filepath.IsAbs(local) {
		return layout{}, fmt.Errorf("Windows user folders are unavailable")
	}
	menu := filepath.Join(app, "Microsoft", "Windows", "Start Menu", "Programs")
	return layout{filepath.Join(local, "Programs", "Pricerth", "pricerth.exe"), entry{filepath.Join(menu, "Pricerth.cmd"), launch}, entry{filepath.Join(menu, "Startup", "Pricerth.cmd"), launch}}, nil
}

func startupEntry(enable bool) (entry, error) {
	l, err := locations()
	if err != nil {
		return entry{}, err
	}
	if enable {
		installed, err := l.installed()
		if err != nil {
			return entry{}, err
		}
		if !installed {
			return entry{}, fmt.Errorf("run Install.cmd first to enable sign-in startup")
		}
	}
	return l.startup, nil
}

func (l layout) installed() (bool, error) {
	info, err := os.Lstat(l.binary)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	owned, err := l.menu.exists()
	if err != nil {
		return false, err
	}
	if info.Mode().IsRegular() && owned {
		meta, err := buildinfo.ReadFile(l.binary)
		if err == nil && meta.Path == "pricerth" {
			return true, nil
		}
	}
	return false, fmt.Errorf("cannot verify the existing installation at %s", l.binary)
}

// Install copies only the executable and creates a per-user Start Menu
// launcher. Reinstalling keeps the user's existing sign-in choice.
func Install() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	l, err := locations()
	if err != nil {
		return "", err
	}
	return l.install(exe)
}

func (l layout) install(exe string) (string, error) {
	existing, err := l.installed()
	if err != nil {
		return "", err
	}
	if existing && strings.EqualFold(filepath.Clean(exe), l.binary) {
		return l.binary, nil
	}
	menu, err := l.menu.exists()
	if err != nil {
		return "", err
	}
	src, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer src.Close()
	dir := filepath.Dir(l.binary)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".pricerth-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, src)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err = l.menu.set(true); err != nil {
		return "", err
	}
	if existing {
		err = os.Rename(tmp.Name(), l.binary)
	} else {
		// Fail if a different installation appeared during the copy.
		err = os.Link(tmp.Name(), l.binary)
	}
	if err != nil {
		if !menu {
			_ = l.menu.set(false)
		}
		return "", fmt.Errorf("quit Pricerth and retry installation: %w", err)
	}
	return l.binary, nil
}

// Uninstall is run from the extracted download so the installed executable
// can be removed even on Windows. Project and configuration data are separate.
func Uninstall() error {
	l, err := locations()
	if err != nil {
		return err
	}
	present, err := l.installed()
	if err != nil {
		return err
	}
	if _, err = l.menu.exists(); err != nil {
		return err
	}
	if _, err = l.startup.exists(); err != nil {
		return err
	}
	if present {
		if err = os.Remove(l.binary); err != nil {
			return fmt.Errorf("quit Pricerth and uninstall from the extracted download: %w", err)
		}
	}
	if err = l.startup.set(false); err != nil {
		return err
	}
	if err = l.menu.set(false); err != nil {
		return err
	}
	if present {
		_ = os.Remove(filepath.Dir(l.binary))
	} // only when empty
	return nil
}
