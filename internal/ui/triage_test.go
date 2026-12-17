package ui

import (
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"strings"
	"testing"
	"time"
)

func TestAppraisalQueueLifecycle(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.items.enabled = true
	vm.res.Headline = price.Amount{Unit: price.UnitDivine, Value: 3}
	vm.queueCheck(vm.res)
	if q, _ := vm.sessions.store.Appraisals(); len(q) > 0 {
		t.Fatal("enabled by default")
	}
	vm.desk.prefs.Queue = true
	vm.desk.noHistory = true
	vm.queueCheck(vm.res)
	if q, _ := vm.sessions.store.Appraisals(); len(q) > 0 {
		t.Fatal("ignored no history")
	}
	vm.desk.noHistory = false
	vm.queueCheck(vm.res)
	if !vm.appraisalKey(1) {
		t.Fatal("key ignored")
	}
	q, e := vm.sessions.store.Appraisals()
	if e != nil || len(q) != 1 || q[0].Tag != "Craft" {
		t.Fatal(e, q)
	}
	vm.res.Headline = price.Amount{}
	if a := vm.answer(); a.Kind != answerMessage || a.Hint != "Tagged · Craft" {
		t.Fatalf("missing tag feedback without a price: %+v", a)
	}
	vm.res.Headline = price.Amount{Unit: price.UnitDivine, Value: 3}
	vm.desk.open = true
	vm.changePage("Queue")
	_, r := vm.deskRows()
	pressForm(t, r, "Add to comparison")
	vm.desk.prefs.Tags[1] = "Keep"
	vm.appraisalKey(1)
	if len(vm.desk.queue.compare) != 1 || vm.desk.queue.rows[0].Tag != "Keep" {
		t.Fatal("tag or compare")
	}
	vm.changePage("Items")
	if vm.appraisalKey(1) {
		t.Fatal("unrelated page changed tag")
	}
	if s := appraisalPrice(project.Appraisal{Price: vm.res.Headline, Basis: price.BasisBelow}); !strings.Contains(s, "Under") {
		t.Fatal(s)
	}
}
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
func BenchmarkAppraisalQueue(b *testing.B) {
	store := project.Store{Dir: b.TempDir()}
	for i := range b.N {
		q := project.Appraisal{Item: &parser.Item{Class: "Helmets", BaseType: "Steel Cap", Name: "Check " + count(i%100)}, League: "A", Checked: time.Now()}
		if _, e := store.Appraise(q); e != nil {
			b.Fatal(e)
		}
	}
}
