//go:build !windows

package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopAutostart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if on, err := Startup(); err != nil || on {
		t.Fatal(on, err)
	}
	if err := SetStartup(true); err != nil {
		t.Fatal(err)
	}
	if on, err := Startup(); err != nil || !on {
		t.Fatal(on, err)
	}
	file := filepath.Join(dir, "autostart", "com.pricerth.Applet.desktop")
	if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "\" applet\n") {
		t.Fatal(string(data), err)
	}
	if err := SetStartup(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	e, err := desktopEntry(dir, "/opt/path with $ and \" quote\\run")
	if err != nil || !strings.Contains(e.text, `Exec="/opt/path with \\$ and \\" quote\\\\run" applet`) {
		t.Fatal(e, err)
	}
	for _, bad := range []string{"relative", "/tmp/%u", "/tmp/evil\nExec=bad"} {
		if _, err := desktopEntry(dir, bad); err == nil {
			t.Fatal(bad)
		}
	}
}
