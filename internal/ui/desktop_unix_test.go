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
