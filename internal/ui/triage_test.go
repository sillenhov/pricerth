package ui

import (
	"strings"
	"testing"
)

func TestPortableUI(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(v, dir)
	}
	vm := deskFixture(t)
	vm.desk.open = true
	vm.desk.page = "Display"
	vm.desk.settings.tab = "Data"
	run := jobQueue(vm)
	l, _ := vm.deskRows()
	pressForm(t, l, "Notifications")
	l, r := vm.deskRows()
	pressForm(t, l, "Silence notifications · Off")
	pressForm(t, r, "Save notification rules")
	list, e := vm.sessions.store.Watches()
	if e != nil || !list.Hours.Enabled || list.Hours.End != 7 {
		t.Fatal(e, list)
	}
	vm.openTransfer()
	l, _ = vm.deskRows()
	pressForm(t, l, "Create backup")
	run(t)
	_, r = vm.deskRows()
	pressForm(t, r, "Preview file")
	run(t)
	_, r = vm.deskRows()
	v := &vm.desk.settings.tools
	file := v.path
	v.path += ".other"
	pressForm(t, r, "Confirm restore")
	if v.preview != nil || !strings.Contains(v.notice, "File changed") {
		t.Fatal("changed path accepted")
	}
	v.path = file
	_, r = vm.deskRows()
	pressForm(t, r, "Preview file")
	run(t)
	_, r = vm.deskRows()
	pressForm(t, r, "Confirm restore")
	if !strings.Contains(vm.desk.settings.tools.notice, "Restored") {
		t.Fatal(vm.desk.problem)
	}
}
