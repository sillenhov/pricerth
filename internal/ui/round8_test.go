package ui

import (
	"testing"

	"pricerth/internal/price"
)

// driversNote is the note under "What buyers pay for", "" without one.
func driversNote(vm *viewModel) string {
	for _, s := range vm.details() {
		if s.Heading == headingDrivers {
			return s.Note
		}
	}
	return ""
}

// Details says that defences and physical DPS are shown as at 20 % quality, when the user's item
// is below it and such a property is one of the things buyers pay for.
func TestDetailsQualityNote(t *testing.T) {
	const want = "Defences and physical DPS are shown as at 20% quality, the way buyers compare them."
	armour := []price.Driver{{Label: "Armour", Amount: "620", Units: 1.2}, {Label: "Energy Shield", Amount: "174", Units: 1},
		{Label: "Total maximum Life", Amount: "209", Units: 0.9}}
	ring := []price.Driver{{Label: "Rarity of Items found", Amount: "14%", Units: 2}, {Label: "Maximum Life", Amount: "74", Units: 1}}
	bow := []price.Driver{{Label: price.PropPhysicalDPS, Amount: "366", Units: 2}, {Label: "Accuracy Rating", Amount: "148", Units: 0.3}}
	evasion := []price.Driver{{Label: "Evasion Rating", Amount: "800", Units: 1}}
	total := []price.Driver{{Label: price.PropTotalDPS, Amount: "428", Units: 2}}
	for _, c := range []struct {
		name    string
		mine    *price.ItemSummary
		drivers []price.Driver
		want    string
	}{
		{"armour at 0%", &price.ItemSummary{Quality: 0}, armour, want},
		{"armour at 12%", &price.ItemSummary{Quality: 12}, armour, want},
		{"armour at 20%", &price.ItemSummary{Quality: 20}, armour, ""},
		{"armour at 23%", &price.ItemSummary{Quality: 23}, armour, ""},
		{"ring at 0%", &price.ItemSummary{Quality: 0}, ring, ""},
		{"bow at 0%", &price.ItemSummary{Quality: 0}, bow, want},
		{"evasion at 0%", &price.ItemSummary{Quality: 0}, evasion, want},
		{"total DPS at 0%", &price.ItemSummary{Quality: 0}, total, want},
		{"no item summary", nil, armour, ""},
	} {
		res := similarResult()
		res.Mine, res.Drivers = c.mine, c.drivers
		if got := driversNote(final(res)); got != c.want {
			t.Errorf("%s: note %q, want %q", c.name, got, c.want)
		}
	}
}

// Keep the count with confidence, or show a more useful reason for doubt.
func TestTrustNoRepeat(t *testing.T) {
	for _, c := range []struct {
		like         int
		reason, want string
	}{
		{12, "12 listings like yours", "12 close matches"},
		{1, "1 listing like yours", "1 close match"},
		{12, "few listings like yours", "12 close matches"},
		{12, "prices vary widely", "Prices vary widely"},
		{12, "", "12 close matches"},
		{0, "no listing close to yours", "No close stat matches"},
	} {
		res := similarResult()
		res.Like, res.ConfidenceReason = c.like, c.reason
		a := final(res).answer()
		if a.Trust.Reason != c.want || a.Meaning != "" {
			t.Errorf("%q: got %q with %q, want %q", c.reason, a.Trust.Reason, a.Meaning, c.want)
		}
	}
}
