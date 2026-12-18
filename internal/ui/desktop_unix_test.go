//go:build !windows

package ui

import (
	"context"
	"pricerth/internal/price"
	"strings"
	"testing"
	"time"
)

func TestDesktopClientByWindow(t *testing.T) {
	data := `[{"pid":5,"mapped":true,"title":"pricerth · 1","address":"0xaa"},{"pid":5,"mapped":true,"title":"pricerth · 2","address":"0xbb"}]`
	got, ok := findWindow(data, 5, "pricerth · 2")
	if !ok || got.Address != "0xbb" {
		t.Fatal(got)
	}
	if _, ok = findWindow(data, 5, "pricerth · 3"); ok {
		t.Fatal("address from another workspace")
	}
	if !gameFocused("steam_app_2694490", "") || !gameFocused("Wine", "Path of Exile 2") || gameFocused(appID, "") || gameFocused("kitty", "Path of Exile 2") {
		t.Fatal("unsafe copy destination")
	}
}
func TestDesktopPauseAndHideInvalidateDelivery(t *testing.T) {
	for _, action := range []string{"pause", "hide"} {
		ctx, cancel := context.WithCancel(context.Background())
		d := desktop{pending: cancel}
		d.command(DesktopCommand{Action: action})
		if ctx.Err() == nil || d.pending != nil {
			t.Fatal(action)
		}
		cancel()
	}
}
func TestHomeAndProvisionalCheck(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c := HomeCheck()
	c.Options.ProjectDir = t.TempDir()
	vm := c.model()
	if !vm.home || !vm.desk.open || !vm.pinned || vm.res != nil {
		t.Fatal("home requires no price")
	}
	for _, p := range vm.deskPages() {
		vm.desk.page = p
		a, b := vm.deskRows()
		if len(a) == 0 || len(b) == 0 {
			t.Errorf("empty page %s", p)
		}
	}
	vm = Check{Options: Options{Recent: RecentQuote{At: time.Now(), Amount: price.Amount{Value: 2, Unit: price.UnitDivine}}}}.model()
	if a := vm.answer(); a.Kind != answerChecking || !strings.Contains(a.Sentence, "Last check") || a.Hint == "" {
		t.Fatal(a)
	}
	vm.applyFinal(nil)
	if vm.answer().Kind == answerChecking || vm.answer().Kind == answerPrice {
		t.Fatal("stale quote survived")
	}
}

func TestDesktopLiveReplacement(t *testing.T) {
	d := desktop{}
	pinned := newViewModel(rareRing(), "League")
	pinned.pinned = true
	d.windows = []*overlay{{vm: pinned}}
	if d.prices() != nil {
		t.Fatal("ordinary pin captured checks")
	}
	vm := newViewModel(rareRing(), "League")
	vm.followChecks(Options{}, nil)
	live := &overlay{vm: vm}
	d.windows = append(d.windows, live)
	if d.prices() != live {
		t.Fatal("missing tray window")
	}
	// A buffered result can already be queued on the GTK loop at handover.
	live.closed.Store(true)
	live.applyUpdate(price.Update{})
	live.applyFinal(similarResult())
	if vm.Done || len(vm.sources) > 0 {
		t.Fatal("retired window accepted a late result")
	}
	d.windows = d.windows[:1]
	if d.prices() != nil {
		t.Fatal("close did not restore popup routing")
	}
}

func TestDraggedPosition(t *testing.T) {
	old := rect{100, 200, 440, 200}
	for _, tc := range []struct {
		pos, size [2]int
		x, y      int
		drag      bool
	}{
		{[2]int{100, 200}, [2]int{550, 250}, 100, 200, false},
		{[2]int{45, 175}, [2]int{551, 251}, 100, 200, false},
		{[2]int{-870, 120}, [2]int{440, 200}, -870, 120, true},
		{[2]int{-925, 95}, [2]int{550, 250}, -870, 120, true},
	} {
		x, y, ok := draggedPosition(old, clientWindow{At: tc.pos, Size: tc.size})
		if ok != tc.drag || x != tc.x || y != tc.y {
			t.Fatal(tc, x, y, ok)
		}
	}
}
