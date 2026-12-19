package ui

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/profit"
)

func scanWindow(dir, league string, private bool) *viewModel {
	vm := newViewModel(nil, league)
	vm.redraw = func() {}
	vm.sessions.store.Dir = dir
	vm.setupWorkspace(Options{ProjectDir: dir, NoHistory: private})
	vm.initializeFinder()
	return vm
}

func scanCards(vm *viewModel) string {
	left, right := vm.profitRows()
	var text []string
	for _, r := range append(left, right...) {
		text = append(text, r.label, r.value)
		for _, t := range r.tiles {
			text = append(text, t.title, t.caption)
		}
		for _, b := range r.buttons {
			text = append(text, b.label)
		}
	}
	return strings.Join(text, " ")
}

func completedScan() profit.Report {
	now := time.Now()
	r := profit.Report{League: "Example", At: now, Rates: price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}}
	for i, name := range []string{"One", "Two", "Three", "Four"} {
		l := price.Listing{Item: &price.ItemSummary{Class: "Boots", BaseType: "Boots", Name: name, ItemLevel: 80}, ID: "hidden-id-" + name, Seller: "private-seller", Amount: 2, Divine: .02, Currency: "exalted"}
		r.Results = append(r.Results, profit.Choice{Offer: profit.Offer{Listing: l, Origin: "Trade", Seen: now}, Group: profit.Recommended,
			Quote:    profit.Quote{Complete: true, Known: true, MaxCost: .03, Low: .15, Sellers: 4, Conservative: .1 - float64(i)*.01},
			Steps:    []profit.Step{{Name: "Apply quality", Material: "Armourer's Scrap", Count: 10, Known: true, Cost: .03}},
			Outcomes: []profit.Outcome{{Probability: .5}, {Probability: .5}},
		})
	}
	return r
}

