//go:build !windows

package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func startupEntry(_ bool) (entry, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return entry{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return entry{}, err
	}
	return desktopEntry(dir, exe)
}

func desktopEntry(dir, exe string) (entry, error) {
	// XDG Exec is not a shell command. Escape first for a quoted argument,
	// then double the backslashes for the desktop entry string parser.
	if !filepath.IsAbs(dir) || !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\r\n\t%=") {
		return entry{}, fmt.Errorf("use an absolute executable path without control characters, %% or =")
	}
	quoted := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$", "\x60", "\\\x60").Replace(exe)
	text := "[Desktop Entry]\nType=Application\nName=Pricerth\nTerminal=false\nExec=\"" + strings.ReplaceAll(quoted, "\\", "\\\\") + "\" applet\n"
	return entry{filepath.Join(dir, "autostart", "com.pricerth.Applet.desktop"), text}, nil
}
