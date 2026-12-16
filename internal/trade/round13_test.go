package trade

import (
	"testing"

	"pricerth/internal/parser"
)

// ---- a corrupted gem not listed at its exact level ----

// gemMisc is the misc filter id of s (zero without it).
func gemMisc(s *SearchRequest, id string) Filter {
	if s == nil {
		return Filter{}
	}
	g := s.Query.Filters[GroupMisc]
	if g == nil {
		return Filter{}
	}
	return g.Filters[id]
}

// A corrupted gem plans two fallbacks: the same search from its level up
// (sockets kept; a ceiling), then at its exact level with one support
// socket fewer (none at 0; a floor). An uncorrupted gem plans none.
func TestCorruptedGemFallbacks(t *testing.T) {
	corr := fixtureItem(t, "gem_herald_of_ice_corrupted") // level 18, 4 sockets
	p := BuildQuery(corr, nil, fakeGame{})
	hl := p.HigherLevel
	if hl == nil || hl.Kind != FallbackGemLevel || hl.Level != 18 {
		t.Fatalf("higher level %+v", hl)
	}
	if f := gemMisc(hl.Search, "gem_level"); f.Min == nil || *f.Min != 18 || f.Max != nil {
		t.Errorf("higher level: gem_level %+v, want ≥ 18", f)
	}
	if f := gemMisc(hl.Search, "gem_sockets"); f.Min == nil || *f.Min != 4 {
		t.Errorf("higher level: gem_sockets %+v, want ≥ 4", f)
	}
	if hl.Search.Query.Type != "Herald of Ice" || gemMisc(hl.Search, "corrupted").Option != "true" {
		t.Errorf("higher level: %s", describeQuery(hl.Search.Query))
	}
	fs := p.FewerSockets
	if fs == nil || fs.Kind != FallbackSockets || fs.Sockets != 4 {
		t.Fatalf("fewer sockets %+v", fs)
	}
	if f := gemMisc(fs.Search, "gem_level"); f.Min == nil || *f.Min != 18 || f.Max == nil || *f.Max != 18 {
		t.Errorf("fewer sockets: gem_level %+v, want exactly 18", f)
	}
	if f := gemMisc(fs.Search, "gem_sockets"); f.Min == nil || *f.Min != 3 {
		t.Errorf("fewer sockets: gem_sockets %+v, want ≥ 3", f)
	}
	// The exact search is unchanged by the fallbacks (they are copies).
	if f := gemMisc(p.Search, "gem_level"); f.Max == nil || *f.Max != 18 {
		t.Errorf("exact: gem_level %+v", f)
	}
	if f := gemMisc(p.Search, "gem_sockets"); f.Min == nil || *f.Min != 4 {
		t.Errorf("exact: gem_sockets %+v", f)
	}

	one := *corr
	one.GemSockets = 1
	p = BuildQuery(&one, nil, fakeGame{})
	if p.FewerSockets == nil {
		t.Fatal("1 socket: no fewer-sockets search")
	}
	if _, ok := p.FewerSockets.Search.Query.Filters[GroupMisc].Filters["gem_sockets"]; ok {
		t.Errorf("1 socket: the fewer search still filters sockets")
	}
	none := *corr
	none.GemSockets = 0
	if p = BuildQuery(&none, nil, fakeGame{}); p.HigherLevel == nil || p.FewerSockets != nil {
		t.Errorf("no sockets: higher %v, fewer %v", p.HigherLevel != nil, p.FewerSockets != nil)
	}

	unc := *corr
	unc.Corrupted = false
	if p = BuildQuery(&unc, nil, fakeGame{}); p.HigherLevel != nil || p.FewerSockets != nil {
		t.Errorf("uncorrupted: higher %v, fewer %v", p.HigherLevel != nil, p.FewerSockets != nil)
	}
}

// m-1 (b2-value-filter): the socket filter is not a value filter: a Normal
// base whose only filter is its sockets is searched from its own item
// level up, not by its item level band, and has no ladder.
func TestSocketFilterIsNotAValue(t *testing.T) {
	item := &parser.Item{Class: "Body Armours", Rarity: parser.RarityNormal, BaseType: "Warlord Cuirass", ItemLevel: 80, RuneSockets: 3, Corrupted: true}
	p := BuildQuery(item, snapshotIndex(t), snapshotGame(t))
	q := p.Search.Query
	if f := q.Filters[GroupEquipment].Filters[socketFilterID]; f.Min == nil || *f.Min != 3 {
		t.Errorf("sockets %+v", f)
	}
	if f := q.Filters[GroupType].Filters["ilvl"]; f.Min == nil || *f.Min != 80 {
		t.Errorf("ilvl %+v, want ≥ 80 (not the band's 75)", f)
	}
	if p.Ladder != nil {
		t.Error("a ladder for a base")
	}
	// A rare ring with a socket (any is above the maximum of jewellery)
	// and no searched stat: its socket alone builds no ladder.
	ring := &parser.Item{Class: "Rings", Rarity: parser.RarityRare, BaseType: "Ruby Ring", ItemLevel: 80, RuneSockets: 1}
	p = BuildQuery(ring, snapshotIndex(t), snapshotGame(t))
	if f := p.Search.Query.Filters[GroupEquipment].Filters[socketFilterID]; f.Min == nil || *f.Min != 1 {
		t.Errorf("ring: sockets %+v", f)
	}
	if p.Ladder != nil {
		t.Errorf("ring: a ladder on its socket alone (near %s)", describeQuery(p.Ladder.Near().Search.Query))
	}
}

func TestGemCorruptionDepth(t *testing.T) {
	item := fixtureItem(t, "gem_herald_of_ice_corrupted")
	for _, want := range []string{"true", "false"} {
		item.TwiceCorrupted = want == "true"
		p := BuildQuery(item, nil, fakeGame{})
		for _, s := range []*SearchRequest{p.Search, p.FewerSockets.Search, p.HigherLevel.Search} {
			if got := gemMisc(s, "twice_corrupted").Option; got != want {
				t.Errorf("gem depth %s, want %s", got, want)
			}
		}
	}
}

func TestBloodmarkPlaceholder(t *testing.T) {
	if !IsPlaceholder("Bloodmark") || !IsPlaceholder("Bloodmark (suffix)") || IsPlaceholder("increased Bloodmark effect") {
		t.Error("pending Bloodmark detection")
	}
}
