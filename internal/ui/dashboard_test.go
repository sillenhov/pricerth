package ui

import (
	"slices"
	"testing"
	"time"
)

func TestDashboardPreferencesAndNavigation(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	pressForm(t, vm.deskNav(), "Settings")
	left, _ := vm.deskRows()
	pressForm(t, left, "Dashboard")
	left, right := vm.deskRows()
	pressForm(t, left, "Inventory totals · Shown")
	pressForm(t, right, "Craft")
	has := func(s string) bool {
		return slices.ContainsFunc(vm.workspaceTabs(), func(b formButton) bool { return b.label == s })
	}
	if has("Watch") || !has("Sandbox") || !has("Settings") {
		t.Fatal(vm.workspaceTabs())
	}
	if !vm.workspaceKey(1) || vm.desk.page != "Watch" || !has("Watch") {
		t.Fatal("hidden shortcut unavailable")
	}
	pressForm(t, vm.deskNav(), "More pages")
	if !has("Evidence") {
		t.Fatal("can't recover other pages")
	}
	pressForm(t, vm.deskNav(), "Fewer pages")
	pressForm(t, vm.deskNav(), "Settings")
	_, right = vm.deskRows()
	pressForm(t, right, "5 · Sandbox")
	_, right = vm.deskRows()
	pressForm(t, right, "Character")
	other := deskFixture(t)
	other.setupSessions(Options{ProjectDir: vm.sessions.store.Dir})
	p := other.desk.prefs.Dashboard
	if !p.HideWealth || !p.Compact || p.Pins[4] != "Character" {
		t.Fatal(p)
	}
	other.home = true
	tabs := other.workspaceTabs()
	want := []string{"Projects", "Items", "Queue", "Watch", "Trends", "Settings"}
	if len(tabs) != len(want) {
		t.Fatal("lost Home tabs")
	}
	for i, b := range tabs {
		if b.label != want[i] {
			t.Fatalf("Home tab %d: %s", i, b.label)
		}
	}
	other.home, other.crafts = false, false
	for _, b := range other.workspaceTabs() {
		if b.label == "Plan" {
			t.Fatal("unsupported page")
		}
	}
}

func TestChartSamplesDailyBucketsAndNavigation(t *testing.T) {
	vm := deskFixture(t)
	now := time.Date(2026, 1, 18, 12, 30, 0, 0, time.Local)
	var ps []chartPoint
	for i := range 10 {
		ps = append(ps, chartPoint{now.AddDate(0, 0, -2*i), float64(i + 1), "Local"})
	}
	v := chartView{}
	bars, details := vm.chartPanel(&v, ps)
	if !rowHas(details, now.Format("2 Jan 2006 · 15:04 MST"), "1 div") {
		t.Fatal(details)
	}
	if bars[2].fraction != .1 || !bars[2].buttons[0].active {
		t.Fatal("inconsistent scale")
	}
	bars[4].buttons[0].action()
	bars, details = vm.chartPanel(&v, ps)
	if !bars[4].buttons[0].active || !rowHas(details, ps[2].at.Format("2 Jan 2006 · 15:04 MST"), "3 div") || !rowHas(details, "Change since previous sample", "-25.00%") {
		t.Fatal(details)
	}
	pressForm(t, bars, "Older")
	bars, _ = vm.chartPanel(&v, ps)
	if bars[2].fraction != .8 || !bars[2].buttons[0].active {
		t.Fatal(bars)
	}
	pressForm(t, bars, "Daily median")
	ps = slices.Insert(ps, 1, chartPoint{now.Add(-time.Hour), 7, "older"})
	bars, details = vm.chartPanel(&v, ps)
	if !v.daily || v.page != 0 || v.pick != 0 || bars[2].fraction != .4 || !rowHas(details, "18 Jan 2026 · 2 samples", "4 div") || !rowHas(details, "Low to high", "1 div – 7 div") {
		t.Fatal(bars, details)
	}
	if len(chartData(ps, true)) != 10 {
		t.Fatal("invented or lost days")
	}
	bars, _ = vm.chartPanel(&v, []chartPoint{{now, 0, ""}, {now.AddDate(0, 0, -1), 0, ""}})
	if bars[2].fraction != 0 {
		t.Fatal("zero stock must have zero bar length")
	}
}
