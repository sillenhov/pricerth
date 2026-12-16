//go:build !windows

package clipboard

import (
	"errors"
	"net"
	"os"
	"os/exec"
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
	readErr   error         // wl-paste is missing or fails
	clearErr  error         // wl-copy --clear's error when it fails (default: one that is not "not found")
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
			if f.readErr != nil {
				return "", f.readErr
			}
			return f.content, nil // "" = empty: Read reports no error for it
		},
		clear: func() error {
			if !f.clearOK {
				if f.clearErr != nil {
					return f.clearErr
				}
				return errors.New("wl-copy: exit status 1")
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

// What failed is a typed error, so the overlay can say it.
func TestCopyAndReadErrorTypes(t *testing.T) {
	notFound := func(name string) error { return &exec.Error{Name: name, Err: exec.ErrNotFound} }
	tests := []struct {
		name string
		f    fakeClipboard
		want string // "copy", "read", "none" (ErrNoText), "" (no error)
	}{
		{"ydotool fails", fakeClipboard{content: oldItem, clearOK: true, copyErr: errors.New("failed to connect socket")}, "copy"},
		{"wl-paste is missing", fakeClipboard{clearOK: true, itemText: newItem, readErr: notFound("wl-paste")}, "read"},
		{"wl-paste fails", fakeClipboard{clearOK: true, itemText: newItem,
			readErr: errors.New("Failed to connect to a Wayland server")}, "read"},
		{"wl-copy is missing, empty clipboard, nothing new", fakeClipboard{clearOK: false, clearErr: notFound("wl-copy")}, "read"},
		{"wl-copy is missing, old text, nothing new: the old text (M10)", fakeClipboard{content: oldItem, clearOK: false,
			clearErr: notFound("wl-copy")}, ""},
		{"wl-copy is missing, a new item still arrives", fakeClipboard{content: oldItem, clearOK: false, clearErr: notFound("wl-copy"),
			itemText: newItem, copyDelay: 20 * time.Millisecond}, ""},
		{"nothing hovered", fakeClipboard{content: oldItem, clearOK: true}, "none"},
		{"cannot clear, nothing changes: the old text (M10)", fakeClipboard{content: newItem, clearOK: false, itemText: newItem}, ""},
	}
	for _, tt := range tests {
		f := tt.f
		f.t = time.Unix(1000, 0)
		_, err := copyAndRead(f.system())
		var ce *CopyError
		var re *ReadError
		got := ""
		switch {
		case err == nil:
		case errors.As(err, &ce):
			got = "copy"
		case errors.As(err, &re):
			got = "read"
		case errors.Is(err, ErrNoText):
			got = "none"
		default:
			got = "untyped: " + err.Error()
		}
		if got != tt.want {
			t.Errorf("%s: %q (err %v), want %q", tt.name, got, err, tt.want)
		}
	}
}

// wl-paste with an empty clipboard exits 1 saying so: that is no text, not
// a failure.
func TestReadOutput(t *testing.T) {
	exit := func(stderr string) error { return &exec.ExitError{Stderr: []byte(stderr)} }
	tests := []struct {
		name    string
		out     string
		err     error
		want    string
		wantErr bool
	}{
		{"text", "Rarity: Rare\nSkull Whorl\n", nil, "Rarity: Rare\nSkull Whorl", false},
		{"empty", "", exit("Nothing is copied\n"), "", false},
		{"no selection", "", exit("No selection\n"), "", false},
		{"no Wayland", "", exit("Failed to connect to a Wayland server\n"), "", true},
		{"missing", "", &exec.Error{Name: "wl-paste", Err: exec.ErrNotFound}, "", true},
	}
	for _, tt := range tests {
		got, err := readOutput([]byte(tt.out), tt.err)
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("%s: %q, %v", tt.name, got, err)
		}
	}
}
