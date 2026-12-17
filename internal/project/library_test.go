package project

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

func libraryPreset() Preset {
	p := Preset{Name: "Hybrid defences", League: "Test", Patch: craft.RulesPatch, Class: "Body Armours", Base: "Assassin Garb", Goals: sample().Goals, Costs: craft.Economics{Budget: 12, Replacement: 3, ReplacementKnown: true}, CreatedAt: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	p.Goals.LockedRolls["prefix|Evasion"] = "private stat roll"
	hybrid := "prefix|+# to Evasion Rating\n+# to maximum Energy Shield"
	p.Goals.Add = append(p.Goals.Add, craft.Goal{ID: hybrid, Tier: 2})
	p.Goals.Rules = craft.Constraints{Minimum: map[string]float64{hybrid: 131}, FreeSuffixes: 1, Any: []craft.Goal{{ID: "suffix|+#% to Cold Resistance"}, {ID: "suffix|+#% to Lightning Resistance"}}}
	p.Filters = []price.FilterChoice{{ID: "base", Required: true}, {ID: "explicit.stat_12345678", Weight: 0.5}, {ID: "Energy Shield", Weight: 2, Required: true}}
	return p
}

func TestLibrarySave(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	lib, err := s.LoadLibrary()
	if err != nil || lib.Revision != 0 {
		t.Fatal("empty", err)
	}
	p := libraryPreset()
	sale := Sale{Name: "Bramble Cloak", League: "Test", Class: "Body Armours", Asking: 25, Estimated: 24, Received: 23, Spent: 1, SpentKnown: true}
	lib.Presets = []Preset{p}
	lib.Sales = []Sale{sale}
	if err = s.SaveLibrary(&lib); err != nil || lib.Revision != 1 || lib.Sales[0].At.IsZero() || lib.Presets[0].Goals.LockedRolls != nil || p.Goals.LockedRolls == nil {
		t.Fatal("first save", err)
	}
	path := filepath.Join(s.Dir, libraryFile)
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("private")) {
		t.Fatal("stored raw roll", err)
	}
	if runtime.GOOS != "windows" {
		if info, e := os.Stat(path); e != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("non-private library", e)
		}
	}
	saved, err := s.LoadLibrary()
	if err != nil || !reflect.DeepEqual(saved, lib) {
		t.Fatal("round-trip", err)
	}
	saved.Sales = nil
	if err = s.SaveLibrary(&saved); err != nil || saved.Revision != 2 {
		t.Fatal("edit", err)
	}
	if err = s.SaveLibrary(&lib); !errors.Is(err, ErrLibraryStale) || lib.Revision != 1 {
		t.Fatal("stale edit", err)
	}
	if got, e := s.LoadLibrary(); e != nil || !reflect.DeepEqual(got, saved) {
		t.Fatal("stale save overwrote data", e)
	}
	saved.Sales = []Sale{{Name: "Broken", Received: math.Inf(1)}}
	if err = s.SaveLibrary(&saved); err == nil || saved.Revision != 2 {
		t.Fatal("accepted infinite sale")
	}
	saved.Sales[0].Received = -1
	if err = s.SaveLibrary(&saved); err == nil || saved.Revision != 2 {
		t.Fatal("accepted negative sale")
	}
	if got, e := s.LoadLibrary(); e != nil || len(got.Sales) != 0 {
		t.Fatal("damaged prior version", e)
	}
	if s.SaveLibrary(nil) == nil {
		t.Fatal("missing library")
	}
}

func TestLibraryConcurrent(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	const count = 10
	errs := make(chan error, count)
	start := make(chan struct{})
	for range count {
		go func() {
			<-start
			errs <- s.SaveLibrary(&Library{Presets: []Preset{libraryPreset()}})
		}()
	}
	close(start)
	written := 0
	for range count {
		switch e := <-errs; e {
		case nil:
			written++
		case ErrLibraryStale:
		default:
			t.Fatal(e)
		}
	}
	got, err := s.LoadLibrary()
	if written != 1 || err != nil || got.Revision != 1 || len(got.Presets) != 1 {
		t.Fatal("overlapping saves", written, err)
	}
}