func TestQuickProfitCategoryAndCache(t *testing.T) {
	dir := t.TempDir()
	vm, other := scanWindow(dir, "Example", false), scanWindow(dir, "Example", false)
	vm.links = projectWindows{vm: nil, other: nil}
	s := &vm.desk.finder
	clickProfit(t, vm, "All categories ▾")
	clickProfit(t, vm, "Armour")
	clickProfit(t, vm, "Any type ▾")
	clickProfit(t, vm, "Boots")
	f, err := s.quick.rules(nil)
	if err != nil || f.Category != "Boots" || s.quick.menu != "" || s.filters.Category != "" {
		t.Fatal(err, f)
	}
	vm.desk.prefs.ProfitCategory = f.Category
	vm.saveDisplay()
	r := completedScan()
	if !vm.finishQuickScan(r, f) {
		t.Fatal(vm.desk.problem)
	}
	path := vm.sessions.store.ProfitScanPath()
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "private-seller") || strings.Contains(string(b), "hidden-id") || strings.Contains(string(b), "Outcomes") {
		t.Fatal("snapshot missing or exposed live data", err)
	}
	if fi, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
		t.Fatal(fi, err)
	}
	if !strings.Contains(scanCards(other), "One Boots") {
		t.Fatal("other window missed update")
	}
	if scanWindow(dir, "Other", false).desk.finder.quick.last != nil || scanWindow(dir, "Example", true).desk.finder.quick.last != nil {
		t.Fatal("cross-league or private reload")
	}

	reopened := scanWindow(dir, "Example", false)
	if reopened.desk.finder.quick.category != "Boots" {
		t.Fatal("lost selected category")
	}
	for _, v := range []*viewModel{vm, reopened} {
		if v == vm {
			clickProfit(t, v, "Inspect")
			s.report.Expires = time.Now().Add(-time.Second)
		}
		text := scanCards(v)
		for _, part := range []string{"Last scan", "Saved estimates", "Boots · 10 ex", "One Boots", "Random craft", "Armourer's Scrap", "Maximum spend 5 ex", "Estimated resale 15 ex"} {
			if !strings.Contains(text, part) {
				t.Fatal("missing", part, text)
			}
		}
		for _, part := range []string{"Open on trade", "Travel to Hideout", "Trade site ↗", "Comparison expired"} {
			if strings.Contains(text, part) {
				t.Fatal("stale action", text)
			}
		}
		clickProfit(t, v, "Next 1 ›")
		if text := scanCards(v); !strings.Contains(text, "Four Boots") || !strings.Contains(text, "#4 of 4") {
			t.Fatal(text)
		}
	}
	clickProfit(t, vm, "Manual search")
	s.clearResults()
	clickProfit(t, vm, "‹ Simple scan")
	if !strings.Contains(scanCards(vm), "Four Boots") {
		t.Fatal("lost scan on manual search")
	}
	if err := vm.clearProfitScan(); err != nil || s.quick.last != nil || other.desk.finder.quick.last != nil {
		t.Fatal("clear failed", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestQuickProfitKeepsLastUntilCompleted(t *testing.T) {
	vm := scanWindow(t.TempDir(), "Example", false)
	s := &vm.desk.finder
	f, _ := s.quick.rules(nil)
	r := completedScan()
	vm.finishQuickScan(r, f)
	first := s.quick.last
	clickProfit(t, vm, "Next 1 ›")
	var opened string
	vm.browse = func(u string) { opened = u }
	buy := vm.buyButton(s.report, r.Results[3].Offer.Listing, "")
	clickProfit(t, vm, "All categories ▾")
	clickProfit(t, vm, "Weapons")
	buy.action()
	if text := scanCards(vm); opened != "" || !strings.Contains(text, "Four Boots") || !strings.Contains(text, "changed") {
		t.Fatal(text, opened)
	}
	f, _ = s.quick.rules(nil)
	vm.workCtx = context.Background()
	posts := make(chan func(), 1)
	vm.post = func(f func()) { posts <- f }
	vm.runJob("Scanning", func(ctx context.Context) (func(), error) {
		<-ctx.Done()
		return func() { vm.finishQuickScan(profit.Report{}, f) }, nil
	})
	s.preview = &profit.Report{At: time.Now(), League: "Example", Rates: r.Rates, Markets: profit.MarketReview{Leads: []profit.MarketLead{{Buy: "Preview", Cost: .01, Profit: .1}}}}
	if text := scanCards(vm); !strings.Contains(text, "Four Boots") || !strings.Contains(text, "previous scan") || strings.Contains(text, "Preview") {
		t.Fatal(text)
	}
	vm.cancelJob()
	select {
	case apply := <-posts:
		apply()
	case <-time.After(2 * time.Second):
		t.Fatal("job never stopped")
	}
	if s.quick.last != first || s.quick.index != 3 {
		t.Fatal("cancel lost ranking")
	}
	r.Results = nil
	r.Coverage.Problem = "Rate limited"
	if vm.finishQuickScan(r, f) || s.quick.last != first || s.quick.index != 3 || !strings.Contains(vm.desk.problem, "Rate limited") {
		t.Fatal("failed search replaced ranking")
	}
	r.Coverage.Problem = ""
	if !vm.finishQuickScan(r, f) || s.quick.last == first || s.quick.index != 0 || s.quick.last.Category != "Weapons" {
		t.Fatal("empty successful search not applied")
	}
	if text := scanCards(scanWindow(vm.sessions.store.Dir, "Example", false)); !strings.Contains(text, "No clear profit found") || strings.Contains(text, "Four Boots") {
		t.Fatal(text)
	}
}

func TestQuickProfitInvalidAndPrivateCache(t *testing.T) {
	dir := t.TempDir()
	vm := scanWindow(dir, "Example", true)
	f, _ := vm.desk.finder.quick.rules(nil)
	vm.finishQuickScan(completedScan(), f)
	path := vm.sessions.store.ProfitScanPath()
	if _, err := os.Stat(path); !os.IsNotExist(err) || vm.desk.finder.quick.last == nil {
		t.Fatal("private cache", err)
	}
	for _, data := range []string{"{", `{"League":"Example","At":"2026-01-01T10:00:00Z","Budget":{"Value":1,"Unit":"exalted"},"Deals":[{"Listing":{}}]}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if v := scanWindow(dir, "Example", false); v.desk.finder.quick.last != nil {
			t.Fatal("invalid snapshot loaded")
		}
	}
}

func TestQuickProfitOnlyRestoresSupportedForges(t *testing.T) {
	dir := t.TempDir()
	vm := scanWindow(dir, "Example", false)
	r := completedScan()
	budget := price.Amount{Value: 10, Unit: price.UnitChaos}
	recipe := profit.ForgeRecipe{Name: "Rampart Raptor", Class: "Crossbows", Base: "Tense Crossbow", Upgrade: "Runeforged Tense Crossbow", Verisium: 285}
	deal := func(level int, evidence *profit.ForgeEvidence) quickDeal {
		f := &profit.ForgePrices{ForgeRecipe: recipe, Start: .01, Ore: .10, Crest: .01, Evidence: evidence}
		m := &profit.MarketLead{Buy: recipe.Name, Sell: recipe.Upgrade, Forge: f, Cost: .12, Proceeds: .30, Profit: .18, ROI: 1.5, CheckedAsks: true}
		item := &price.ItemSummary{Name: recipe.Name, BaseType: recipe.Base, Class: recipe.Class, Rarity: "Unique", ItemLevel: level}
		return quickDeal{Name: recipe.Name, Market: m, Spend: m.Cost, Gain: m.Profit, Buy: []quickAsk{{Item: item, Divine: f.Start, Amount: 1, Currency: "exalted"}}}
	}
	old := deal(8, nil)
	r.Markets.Leads = []profit.MarketLead{*old.Market}
	saved := summarizeScan(&r, budget, "")
	if len(saved.Deals) != 4 || !strings.Contains(saved.ForgeNote, "Rampart Raptor skipped") {
		t.Fatal("missing explanation for rejected item", saved.ForgeNote)
	}
	supported := deal(67, &profit.ForgeEvidence{Sellers: 3, LowLevel: 70, HighLevel: 82, LowestAsk: .61, ResaleLimit: .61, EquipLevel: 38,
		Rolls: "49% physical damage · 31% attack speed · 22% bolt speed"})
	saved.Deals = append([]quickDeal{old, supported}, saved.Deals...)
	if err := vm.sessions.store.SaveProfitScan(saved); err != nil {
		t.Fatal(err)
	}
	reopened := scanWindow(dir, "Example", false)
	restored := reopened.desk.finder.quick.last
	if restored == nil || len(restored.Deals) != 5 || restored.Deals[0].Buy[0].Item.ItemLevel != 67 {
		t.Fatal("failed to isolate outdated recipe estimates")
	}
	text := scanCards(reopened)
	for _, part := range []string{"Older Runeforging estimates hidden", "Estimated profit if sold", "One Boots", "Rampart Raptor · Item level 67", "Equip at level 38 after forging", supported.Market.Forge.Evidence.Rolls,
		"3 sellers · Item level 70–82", "Lowest ask · Runeforged Tense Crossbow", "Est. resale · Runeforged Tense Crossbow"} {
		if !strings.Contains(text, part) {
			t.Fatal("missing", part, text)
		}
	}
	if strings.Contains(text, "Travel to Hideout") || strings.Contains(text, "Item level 8 ") {
		t.Fatal("unsafe saved offer", text)
	}
}
