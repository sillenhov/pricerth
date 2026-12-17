package ui

import (
	"os"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

func TestPresetGoalsAndFilters(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Projects"
	vm.deskRows()
	vm.target.keep = []string{"es"}
	vm.filters.rows = []price.FilterRow{{ID: "base", LockOnly: true}, {ID: "stat_1", Label: "ES"}}
	vm.filters.reset()
	vm.filters.draft[1].Weight = 2
	p := project.Preset{Name: "Helmet", Class: vm.item.Class, Filters: []price.FilterChoice{{ID: "base", Required: true}}, Goals: craft.GoalSet{Keep: []string{"es"}}}
	bad := p
	bad.Filters = []price.FilterChoice{{ID: "other", Required: true}}
	if vm.applyPreset(bad) == nil || vm.filters.draft[1].Weight != 2 {
		t.Fatal("partially applied incompatible preset")
	}
	vm.target.allowLoss, vm.target.compareEstimates = true, true
	if err := vm.applyPreset(p); err != nil || !vm.filters.draft[0].Required || vm.filters.draft[0].Weight != 1 || vm.filters.draft[1].Weight != 1 {
		t.Fatal(err)
	}
	if vm.target.allowLoss || vm.target.compareEstimates || !vm.target.preferOdds || vm.target.goalsCopy().LockedRolls["es"] != "88% increased Energy Shield" {
		t.Fatal("preset did not restore safe defaults and bind Keep to this item's actual roll")
	}
	vm.target.reset()
	vm.desk.projects.name = "Filter only"
	vm.savePreset()
	if vm.desk.problem != "" || len(vm.desk.projects.library.Presets) != 1 {
		t.Fatal(vm.desk.problem)
	}
	file, err := vm.sessions.store.WritePreset(vm.desk.projects.library.Presets[0])
	if err != nil {
		t.Fatal(err)
	}
	vm.desk.projects.code = file
	vm.importPreset()
	if vm.desk.problem != "" || len(vm.desk.projects.library.Presets) != 2 {
		t.Fatal(vm.desk.problem)
	}
}

func TestPresetPreviewDescribesRequirements(t *testing.T) {
	vm := deskFixture(t)
	vm.filters.rows = []price.FilterRow{{ID: "stat_1", Label: "Energy Shield"}}
	hybrid := "prefix|+# to Evasion Rating\n+# to maximum Energy Shield"
	p := project.Preset{Goals: craft.GoalSet{
		Keep: []string{"es"}, Remove: []string{"dex"},
		Add:   []craft.Goal{{ID: hybrid, Tier: 2}},
		Rules: craft.Constraints{Minimum: map[string]float64{hybrid: 75}, Any: []craft.Goal{{ID: "fire"}}, FreeSuffixes: 1},
	}, Filters: []price.FilterChoice{{ID: "stat_1", Required: true, Weight: 2}}}
	var preview string
	for _, row := range vm.presetPreview(p) {
		preview += row.label + " " + row.value + "\n"
	}
	for _, want := range []string{"Keep · increased Energy Shield", "Remove · Dexterity", "Add · Evasion Rating · maximum Energy Shield T2+ · ≥ 75", "One of · Fire Resistance", "1 suffix", "Energy Shield Required · 2×"} {
		if !strings.Contains(preview, want) {
			t.Errorf("missing %q in %s", want, preview)
		}
	}
}

func TestProjectHistoryAndPrivacy(t *testing.T) {
	vm := deskFixture(t)
	vm.item.Raw = "PRIVATE CLIPBOARD"
	vm.desk.page = "Projects"
	vm.savePlan()
	_, r := vm.deskRows()
	vm.desk.projects.name = "Named"
	pressForm(t, r, "Rename")
	if vm.sessions.current.Name != "Named" {
		t.Fatal(vm.desk.problem)
	}
	_, r = vm.deskRows()
	pressForm(t, r, "Finish")
	vm.desk.projects.paid = "2"
	vm.desk.projects.received = "3"
	vm.recordSale()
	path, err := vm.sessions.store.ExportHistory(vm.leagueName())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "PRIVATE") || !strings.Contains(string(b), "Named") || !strings.Contains(string(b), `"Received": 3`) {
		t.Fatal(err, string(b))
	}
	_, r = vm.deskRows()
	pressForm(t, r, "Delete")
	if len(vm.sessions.list) != 1 {
		t.Fatal("unconfirmed deletion")
	}
	_, r = vm.deskRows()
	pressForm(t, r, "Confirm deletion")
	if len(vm.sessions.list) != 0 {
		t.Fatal(vm.desk.problem)
	}
}
func TestProjectDeletionRevision(t *testing.T) {
	vm := deskFixture(t)
	vm.savePlan()
	x := *vm.sessions.current
	revision := x.Revision
	x.Name = "Changed"
	if err := vm.sessions.store.Save(&x); err != nil {
		t.Fatal(err)
	}
	if err := vm.sessions.store.DeleteRevision(x.ID, revision); err != project.ErrStale {
		t.Fatal(err)
	}
}
