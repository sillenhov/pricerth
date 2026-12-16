package ui

import (
	"testing"
	"unsafe"

	"pricerth/internal/price"
)

func TestNativeLayouts(t *testing.T) {
	if unsafe.Sizeof(windowClass{}) != 80 || unsafe.Sizeof(message{}) != 48 || unsafe.Sizeof(paintData{}) != 72 {
		t.Fatal("Win64 layout mismatch in WNDCLASSEXW, MSG or PAINTSTRUCT")
	}
}

func TestNativeDrainsSourcesBeforeFinal(t *testing.T) {
	for range 24 {
		u := make(chan price.Update, 1)
		u <- price.Update{Source: price.SourceResult{Source: price.SourceTrade, Note: "one"}}
		f := make(chan *price.Result, 1)
		f <- &price.Result{}
		w := &nativeWindow{vm: newViewModel(nil, ""), updates: u, final: f}
		w.tick()
		if !w.vm.Done || len(w.vm.sources) != 1 || w.vm.sources[0].Note != "one" {
			t.Fatal("queued update lost during finalization")
		}
	}
}

// Exercise character routing without opening windows or sending input.
func TestPlanShortcutIsNotTypedIntoTheSearch(t *testing.T) {
	guiLock.Lock()
	defer guiLock.Unlock()
	w := &nativeWindow{vm: newViewModel(nil, ""), ignorePlanChar: true}
	w.vm.Panel = panelTargets
	before := active
	active = w
	defer func() { active = before }()
	for _, r := range "Pphys" {
		nativeProc(0, wmChar, uintptr(r), 0)
	}
	if got := w.vm.target.query; got != "phys" {
		t.Fatalf("got query %q", got)
	}
}
