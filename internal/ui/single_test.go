//go:build !windows

package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestShouldClose(t *testing.T) {
	win := rect{100, 100, 360, 200}
	tests := []struct {
		name    string
		cx, cy  int
		haveWin bool
		want    bool
	}{
		{"near start", 130, 130, true, false},
		{"inside window", 300, 250, true, false},
		{"within margin", 480, 320, true, false},
		{"beyond margin right", 520, 120, true, true},
		{"outside both", 40, 40, true, true},
		{"no window, near start", 130, 130, false, false},
		{"no window, inside would-be window", 300, 250, false, true},
		{"no window, exactly dist", 150, 100, false, false},
		{"no window, just past dist", 151, 100, false, true},
	}
	for _, tt := range tests {
		if got := shouldClose(tt.cx, tt.cy, 100, 100, win, tt.haveWin, 50); got != tt.want {
			t.Errorf("%s: shouldClose(%d,%d) = %v, want %v", tt.name, tt.cx, tt.cy, got, tt.want)
		}
	}
}

func TestClaimOverlay(t *testing.T) {
	always := func(int) bool { return true }
	never := func(int) bool { return false }
	read := func(dir string) string {
		b, _ := os.ReadFile(filepath.Join(dir, "overlay.pid"))
		return string(b)
	}

	t.Run("no file", func(t *testing.T) {
		dir := t.TempDir()
		var killed []int
		release, err := claimOverlay(dir, 10, always, func(p int) error { killed = append(killed, p); return nil })
		if err != nil || len(killed) != 0 || read(dir) != "10" {
			t.Fatalf("err=%v killed=%v file=%q", err, killed, read(dir))
		}
		release()
		if _, err := os.Stat(filepath.Join(dir, "overlay.pid")); !os.IsNotExist(err) {
			t.Fatal("release did not remove the file")
		}
	})
	t.Run("live pricerth", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte("77\n"), 0o600)
		var killed []int
		_, err := claimOverlay(dir, 10, always, func(p int) error { killed = append(killed, p); return nil })
		if err != nil || len(killed) != 1 || killed[0] != 77 || read(dir) != "10" {
			t.Fatalf("err=%v killed=%v file=%q", err, killed, read(dir))
		}
	})
	t.Run("other process", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte("77"), 0o600)
		killed := 0
		claimOverlay(dir, 10, never, func(int) error { killed++; return nil })
		if killed != 0 || read(dir) != "10" {
			t.Fatalf("killed=%d file=%q", killed, read(dir))
		}
	})
	t.Run("own pid is not killed", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte("10"), 0o600)
		killed := 0
		claimOverlay(dir, 10, always, func(int) error { killed++; return nil })
		if killed != 0 {
			t.Fatal("killed itself")
		}
	})
	t.Run("garbage", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte("not a pid"), 0o600)
		killed := 0
		claimOverlay(dir, 10, always, func(int) error { killed++; return nil })
		if killed != 0 || read(dir) != "10" {
			t.Fatalf("killed=%d file=%q", killed, read(dir))
		}
	})
	t.Run("release only while holding", func(t *testing.T) {
		dir := t.TempDir()
		release, _ := claimOverlay(dir, 10, always, func(int) error { return nil })
		os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte(strconv.Itoa(99)), 0o600)
		release()
		if read(dir) != "99" {
			t.Fatalf("release removed another overlay's file: %q", read(dir))
		}
	})
}

func TestOverlayPidDir(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1")
	if got := overlayPidDir(); got != "/run/user/1/pricerth" {
		t.Errorf("got %q", got)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	want := filepath.Join(os.TempDir(), "pricerth-"+strconv.Itoa(os.Getuid()))
	if got := overlayPidDir(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFinalSettled(t *testing.T) {
	at := time.Unix(100, 0)
	cases := []struct {
		name    string
		seen    bool
		now     time.Time
		pending int
		want    bool
	}{
		{"not final yet", false, at.Add(time.Second), 0, false},
		{"right after final", true, at.Add(16 * time.Millisecond), 0, false},
		{"settled", true, at.Add(finalLayoutGrace), 0, true},
		{"size event waiting", true, at.Add(time.Second), 1, false},
	}
	for _, c := range cases {
		if got := finalSettled(c.seen, at.UnixNano(), c.now, c.pending); got != c.want {
			t.Errorf("%s: finalSettled = %v, want %v", c.name, got, c.want)
		}
	}
}
