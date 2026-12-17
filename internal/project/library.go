package project

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pricerth/internal/craft"
	"pricerth/internal/filelock"
	"pricerth/internal/price"
)

type Library struct {
	Rolls       []Roll        `json:",omitempty"`
	Roadmaps    []Roadmap     `json:",omitempty"`
	Withdrawals []Withdrawal  `json:",omitempty"`
	Owned       []Holding     `json:",omitempty"`
	Wealth      []WealthPoint `json:",omitempty"`
	Revision    uint64
	Presets     []Preset
	Sales       []Sale
}

type Preset struct {
	Name, League, Patch, Class, Base string
	Goals                            craft.GoalSet
	Filters                          []price.FilterChoice
	Costs                            craft.Economics
	CreatedAt                        time.Time
}

type Sale struct {
	Acquired                           time.Time   `json:",omitzero"`
	Investment                         *Investment `json:",omitempty"`
	Listing                            *ListingLog `json:",omitempty"`
	Features                           string      `json:",omitempty"`
	Hours                              float64     `json:",omitempty"`
	Name, League, Class                string
	Base, Rarity                       string
	Corrupted                          bool
	Estimated, Asking, Received, Spent float64
	Quick, Patient                     float64 `json:",omitempty"`
	SpentKnown                         bool
	At                                 time.Time
}

const (
	libraryFile    = "craft-library.json"
	libraryVersion = 1
	presetPrefix   = "PR1-"
	maxPresetCode  = 32 << 10
	maxPresetJSON  = 64 << 10
	maxLibraryJSON = 32 << 20
)

var ErrLibraryStale = errors.New("the library changed elsewhere. Reload it before saving")

type libraryDisk struct {
	Version int      `json:"version"`
	Data    *Library `json:"library"`
}

func (s Store) LoadLibrary() (Library, error) { return s.library(nil) }

func (s Store) SaveLibrary(lib *Library) error {
	if lib == nil {
		return errors.New("missing library")
	}
	saved, err := s.library(lib)
	if err == nil {
		*lib = saved
	}
	return err
}

func strictJSON(data []byte, target any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return utf8.Valid(data) && d.Decode(target) == nil && d.Decode(new(any)) == io.EOF
}

// The lock file stays in place while saveLocal atomically replaces the
// data file. Reading, checking the revision and saving share the lock.
func (s Store) library(update *Library) (Library, error) {
	if s.Dir == "" {
		return Library{}, errors.New("no library directory configured")
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return Library{}, err
	}
	path := filepath.Join(s.Dir, libraryFile)
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return Library{}, err
	}
	defer lock.Close()
	if err := filelock.Exclusive(lock); err != nil {
		return Library{}, err
	}
	defer filelock.Unlock(lock)
	var current Library
	f, err := os.Open(path)
	if err == nil {
		data, readErr := io.ReadAll(io.LimitReader(f, maxLibraryJSON+1))
		f.Close()
		if readErr != nil {
			return Library{}, readErr
		}
		var disk libraryDisk
		if len(data) > maxLibraryJSON || !strictJSON(data, &disk) || disk.Version != libraryVersion || disk.Data == nil || disk.Data.Revision == 0 {
			return Library{}, errors.New("unsupported or incomplete library file")
		}
		current = *disk.Data
		if err := current.validate(); err != nil {
			return Library{}, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Library{}, err
	}
	if update == nil {
		return current, nil
	}
	if update.Revision != current.Revision || current.Revision == math.MaxUint64 {
		return Library{}, ErrLibraryStale
	}
	next := *update
	next.Revision++
	next.Presets = slices.Clone(next.Presets)
	next.Sales = slices.Clone(next.Sales)
	now := time.Now().UTC()
	for i := range next.Presets {
		p := &next.Presets[i]
		p.Goals.LockedRolls = nil
		if p.CreatedAt.IsZero() {
			p.CreatedAt = now
		}
	}
	for i := range next.Sales {
		if next.Sales[i].At.IsZero() {
			next.Sales[i].At = now
		}
	}
	if err := next.validate(); err != nil {
		return Library{}, err
	}
	data, err := json.Marshal(libraryDisk{libraryVersion, &next})
	if err != nil {
		return Library{}, err
	}
	if len(data) > maxLibraryJSON {
		return Library{}, errors.New("library exceeds 32 MiB")
	}
	if err := saveLocal(path, json.RawMessage(data)); err != nil {
		return Library{}, err
	}
	return next, nil
}

// Only short labels, modifier families and stat filter identifiers belong
// in a preset. Refuse common paste mistakes in user-editable fields.
var privateLabel = regexp.MustCompile(`(?i)[0-9a-f]{32,}|poesessid|authorization:|bearer\s+|(?:access|refresh)[_-]?token|(?:password|token|secret|api[_-]?key)\s*[:=]|item class:|://|(?:^|\s)(?:/|[~.]/|\.\./|[a-z]:\\|\\\\)\S`)

func libraryLabel(s string) bool {
	return len(s) <= 256 && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0 && !privateLabel.MatchString(s)
}

func familyID(id string) bool {
	side, stat, ok := strings.Cut(id, "|")
	if !ok || (side != "prefix" && side != "suffix") || len(stat) > 1024 {
		return false
	}
	for line := range strings.SplitSeq(stat, "\n") {
		if strings.TrimSpace(line) == "" || !libraryLabel(line) {
			return false
		}
	}
	return true
}

