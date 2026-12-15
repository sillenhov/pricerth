package clipboard

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeClipboard simulates the clipboard, the game and a clock.
type fakeClipboard struct {
	content   string
	clearOK   bool          // wl-copy --clear works
	restore   bool          // a persistence daemon restores the old content right after a clear
	copyErr   error         // ydotool fails
	itemText  string        // what the game copies on Ctrl+C ("" = nothing, e.g. no item hovered)
	copyDelay time.Duration // how long the game takes to fill the clipboard

	t        time.Time
	copiedAt time.Time
	copied   bool
	reads    int
}

func (f *fakeClipboard) system() system {
	return system{
		read: func() (string, error) {
			f.reads++
			if f.copied && !f.t.Before(f.copiedAt) && f.itemText != "" {
				f.content = f.itemText
				f.copied = false
			}
			if f.content == "" {
				return "", errors.New("Nothing is copied")
			}
			return f.content, nil
		},
		clear: func() error {
			if !f.clearOK {
				return errors.New("wl-copy: not found")
			}
			if !f.restore {
				f.content = ""
			}
			return nil
		},
		sendCopy: func() error {
			if f.copyErr != nil {
				return f.copyErr
			}
			f.copied = true
			f.copiedAt = f.t.Add(f.copyDelay)
			return nil
		},
		now:   func() time.Time { return f.t },
		sleep: func(d time.Duration) { f.t = f.t.Add(d) },
	}
}

const (
	oldItem = "Item Class: Rings\nRarity: Rare\nOld Ring"
	newItem = "Item Class: Helmets\nRarity: Rare\nDoom Visor\nArchon Crown"
)

func TestCopyAndRead(t *testing.T) {
	tests := []struct {
		name     string
		f        fakeClipboard
		want     string
		wantErr  string
		maxSlept time.Duration // upper bound on simulated waiting
	}{
		{
			name: "new item replaces old clipboard",
			f:    fakeClipboard{content: oldItem, clearOK: true, itemText: newItem, copyDelay: 80 * time.Millisecond},
			want: newItem, maxSlept: 120 * time.Millisecond,
		},
		{
			name: "same item copied twice is returned without waiting the full timeout",
			f:    fakeClipboard{content: newItem, clearOK: true, itemText: newItem, copyDelay: 40 * time.Millisecond},
			want: newItem, maxSlept: 80 * time.Millisecond,
		},
		{
			name:    "nothing hovered: stale clipboard is not priced",
			f:       fakeClipboard{content: oldItem, clearOK: true, itemText: ""},
			wantErr: "no item text", maxSlept: pollTimeout + pollInterval,
		},
		{
			name:    "game slower than the timeout",
			f:       fakeClipboard{content: oldItem, clearOK: true, itemText: newItem, copyDelay: time.Second},
			wantErr: "no item text", maxSlept: pollTimeout + pollInterval,
		},
		{
			name:    "ydotool failure is reported",
			f:       fakeClipboard{content: oldItem, clearOK: true, copyErr: errors.New("failed to connect socket")},
			wantErr: "sending Ctrl+C", maxSlept: pollTimeout + pollInterval,
		},
		{
			name: "clipboard restored after clear: wait for different text",
			f:    fakeClipboard{content: oldItem, clearOK: true, restore: true, itemText: newItem, copyDelay: 100 * time.Millisecond},
			want: newItem, maxSlept: 140 * time.Millisecond,
		},
		{
			name: "cannot clear and nothing changes: best effort returns the unchanged text",
			f:    fakeClipboard{content: newItem, clearOK: false, itemText: newItem, copyDelay: 10 * time.Millisecond},
			want: newItem, maxSlept: pollTimeout + pollInterval,
		},
		{
			name:    "cannot clear and ydotool fails: the error, not the old text",
			f:       fakeClipboard{content: oldItem, clearOK: false, copyErr: errors.New("failed to connect socket")},
			wantErr: "is ydotoold running?", maxSlept: pollTimeout + pollInterval,
		},
		{
			name:    "clear undone by a persistence daemon and ydotool fails: the error, not the old text",
			f:       fakeClipboard{content: oldItem, clearOK: true, restore: true, copyErr: errors.New("failed to connect socket")},
			wantErr: "sending Ctrl+C", maxSlept: pollTimeout + pollInterval,
		},
		{
			name: "empty clipboard and a quick game",
			f:    fakeClipboard{clearOK: true, itemText: newItem},
			want: newItem, maxSlept: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tt.f
			start := time.Unix(1000, 0)
			f.t = start
			got, err := copyAndRead(f.system())
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q (got text %q)", err, tt.wantErr, got)
				}
			} else if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
			if slept := f.t.Sub(start); slept > tt.maxSlept {
				t.Errorf("waited %v, want at most %v", slept, tt.maxSlept)
			}
		})
	}
}

func TestYdotoolEnv(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, ".ydotool_socket")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("cannot create unix socket: %v", err)
	}
	defer l.Close()

	base := []string{"HOME=/home/u", "PATH=/usr/bin"}
	tests := []struct {
		name       string
		environ    []string
		runtimeDir string
		want       []string
	}{
		{"unset and socket exists: set", base, dir, append(append([]string{}, base...), "YDOTOOL_SOCKET="+sock)},
		{"already set: kept", append(append([]string{}, base...), "YDOTOOL_SOCKET=/tmp/custom"), dir, append(append([]string{}, base...), "YDOTOOL_SOCKET=/tmp/custom")},
		{"set but empty: replaced", append(append([]string{}, base...), "YDOTOOL_SOCKET="), dir, append(append([]string{}, base...), "YDOTOOL_SOCKET="+sock)},
		{"no socket there: unchanged", base, t.TempDir(), base},
		{"no runtime dir: unchanged", base, "", base},
	}
	for _, tt := range tests {
		got := ydotoolEnv(tt.environ, tt.runtimeDir, isSocket)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestIsSocket(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "plain")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if isSocket(file) {
		t.Error("regular file reported as socket")
	}
	if isSocket(filepath.Join(dir, "missing")) {
		t.Error("missing path reported as socket")
	}
}
