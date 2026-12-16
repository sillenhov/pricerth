//go:build !windows

package ui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A new check ends the previous overlay and waits until it is gone and no longer has the
// keyboard, so its Ctrl+C reaches the game.

// fakeEnd is the outside world of endPrevious: one previous process, its
// window's focus and a clock.
type fakeEnd struct {
	pricerth  bool          // the recorded pid is a pricerth process
	dies      time.Duration // how long after the kill the process is gone (<0: never)
	unfocus   time.Duration // how long after the kill its window loses the focus (<0: never)
	hyprland  bool          // activeClass is available
	activeErr error         // hyprctl fails

	t, killedAt time.Time
	killed      []int
	slept       time.Duration
	polls       int
}

func (f *fakeEnd) deps() endDeps {
	d := endDeps{
		isPricerth: func(int) bool { return f.pricerth },
		kill: func(pid int) error {
			f.killed = append(f.killed, pid)
			f.killedAt = f.t
			return nil
		},
		alive: func(int) bool {
			f.polls++
			return len(f.killed) == 0 || f.dies < 0 || f.t.Sub(f.killedAt) < f.dies
		},
		sleep: func(d time.Duration) { f.t = f.t.Add(d); f.slept += d },
		now:   func() time.Time { return f.t },
	}
	if f.hyprland {
		d.activeClass = func(time.Duration) (string, error) {
			if f.activeErr != nil {
				return "", f.activeErr
			}
			if len(f.killed) > 0 && f.unfocus >= 0 && f.t.Sub(f.killedAt) >= f.unfocus {
				return "steam_app_2694490", nil
			}
			return appID, nil
		}
	}
	return d
}

func TestEndPrevious(t *testing.T) {
	write := func(dir, pid string) {
		if err := os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte(pid), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name      string
		file      string // the recorded pid; "" = no file
		f         fakeEnd
		ended     bool
		killed    int // pids killed
		minSlept  time.Duration
		maxSlept  time.Duration
		wantPolls bool // the process was polled
	}{
		{"previous overlay: ended, waited until gone and unfocused", "4242",
			fakeEnd{pricerth: true, dies: 60 * time.Millisecond, unfocus: 100 * time.Millisecond, hyprland: true},
			true, 1, 100 * time.Millisecond, 120 * time.Millisecond, true},
		{"gone at once, focus already elsewhere: no wait", "4242",
			fakeEnd{pricerth: true, dies: 0, unfocus: 0, hyprland: true}, true, 1, 0, 0, true},
		{"no Hyprland: only the process is waited for", "4242",
			fakeEnd{pricerth: true, dies: 40 * time.Millisecond, unfocus: -1}, true, 1, 40 * time.Millisecond, 60 * time.Millisecond, true},
		{"hyprctl fails: only the process is waited for", "4242",
			fakeEnd{pricerth: true, dies: 40 * time.Millisecond, unfocus: -1, hyprland: true, activeErr: errors.New("socket")},
			true, 1, 40 * time.Millisecond, 60 * time.Millisecond, true},
		{"never gone: at most 400 ms", "4242",
			fakeEnd{pricerth: true, dies: -1, unfocus: -1, hyprland: true}, true, 1, 380 * time.Millisecond, 400 * time.Millisecond, true},
		{"focus never leaves: at most 400 ms", "4242",
			fakeEnd{pricerth: true, dies: 0, unfocus: -1, hyprland: true}, true, 1, 380 * time.Millisecond, 400 * time.Millisecond, true},
		{"none recorded: returns at once", "", fakeEnd{pricerth: true, hyprland: true}, false, 0, 0, 0, false},
		{"not pricerth: left alone", "4242", fakeEnd{pricerth: false, hyprland: true}, false, 0, 0, 0, false},
		{"own pid: left alone", "10", fakeEnd{pricerth: true, hyprland: true}, false, 0, 0, 0, false},
		{"garbage: left alone", "x1", fakeEnd{pricerth: true, hyprland: true}, false, 0, 0, 0, false},
	}
	for _, tt := range tests {
		dir := t.TempDir()
		if tt.file != "" {
			write(dir, tt.file)
		}
		f := tt.f
		f.t = time.Unix(1000, 0)
		ended := endPrevious(dir, 10, f.deps())
		if ended != tt.ended || len(f.killed) != tt.killed {
			t.Errorf("%s: ended %v, killed %v", tt.name, ended, f.killed)
		}
		if f.slept < tt.minSlept || f.slept > tt.maxSlept {
			t.Errorf("%s: waited %v, want %v to %v", tt.name, f.slept, tt.minSlept, tt.maxSlept)
		}
		if (f.polls > 0) != tt.wantPolls {
			t.Errorf("%s: %d polls", tt.name, f.polls)
		}
	}
}

// The pid file is the overlay's to remove: EndPrevious leaves it, and the
// next overlay's claim replaces it.
func TestEndPreviousKeepsRecord(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte("4242"), 0o600)
	f := fakeEnd{pricerth: true, dies: 0, unfocus: 0}
	f.t = time.Unix(1000, 0)
	endPrevious(dir, 10, f.deps())
	if b, _ := os.ReadFile(filepath.Join(dir, "overlay.pid")); string(b) != "4242" {
		t.Errorf("record %q", b)
	}
}

func TestProcessState(t *testing.T) {
	for stat, alive := range map[string]bool{
		"4242 (pricerth) S 1 4242": true,
		"4242 (pricerth) R 1 4242": true,
		"4242 (pricerth) Z 1 4242": false,
		"4242 (pricerth) X 1 4242": false,
		"4242 (a (b) c) S 1 4242":  true,
		"4242 (a (b) c) Z 1 4242":  false,
		"":                         false,
		"4242 pricerth S":          false,
		"4242 (pricerth)":          false,
	} {
		if got := statAlive(stat); got != alive {
			t.Errorf("statAlive(%q) = %v, want %v", stat, got, alive)
		}
	}
}

func TestParseActiveClass(t *testing.T) {
	for out, want := range map[string]string{
		`{"address": "0x55d1", "class": "com.pricerth.overlay", "title": "pricerth"}`: appID,
		`{"address": "0x55d2", "class": "steam_app_2694490"}`:                         "steam_app_2694490",
		`{}`: "",
	} {
		if got, err := parseActiveClass([]byte(out)); err != nil || got != want {
			t.Errorf("parseActiveClass(%s) = %q, %v", out, got, err)
		}
	}
	if _, err := parseActiveClass([]byte("Invalid")); err == nil {
		t.Error("no error for non-JSON")
	}
}

func TestEndPreviousFocusTransition(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "overlay.pid"), []byte("4242"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeEnd{pricerth: true, dies: 360 * time.Millisecond}
	d := f.deps()
	calls := 0
	d.activeClass = func(timeout time.Duration) (string, error) {
		calls++
		if timeout != 40*time.Millisecond {
			t.Fatalf("focus check has %s left, want 40ms", timeout)
		}
		f.t = f.t.Add(timeout / 2)
		return "", nil
	}
	endPrevious(dir, 10, d)
	if calls != 1 || f.t.Sub(f.killedAt) != endTimeout {
		t.Errorf("queried %d times, elapsed %s", calls, f.t.Sub(f.killedAt))
	}
}