func (l Library) validate() error {
	seen := map[string]bool{}
	for _, r := range l.Roadmaps {
		if seen[r.League] {
			return errors.New("duplicate roadmap league")
		}
		seen[r.League] = true
		if err := r.validate(); err != nil {
			return err
		}
	}
	if err := l.validateInvestments(); err != nil {
		return err
	}
	if err := l.checkRolls(); err != nil {
		return err
	}
	if err := l.checkListings(); err != nil {
		return err
	}
	if err := l.checkInventory(); err != nil {
		return err
	}
	for _, p := range l.Presets {
		if err := p.validate(); err != nil {
			return err
		}
	}
	for _, s := range l.Sales {
		if !s.Listing.valid() || strings.TrimSpace(s.Name) == "" || !libraryLabel(s.Name) || !libraryLabel(s.Features) || !libraryLabel(s.Class) || !libraryLabel(s.Base) || !libraryLabel(s.Rarity) || !libraryLabel(s.League) ||
			!money(s.Hours) || s.Hours > 8760 && s.Listing == nil || !money(s.Estimated) || !money(s.Quick) || !money(s.Patient) || !money(s.Asking) || !money(s.Received) || s.Received == 0 || !money(s.Spent) {
			return errors.New("invalid sale name or amount")
		}
	}
	return nil
}

func (p Preset) validate() error {
	if strings.TrimSpace(p.Name) == "" || !libraryLabel(p.Name) || !libraryLabel(p.League) || !libraryLabel(p.Patch) || !libraryLabel(p.Class) || !libraryLabel(p.Base) {
		return errors.New("use a short preset name and item labels without private data")
	}
	c := p.Costs
	if !money(c.Initial) || !money(c.Salvage) || !money(c.Finished) || !money(c.Budget) || !money(c.Replacement) || c.ReplacementKnown && c.Salvage > c.Replacement {
		return errors.New("invalid preset amounts")
	}
	g, r := p.Goals, p.Goals.Rules
	if g.LockedRolls != nil || len(g.Add)+len(g.Keep)+len(g.Remove) > 24 || len(r.Any) > 8 || len(r.Prefer) > 3 || len(r.Avoid) > 12 || r.FreePrefixes < 0 || r.FreePrefixes > 4 || r.FreeSuffixes < 0 || r.FreeSuffixes > 4 || len(p.Filters) > 128 {
		return errors.New("unsupported preset size or item-specific locks")
	}
	ids := map[string]bool{}
	for _, x := range slices.Concat(g.Add, r.Any, r.Prefer) {
		if !familyID(x.ID) || ids[x.ID] || x.Tier < 0 || x.Tier > 100 {
			return errors.New("invalid preset modifier or tier")
		}
		ids[x.ID] = true
	}
	for _, id := range g.Keep {
		if !familyID(id) || ids[id] {
			return errors.New("invalid or duplicate preset modifier")
		}
		ids[id] = true
	}
	for id, n := range r.Minimum {
		if !ids[id] || slices.ContainsFunc(r.Prefer, func(x craft.Goal) bool { return x.ID == id }) || math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New("invalid preset minimum")
		}
	}
	for _, id := range slices.Concat(g.Remove, r.Avoid) {
		if !familyID(id) || ids[id] {
			return errors.New("invalid or duplicate preset exclusion")
		}
		ids[id] = true
	}
	filters := map[string]bool{}
	for _, f := range p.Filters {
		if strings.TrimSpace(f.ID) == "" || !libraryLabel(f.ID) || filters[f.ID] || f.Weight != 0 && !(f.Weight >= 0.5 && f.Weight <= 3) {
			return errors.New("invalid preset filter or weight")
		}
		filters[f.ID] = true
	}
	if len(ids)+len(filters)+r.FreePrefixes+r.FreeSuffixes == 0 && c == (craft.Economics{}) {
		return errors.New("choose goals, filters or costs for the preset")
	}
	return nil
}

// Portable presets include only the selected families. The target item
// supplies the exact rolls for Keep when the player applies the preset.
func ExportPreset(p Preset) (string, error) {
	p.Goals.LockedRolls = nil
	if err := p.validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > maxPresetJSON {
		return "", errors.New("invalid or oversized preset")
	}
	var buf bytes.Buffer
	z := zlib.NewWriter(&buf)
	if _, err := z.Write(raw); err != nil {
		return "", err
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	text := presetPrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes())
	if len(text) > maxPresetCode {
		return "", errors.New("preset code exceeds 32 KiB")
	}
	return text, nil
}

func ImportPreset(text string) (Preset, error) {
	fail := errors.New("invalid or unsupported preset code")
	if len(text) > maxPresetCode {
		return Preset{}, fail
	}
	code, ok := strings.CutPrefix(strings.TrimSpace(text), presetPrefix)
	if !ok {
		return Preset{}, fail
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(code)
	if err != nil {
		return Preset{}, fail
	}
	buf := bytes.NewReader(data)
	z, err := zlib.NewReader(buf)
	if err != nil {
		return Preset{}, fail
	}
	defer z.Close()
	raw, err := io.ReadAll(io.LimitReader(z, maxPresetJSON+1))
	var p Preset
	if err != nil || len(raw) > maxPresetJSON || buf.Len() != 0 || !strictJSON(raw, &p) {
		return Preset{}, fail
	}
	if err := p.validate(); err != nil {
		return Preset{}, err
	}
	return p, nil
}
