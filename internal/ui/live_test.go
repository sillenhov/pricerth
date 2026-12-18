package ui

import (
	"errors"
	"strings"
	"testing"

	"pricerth/internal/price"
)

func TestLivePriceWindow(t *testing.T) {
	idle := (Check{}).model()
	idle.followChecks(Options{}, nil)
	if !idle.pinned || !idle.holdTimer() || idle.answer().Kind != answerMessage || !strings.Contains(idle.answer().Hint, "popups") || len(idle.quickActions()) != 0 {
		t.Fatal(idle.answer(), idle.quickActions())
	}
	opts := Options{League: "Example", ProjectDir: t.TempDir(), Remember: true}
	first := (Check{Item: rareRing(), Options: opts}).model()
	first.followChecks(opts, idle)
	first.redraw = func() {}
	if first.waitingForItem() || first.answer().Kind != answerChecking || first.desk.items.enabled {
		t.Fatal("following live items must not favorite every check")
	}
	r := similarResult()
	r.Item, r.Rates = first.item, testRates
	first.applyFinal(r)
	first.chooseUnit(price.UnitChaos)
	first.Panel = panelDetails
	if first.autoPlan() || !strings.Contains(first.band().text(), "Live checks") {
		t.Fatal(first.band())
	}

	var copies []*viewModel
	first.openOffer = func(c Check) {
		v := c.model()
		v.redraw = func() {}
		v.applyFinal(<-c.Final)
		if !v.pinned || v.live != nil || v.res == r || v.res.Item == r.Item || v.chosen != price.UnitChaos || !v.desk.items.enabled || !v.snapshot {
			t.Fatal("copy lost independence, settings or unit")
		}
		copies = append(copies, v)
	}
	first.openLiveCopy(false)
	first.desk.page = profitPage
	first.toggleWorkspace()
	if len(copies) != 2 || copies[0].desk.open || !copies[1].desk.open || copies[1].desk.page != profitPage || first.desk.open {
		t.Fatal("expected pinned popup and separate workspace")
	}
	first.toggleCommands()
	if len(copies) != 3 || !copies[2].desk.find.active || first.desk.find.active {
		t.Fatal("find must open in the copy")
	}
	failed := (Check{Err: errors.New("bad input")}).model()
	failed.followChecks(opts, first)
	if failed.waitingForItem() || failed.Error == "" || !failed.pinned {
		t.Fatal("capture error hidden")
	}
	next := (Check{Item: rareRing(), Options: opts}).model()
	next.followChecks(opts, failed)
	if next.chosen != price.UnitChaos || next.res != nil || next.Panel != panelNone || next.Error != "" || next.Done || copies[0].res == nil {
		t.Fatal("new check shared item state")
	}
}

func TestLiveQueuedWorkspace(t *testing.T) {
	v := newViewModel(rareRing(), "League")
	v.followChecks(Options{}, nil)
	v.redraw = func() {}
	var opened *Check
	v.openOffer = func(c Check) { opened = &c }
	v.toggleWorkspace()
	if opened != nil || !v.desk.pendingOpen {
		t.Fatal("workspace needs a price first")
	}
	v.applyFinal(similarResult())
	if opened == nil || opened.snapshot == nil || !opened.snapshot.expanded || v.desk.pendingOpen || v.desk.open {
		t.Fatal("workspace lost or took over price window")
	}
}
