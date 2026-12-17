package character

import (
	"context"
	_ "embed"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed swap.lua
var swapProgram string

var Metrics = map[string]string{
	"MovementSpeedMod": "Movement multiplier", "FullDPS": "Full DPS", "CombinedDPS": "Combined DPS", "TotalDPS": "Skill DPS", "AverageHit": "Average hit", "HitChance": "Hit chance", "Speed": "Actions per second",
	"TotalEHP": "Effective hit pool", "PhysicalMaximumHitTaken": "Max physical hit", "FireMaximumHitTaken": "Max fire hit", "ColdMaximumHitTaken": "Max cold hit", "LightningMaximumHitTaken": "Max lightning hit", "ChaosMaximumHitTaken": "Max chaos hit",
	"Life": "Life", "Mana": "Mana", "EnergyShield": "Energy shield", "Armour": "Armour", "Evasion": "Evasion", "FireResist": "Fire resistance", "ColdResist": "Cold resistance", "LightningResist": "Lightning resistance", "ChaosResist": "Chaos resistance", "Str": "Strength", "Dex": "Dexterity", "Int": "Intelligence", "Spirit": "Spirit",
}

type Change struct {
	Label         string
	Before, After float64
}
type Performance struct {
	Changes []Change
	Partial bool
	// Shared includes unchanged metrics needed to verify minimums.
	Shared map[string]Change
}

func compareTotals(before, after Values) Performance {
	p := Performance{Shared: map[string]Change{}}
	for k, label := range Metrics {
		a, ok := before[k]
		b, ok2 := after[k]
		if ok && ok2 {
			p.Shared[label] = Change{label, a, b}
		}
		if ok && ok2 && math.Abs(a-b) > .00001 {
			p.Changes = append(p.Changes, Change{label, a, b})
		}
	}
	slices.SortFunc(p.Changes, func(a, b Change) int { return strings.Compare(a.Label, b.Label) })
	return p
}

// CompareExports only attributes the comparison to a slot if no other
// supported slot changed. Skills, tree and configuration remain user controlled.
func CompareExports(a, b Profile, slot string) (Performance, error) {
	if !ValidSlot(slot) || a.Label != b.Label || a.Label == "Path of Building 2" || len(a.Build) == 0 || len(b.Build) == 0 {
		return Performance{}, fmt.Errorf("Use two exports of the same class and level with player totals.")
	}
	for _, p := range []Profile{a, b} {
		for k := range p.Items {
			if k == slot {
				continue
			}
			x, ok := a.Items[k]
			y, ok2 := b.Items[k]
			if !ok || !ok2 || x.Name != y.Name || !maps.Equal(x.Stats, y.Stats) {
				return Performance{}, fmt.Errorf("Equipment also changed in %s. Compare one slot at a time.", k)
			}
		}
	}
	if _, ok := b.Items[slot]; !ok {
		return Performance{}, fmt.Errorf("The second export needs equipment in %s.", slot)
	}
	return compareTotals(a.Build, b.Build), nil
}

func engineDir() string {
	if s := os.Getenv("PRICERTH_POB2"); s != "" {
		return s
	}
	if runtime.GOOS != "linux" {
		return ""
	}
	home := os.Getenv("XDG_DATA_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		home = filepath.Join(dir, ".local", "share")
	}
	return filepath.Join(home, "pricerth", "pob2", "src")
}
func EngineAvailable() bool {
	dir := engineDir()
	if !filepath.IsAbs(dir) {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "HeadlessWrapper.lua")); err != nil {
		return false
	}
	_, err := exec.LookPath("luajit")
	return err == nil
}

func CalculateSwap(ctx context.Context, input, slot, raw string) (Performance, error) {
	return CalculateLoadout(ctx, input, []Replacement{{Slot: slot, Raw: raw}})
}

type Replacement struct{ Slot, Raw string }

// CalculateLoadout equips the full set in one build before calculating caps.
func CalculateLoadout(ctx context.Context, input string, items []Replacement) (Performance, error) {
	if len(items) < 1 || len(items) > MaxReplacements {
		return Performance{}, fmt.Errorf("Choose one to %d different equipment slots.", MaxReplacements)
	}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.Slot] {
			return Performance{}, fmt.Errorf("Choose distinct equipment slots.")
		}
		seen[item.Slot] = true
		if !ValidSlot(item.Slot) || strings.TrimSpace(item.Raw) == "" || len(item.Raw) > 128*1024 {
			return Performance{}, fmt.Errorf("Check identified items with complete item text.")
		}
	}
	// Set the main hand before checking a quiver or off-hand.
	items = slices.Clone(items)
	for i, item := range items {
		if item.Slot == "Weapon 1" {
			items[0], items[i] = items[i], items[0]
			break
		}
	}
	data, err := decodeBuild(input)
	if err != nil {
		return Performance{}, err
	}
	if _, err = importXML(data); err != nil {
		return Performance{}, err
	}
	if !EngineAvailable() {
		return Performance{}, fmt.Errorf("Set up the local PoB2 engine first or compare two exports.")
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "luajit", "-e", swapProgram)
	cmd.Dir = engineDir()
	data = []byte(strings.ReplaceAll(string(data), "\r\n", "\n"))
	var request strings.Builder
	fmt.Fprintf(&request, "%d\n%s%d\n", len(data), data, len(items))
	for _, item := range items {
		raw := strings.ReplaceAll(item.Raw, "\r\n", "\n")
		fmt.Fprintf(&request, "%s\n%d\n%s", item.Slot, len(raw), raw)
	}
	cmd.Stdin = strings.NewReader(request.String())
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return Performance{}, ctx.Err()
	}
	if err != nil {
		return Performance{}, fmt.Errorf("PoB2 could not equip this setup without changing other slots. Check your build, items and slot choices.")
	}
	return readSwap(string(out))
}

func readSwap(text string) (Performance, error) {
	a, b := Values{}, Values{}
	done, partial := false, false
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 1 {
			switch f[0] {
			case "PRICERTH_END":
				done = true
			case "PRICERTH_PARTIAL":
				partial = true
			}
		}
		if len(f) != 4 || f[0] != "PRICERTH" || Metrics[f[1]] == "" {
			continue
		}
		x, e1 := strconv.ParseFloat(f[2], 64)
		y, e2 := strconv.ParseFloat(f[3], 64)
		if e1 == nil && e2 == nil && !math.IsNaN(x) && !math.IsNaN(y) && !math.IsInf(x, 0) && !math.IsInf(y, 0) {
			a[f[1]], b[f[1]] = x, y
		}
	}
	if _, ok := a["Life"]; !ok || !done {
		return Performance{}, fmt.Errorf("PoB2 returned incomplete totals. Try comparing two exports.")
	}
	p := compareTotals(a, b)
	p.Partial = partial
	return p, nil
}
