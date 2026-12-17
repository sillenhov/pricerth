//go:build !windows

package clipboard

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCopyOnce(t *testing.T) {
	failed := errors.New("failed")
	const same = "Item Class: Helmets\nRarity: Rare\nDoom Visor"
	for _, tt := range []struct {
		name                   string
		sent, waiting, reading error
		changed                bool
		text                   string
		wantErr                string
		reads                  int
	}{
		{"game copied a new offer", nil, nil, nil, true, same, "", 1},
		{"no offer never replays old text", nil, nil, nil, false, same, "none", 0},
		{"empty selection", nil, nil, nil, true, "", "none", 1},
		{"copy failed", failed, nil, nil, true, same, "copy", 0},
		{"compositor disconnected", nil, failed, nil, true, same, "read", 0},
		{"missing wl-paste", nil, nil, failed, true, same, "read", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for range 2 {
				sent, reads := 0, 0
				text, err := copyOnce(func() error { sent++; return tt.sent }, func() (bool, error) { return tt.changed, tt.waiting }, func() (string, error) { reads++; return tt.text, tt.reading })
				if reads != tt.reads || sent != 1 {
					t.Errorf("sends %d, reads %d", sent, reads)
				}
				var ce *CopyError
				var re *ReadError
				kind := ""
				switch {
				case errors.As(err, &ce):
					kind = "copy"
				case errors.As(err, &re):
					kind = "read"
				case errors.Is(err, ErrNoText):
					kind = "none"
				case err != nil:
					t.Fatal(err)
				}
				if tt.wantErr != kind || err == nil && text != tt.text || err != nil && text != "" {
					t.Fatalf("text %q error %v", text, err)
				}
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
