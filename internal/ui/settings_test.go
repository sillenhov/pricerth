package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pricerth/config"
	"pricerth/internal/price"
)

func TestSettingsPruneClearAndCancel(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(v, dir)
	}
	vm := deskFixture(t)
	vm.desk.items.enabled = true
	vm.desk.page, vm.desk.open = "Progress", true
	vm.saveDraft()
	if vm.desk.items.entry.ID == "" {
		t.Fatal(vm.desk.items.problem)
	}
	if err := os.MkdirAll(config.CacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	old := fmt.Sprintf(`[{"key":"0123456789abcdef0123456789abcdef","time":%d,"divine":2},{"key":"0123456789abcdef0123456789abcdef","time":%d,"divine":3}]`, time.Now().Add(-80*24*time.Hour).Unix(), time.Now().Add(-time.Hour).Unix())
	if err := os.WriteFile(filepath.Join(config.CacheDir(), "history-v1.json"), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	pressForm(t, vm.deskNav(), "Settings")
	press := func(side, label string) {
		l, r := vm.deskRows()
		if side == "left" {
			pressForm(t, l, label)
		} else {
			pressForm(t, r, label)
		}
	}
	press("left", "Data")
	press("left", "7 days")
	press("left", "Save data settings")
	if cfg, err := config.Load(); err != nil || cfg.HistoryDays != 7 {
		t.Fatal(cfg, err)
	}
	press("right", "View trends")
	_, rows := vm.deskRows()
	if strings.Contains(fmt.Sprint(rows), "30 days") || !strings.Contains(fmt.Sprint(rows), "7 days") {
		t.Fatal(rows)
	}
	press("right", "My sales")
	press("right", "365 days")
	press("right", "Estimate")
	vm.deskRows()
	if vm.desk.trend.days != 7 {
		t.Fatal(vm.desk.trend.days)
	}
	press("left", "Data settings")
	press("right", "Clear history…")
	press("right", "Cancel")
	if stats, err := price.HistoryUsage(config.CacheDir()); err != nil || stats.Estimates != 2 {
		t.Fatal(stats, err)
	}
	press("right", "30 days")
	press("right", "Prune…")
	press("right", "Confirm Prune")
	if stats, err := price.HistoryUsage(config.CacheDir()); err != nil || stats.Estimates != 1 {
		t.Fatal(stats, err)
	}
	press("right", "Clear history…")
	press("right", "Confirm Clear history")
	if stats, err := price.HistoryUsage(config.CacheDir()); err != nil || stats.Estimates != 0 || stats.Bytes != 0 {
		t.Fatal(stats, err)
	}
	if xs, e := vm.sessions.store.Items(); e != nil || len(xs) != 1 {
		t.Fatal("draft lost", xs, e)
	}
	press("left", "Pricing & crafts")
	press("left", "Divine")
	vm.desk.settings.budget = "12.5"
	press("right", "Save pricing settings")
	if cfg, err := config.Load(); err != nil || cfg.Crafts.BudgetDivine != 12.5 || cfg.Unit != "divine" || cfg.HistoryDays != 7 {
		t.Fatal(cfg, err)
	}
}

func TestTrendSummaryHasReadableChangeAndNoInventedPrices(t *testing.T) {
	end := time.Now()
	points := []price.TrendPoint{{At: end, Divine: 3}, {At: end.Add(-time.Hour), Divine: 2}}
	text := fmt.Sprint(trendSummary(points))
	for _, want := range []string{"Up 50%", "2 div → 3 div", "Median", "2.5 div"} {
		if !strings.Contains(text, want) {
			t.Fatal(text)
		}
	}
	if strings.Contains(fmt.Sprint(trendSummary(points[:1])), "%") {
		t.Fatal("one point presented as a change")
	}
	points[0].Divine = 8
	if !strings.Contains(fmt.Sprint(trendSummary(points)), "Up 300%") {
		t.Fatal(trendSummary(points))
	}
	vm := deskFixture(t)
	vm.desk.noHistory = true
	pressForm(t, vm.deskNav(), "Price")
	pressForm(t, vm.deskNav(), "Trends")
	_, r := vm.deskRows()
	if !strings.Contains(fmt.Sprint(r), "disabled") {
		t.Fatal(r)
	}
}