func TestLibraryUnsupported(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	path := filepath.Join(s.Dir, libraryFile)
	for _, data := range []string{"", "{", "null", `{"version":1}`, `{"version":2,"library":{"Revision":1}}`, `{"version":1,"library":{"Revision":1,"Raw":"ignored?"}}`, `{"version":1,"library":{"Revision":1,"Sales":[{"Name":"x","Spent":-5}]}}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.LoadLibrary(); err == nil {
			t.Fatal("read invalid file")
		}
		if err := s.SaveLibrary(&Library{Revision: 1}); err == nil {
			t.Fatal("overwrote invalid library")
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != data {
			t.Fatal("changed unknown version", err)
		}
	}
}

func TestPresetRoundTrip(t *testing.T) {
	p := libraryPreset()
	for _, x := range []Preset{p, {Name: "Filters only", Filters: p.Filters}} {
		text, err := ExportPreset(x)
		if err != nil || !strings.HasPrefix(text, presetPrefix) {
			t.Fatal(err)
		}
		before := x
		before.Goals.LockedRolls = nil
		got, err := ImportPreset(" " + text + "\n")
		if err != nil || !reflect.DeepEqual(before, got) {
			t.Fatal("portable preset", err, got)
		}
	}
	if p.Goals.LockedRolls == nil {
		t.Fatal("mutated caller")
	}
}

func TestExportHistoryOmitsPrivatePastes(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	s := sample()
	s.Name = "private " + strings.Repeat("a", 64)
	s.History = []Entry{
		{Action: "Exalted Orb", Change: "Added resistance", Known: true, Cost: 0.1},
		{Action: "Item Class: private copied item", Change: "token=private"},
	}
	if err := store.Save(&s); err != nil {
		t.Fatal(err)
	}
	file, err := store.ExportHistory(s.League)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil || bytes.Contains(b, []byte("private")) || bytes.Contains(b, []byte(s.ID)) || !bytes.Contains(b, []byte("Added resistance")) {
		t.Fatal("unexpected report", err, string(b))
	}
}

func importedCode(t *testing.T, data []byte) string {
	t.Helper()
	var buf bytes.Buffer
	z := zlib.NewWriter(&buf)
	if _, err := z.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return presetPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes())
}

func TestPresetMalformed(t *testing.T) {
	good, err := ExportPreset(libraryPreset())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(libraryPreset())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", good[:len(good)-5], good + "00", "PR9-" + strings.TrimPrefix(good, presetPrefix), strings.Repeat("X", maxPresetCode+1), importedCode(t, raw), importedCode(t, bytes.Repeat([]byte("X"), maxPresetJSON+1)), importedCode(t, []byte(`{"Name":"test","Raw":"secret","Filters":[{"ID":"base"}]}`)), importedCode(t, []byte(`{"Name":"test","Filters":[{"ID":"base"}]}{}`))} {
		if _, err := ImportPreset(bad); err == nil {
			t.Fatal("accepted invalid code", len(bad))
		}
	}
	for _, mutate := range []func(*Preset){
		func(p *Preset) { p.Name = "   " },
		func(p *Preset) { p.Name = "POESESSID=private" },
		func(p *Preset) { p.Base = "/home/person/private.txt" },
		func(p *Preset) { p.Name = "Item Class: Body Armours\nRarity: Rare" },
		func(p *Preset) { p.Filters[0].ID = strings.Repeat("a", 64) },
		func(p *Preset) { p.Filters[0].Weight = math.NaN() },
		func(p *Preset) { p.Filters[0].Weight = 4 },
		func(p *Preset) { p.Costs.Budget = -1 },
		func(p *Preset) { p.Goals.Rules.FreePrefixes = -1 },
		func(p *Preset) { p.Goals.Add[0].Tier = -1 },
		func(p *Preset) { p.Goals.Add[0].ID = "bad" },
		func(p *Preset) { p.Goals.Add[0].ID = p.Goals.Keep[0] },
	} {
		p := libraryPreset()
		mutate(&p)
		if _, err := ExportPreset(p); err == nil {
			t.Fatal("exported invalid preset")
		}
	}
}
