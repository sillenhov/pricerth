package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/project"
)

func TestSetupSearchAndShortcut(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.open = true
	vm.priceKey = func() (string, bool) { return "Example binding", false }
	var g projectWindows
	g.join(vm, func() {})
	vm.openSetup()
	if vm.renderPage() != "Display" {
		t.Fatal(vm.renderPage())
	}
	l, r := vm.deskRows()
	pressForm(t, r, "Test price shortcut")
	if !g.consumeShortcutTest() || g.consumeShortcutTest() {
		t.Fatal("test should consume exactly one activation")
	}
	pressForm(t, r, "Test price shortcut")
	vm.changePage("Plan")
	if g.consumeShortcutTest() {
		t.Fatal("captured outside setup")
	}
	vm.openSetup()
	vm.desk.settings.testUntil = time.Now().Add(-time.Hour)
	if g.consumeShortcutTest() {
		t.Fatal("expired activation")
	}
	l, _ = vm.deskRows()
	for _, row := range l {
		if row.label == "Search settings" {
			row.edit("restore BACK")
		}
	}
	l, _ = vm.deskRows()
	pressForm(t, l, "Backups & restore preview")
	if vm.desk.settings.tools.tab != "Backup" || vm.desk.settings.tools.preview != nil {
		t.Fatal("wrong screen or opened a file")
	}
}

func TestPracticeNavigation(t *testing.T) {
	vm := deskFixture(t)
	var picked project.WorkItem
	vm.desk.items.open = func(x project.WorkItem) { picked = x }
	vm.openSetup()
	_, r := vm.deskRows()
	pressForm(t, r, "Try the offline Tiara")
	if !picked.Practice || picked.Item != nil {
		t.Fatal("practice must not use a real checked item")
	}
	c := Check{Item: vm.item, Options: Options{Practice: true, NoHistory: true, Workspace: "Valuation", Reprice: vm.lookup}}
	p := c.model()
	p.redraw = func() {}
	p.applyFinal(&price.Result{Item: c.Item})
	p.toggleWorkspace()
	if p.renderPage() != "Valuation" || !strings.Contains(p.itemContext(), "Practice") {
		t.Fatal(p.renderPage(), p.itemContext())
	}
	p.toggleCommands()
	if len(p.deskNav()[0].buttons) != 1 {
		t.Fatal("practice exposes live settings")
	}
	p.toggleCommands()
	p.goPanel("Watch")
	if p.renderPage() != "Valuation" || p.sessions.store.Dir != "" {
		t.Fatal("practice accessed live projects")
	}
	p.toggleWorkspace()
	if !strings.Contains(strings.Join(p.band().Facts, " "), "fictional") {
		t.Fatal("unmarked practice popup")
	}
}

func TestSetupPreservesLegacyAndFutureSettings(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "display.json")
	vm := deskFixture(t)
	for _, version := range []string{"0", "99"} {
		data := "{\"Version\":" + version + ",\"Width\":940,\"Height\":640,\"Large\":true,\"Pages\":[\"Watch\",\"Items\",\"Trends\"]}"
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		vm.setupSessions(Options{ProjectDir: dir})
		vm.saveDisplay()
		if version == "0" {
			other := deskFixture(t)
			other.setupSessions(Options{ProjectDir: dir})
			if !other.desk.prefs.Large || other.desk.shortcut(0) != "Watch" || other.desk.prefs.Width != 940 {
				t.Fatal(other.desk.prefs)
			}
		} else if b, e := os.ReadFile(file); e != nil || string(b) != data || !vm.desk.futureDisplay {
			t.Fatal("rewrote unknown settings version", e)
		}
	}
}
