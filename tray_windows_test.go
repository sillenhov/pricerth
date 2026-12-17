package main

import (
	"context"
	"errors"
	"testing"
	"unsafe"
)

func TestTrayNativeLayout(t *testing.T) {
	if unsafe.Sizeof(notificationData{}) != 976 || unsafe.Offsetof(notificationData{}.Icon) != 32 || unsafe.Sizeof(listenerWindowClass{}) != 80 || unsafe.Sizeof(windowsMessage{}) != 48 {
		t.Fatal("unexpected Win64 listener layout")
	}
}

func TestTraySwitchReservesBeforeSaving(t *testing.T) {
	old, _ := parseShortcut("Ctrl+Shift+F")
	held := map[uintptr]shortcut{1: old}
	blocked := errors.New("already assigned")
	failSave := true
	writes := 0
	l := listener{key: old, keyID: 1,
		bind: func(id uintptr, k shortcut) error {
			if k.label == "F9" {
				return blocked
			}
			held[id] = k
			return nil
		},
		unbind: func(id uintptr) { delete(held, id) },
		save: func(label string, move, auto bool) error {
			writes++
			if held[1] != old || held[2].label != label {
				t.Fatal("old and new keys must both be registered when writing")
			}
			if failSave {
				return errors.New("disk full")
			}
			return nil
		}}
	for _, s := range []string{"Ctrl+Alt+C", "F9", "Alt+F8"} {
		if l.apply(s, true, true) == nil || len(held) != 1 || held[1] != old || l.key != old || l.autoUpdate {
			t.Fatal("changed live settings after failure", s)
		}
	}
	if writes != 1 {
		t.Fatal("invalid shortcut reached disk")
	}
	failSave = false
	if err := l.apply("Alt+F8", true, true); err != nil || len(held) != 1 || held[2] != l.key || !l.autoUpdate || !l.closeOnMove {
		t.Fatal(err, held)
	}
}

func TestTrayPauseAndOverride(t *testing.T) {
	key, _ := parseShortcut("F6")
	saved := ""
	held, conflict := true, false
	l := listener{key: key, keyID: 1, savedKey: "Ctrl+Shift+P", override: true,
		bind: func(uintptr, shortcut) error {
			if conflict {
				return errors.New("in use")
			}
			held = true
			return nil
		},
		unbind: func(uintptr) { held = false },
		save:   func(label string, _, _ bool) error { saved = label; return nil }}
	if err := l.apply("F6", true, false); err != nil || saved != "Ctrl+Shift+P" {
		t.Fatal("override unexpectedly saved", err)
	}
	if l.togglePause() != nil || held || !l.paused {
		t.Fatal("did not release shortcut")
	}
	if err := l.apply("F8", false, false); err != nil || saved != "F8" || held || l.override {
		t.Fatal("saving while paused unexpectedly resumed", err)
	}
	conflict = true
	if l.togglePause() == nil || !l.paused || held {
		t.Fatal("resume lost paused state on conflict")
	}
	conflict = false
	if l.togglePause() != nil || l.paused || !held {
		t.Fatal("resume did not restore the shortcut")
	}
}

func TestTraySingleUpdate(t *testing.T) {
	calls := make(chan string, 2)
	l := listener{ctx: t.Context(), exe: "local", update: func(_ context.Context, path string) (string, bool, error) {
		calls <- path
		return "Installed.", true, nil
	}}
	l.beginUpdate()
	l.beginUpdate()
	l.work.Wait()
	if len(calls) != 1 || <-calls != "local" {
		t.Fatal("duplicate update or wrong binary")
	}
	l.completeUpdate()
	if l.pending != nil {
		t.Fatal("listener could not run another check")
	}
}
