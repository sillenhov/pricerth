//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppletCommand(t *testing.T) {
	a := newApplet()
	for _, tc := range []struct{ action, text, want string }{
		{"status", "", "ready"}, {"pause", "", "ok"}, {"check", "", "paused"}, {"runeshapes", "", "paused"}, {"status", "", "paused"},
		{"prices", "", "ok"}, {"resume", "", "ok"}, {"open", "copy", "ok"}, {"check", "", "ok"}, {"runeshapes", "", "ok"},
	} {
		got, err := a.Command(tc.action, tc.text)
		if err != nil || got != tc.want {
			t.Fatalf("command %s returned %q %v", tc.action, got, err)
		}
	}
	for _, want := range []string{"pause", "prices", "resume", "open", "check", "runeshapes"} {
		select {
		case c := <-a.events:
			if c.Action != want {
				t.Fatalf("event %q, want %q", c.Action, want)
			}
		default:
			t.Fatalf("missing %s", want)
		}
	}
	for _, bad := range [][2]string{{"open", ""}, {"open", strings.Repeat("x", 1<<20+1)}, {"read", "path"}, {"check", "hidden text"}, {"runeshapes", "hidden text"}, {"quit", "arg"}} {
		if _, err := a.Command(bad[0], bad[1]); err == nil {
			t.Errorf("accepted invalid %s", bad[0])
		}
	}
	if len(a.events) != 0 {
		t.Fatal("unexpected action")
	}
	if _, _, err := appletRequest([]string{"applet", "open", ""}); err == nil {
		t.Fatal("empty file path")
	}
	for _, args := range [][]string{{"runeshapes"}, {"applet", "runeshapes"}} {
		if action, text, err := appletRequest(args); err != nil || action != "runeshapes" || text != "" {
			t.Fatal(action, text, err)
		}
	}
	if action, text, err := appletRequest([]string{"applet", "prices"}); err != nil || action != "prices" || text != "" {
		t.Fatal(action, text, err)
	}
}

func TestAppletFullQueueDoesNotPause(t *testing.T) {
	a := newApplet()
	for range cap(a.events) {
		a.Command("home", "")
	}
	if _, err := a.Command("pause", ""); err == nil {
		t.Fatal("full queue")
	}
	if s, _ := a.Command("status", ""); s != "ready" {
		t.Fatal(s)
	}
}

func TestShortcutMarkerOwnedBySession(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pricerth-shortcut.pid")
	cleanup := publishShortcut(dir)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	cleanup = publishShortcut(dir)
	if err := os.WriteFile(file, []byte("different pid"), 0600); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(file); err != nil {
		t.Fatal("removed a newer marker", err)
	}
}
