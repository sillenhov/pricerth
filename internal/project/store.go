package project

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pricerth/internal/filelock"
)

const (
	formatVersion = 1
	filename      = "craft-sessions.json"
)

// ErrStale includes saves made from a copy that has since been deleted,
// paused by another process, or superseded by a newer revision.
var ErrStale = errors.New("this craft session changed elsewhere. Reload it before saving")

type diskState struct {
	Version  int            `json:"version"`
	Sessions []CraftSession `json:"sessions"`
}

// A normal or magic item can change name on upgrade. Keep one automatic
// match per base, class, level and league, including across rarity changes.
type projectScope struct {
	league, class, base string
	level               int
}

func (s CraftSession) scope() projectScope {
	it := s.Current
	if it == nil {
		it = s.Start
	}
	if it == nil {
		return projectScope{}
	}
	return projectScope{normalized(s.League), normalized(it.Class), base(it), it.ItemLevel}
}

func (s Store) List() ([]CraftSession, error) {
	var sessions []CraftSession
	err := s.access(false, func(state *diskState) error {
		sessions = state.Sessions
		return nil
	})
	// Saves append. Keep the latest one first on coarse system clocks
	// where multiple writes can share the same timestamp.
	slices.Reverse(sessions)
	slices.SortStableFunc(sessions, func(a, b CraftSession) int {
		if (a.Status == Active) != (b.Status == Active) {
			if a.Status == Active {
				return -1
			}
			return 1
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return sessions, err
}

func (s Store) Save(session *CraftSession) error {
	if session == nil {
		return errors.New("missing craft session")
	}
	next := *session
	if next.Start == nil {
		next.Start = next.Current
	}
	if next.Current == nil {
		next.Current = next.Start
	}
	if next.Status == "" {
		next.Status = Active
	}
	if err := next.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(next.Name) == "" {
		next.Name = next.Start.DisplayName()
	}
	next.Start, next.Current = snapshot(next.Start), snapshot(next.Current)
	next.History = slices.Clone(next.History)
	for i := range next.History {
		next.History[i].Before = snapshot(next.History[i].Before)
	}
	err := s.access(true, func(state *diskState) error {
		now := time.Now().UTC()
		if next.ID == "" {
			if next.Revision != 0 {
				return ErrStale
			}
			var id [16]byte
			if _, err := rand.Read(id[:]); err != nil {
				return err
			}
			next.ID = hex.EncodeToString(id[:])
			next.CreatedAt = now
		} else {
			idx := slices.IndexFunc(state.Sessions, func(x CraftSession) bool { return x.ID == next.ID })
			if idx < 0 || state.Sessions[idx].Revision != next.Revision {
				return ErrStale
			}
			prev := state.Sessions[idx]
			if !prev.Compatible(next.Current, next.League) {
				return errors.New("the checked item does not match this craft")
			}
			next.CreatedAt, next.Start = prev.CreatedAt, prev.Start
			state.Sessions = slices.Delete(state.Sessions, idx, idx+1)
		}
		if next.Status == Active {
			for i := range state.Sessions {
				other := &state.Sessions[i]
				if other.Status == Active && other.scope() == next.scope() {
					other.Status, other.UpdatedAt = Paused, now
					other.Revision++
				}
			}
		}
		next.Revision++
		next.UpdatedAt = now
		state.Sessions = append(state.Sessions, next)
		return nil
	})
	if err == nil {
		*session = next
	}
	return err
}

func (s Store) Delete(id string) error {
	return s.DeleteRevision(id, 0)
}

// DeleteRevision rejects a stale confirmation when the project changed.
func (s Store) DeleteRevision(id string, expected uint64) error {
	return s.access(true, func(state *diskState) error {
		i := slices.IndexFunc(state.Sessions, func(x CraftSession) bool { return x.ID == id })
		if i < 0 {
			return os.ErrNotExist
		}
		if expected != 0 && state.Sessions[i].Revision != expected {
			return ErrStale
		}
		state.Sessions = slices.Delete(state.Sessions, i, i+1)
		return nil
	})
}

func (s CraftSession) validate() error {
	if err := s.validateAdvice(); err != nil {
		return err
	}
	if s.Status != Active && s.Status != Paused && s.Status != Finished {
		return errors.New("invalid craft session status")
	}
	if s.Start == nil || s.Current == nil || !(CraftSession{Current: s.Start, League: s.League}).Compatible(s.Current, s.League) {
		return errors.New("craft session requires a matching starting and current item")
	}
	if !money(s.InitialEstimate) || !money(s.Budget) || !money(s.NextCost) {
		return errors.New("invalid craft budget or next cost")
	}
	for _, entry := range s.History {
		if !money(entry.Cost) || entry.Finish != nil && (!money(*entry.Finish) || *entry.Finish > 1) {
			return errors.New("invalid craft history cost")
		}
	}
	return nil
}

// Lock a stable file rather than the JSON inode replaced on each commit.
// Pausing the old active session and saving the new one share one rename.
func (s Store) access(write bool, fn func(*diskState) error) error {
	if s.Dir == "" {
		return errors.New("no craft session directory configured")
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, filename)
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := filelock.Exclusive(lock); err != nil {
		return err
	}
	defer filelock.Unlock(lock)
	state := diskState{Version: formatVersion, Sessions: []CraftSession{}}
	data, err := os.ReadFile(path)
	if err == nil {
		state = diskState{}
		if err := json.Unmarshal(data, &state); err != nil {
			return fmt.Errorf("cannot read craft sessions: %w", err)
		}
		if state.Version != formatVersion || state.Sessions == nil {
			return errors.New("unsupported or incomplete craft session file")
		}
		seen := map[string]bool{}
		active := map[projectScope]bool{}
		for _, x := range state.Sessions {
			if x.ID == "" || seen[x.ID] || x.Revision == 0 || active[x.scope()] && x.Status == Active {
				return errors.New("invalid craft session list")
			}
			seen[x.ID] = true
			if x.Status == Active {
				active[x.scope()] = true
			}
			if err := x.validate(); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := fn(&state); err != nil || !write {
		return err
	}
	data, err = json.Marshal(state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.Dir, ".craft-sessions-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
