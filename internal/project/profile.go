package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"pricerth/internal/character"
)

func (s Store) profileFile(league string) string {
	return filepath.Join(s.Dir, fmt.Sprintf("character-%x.json", sha256.Sum256([]byte(league))))
}
func (s Store) LoadProfile(league string) (character.Profile, error) {
	empty := character.Empty()
	if s.Dir == "" {
		return empty, nil
	}
	data, err := os.ReadFile(s.profileFile(league))
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	var p character.Profile
	if err != nil || json.Unmarshal(data, &p) != nil || p.Validate() != nil {
		return empty, errors.New("unable to read the saved character profile")
	}
	return p, nil
}
func (s Store) SaveProfile(league string, p character.Profile) error {
	if s.Dir == "" {
		return errors.New("profile storage unavailable")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	return withDataLock(filepath.Join(s.Dir, "profiles"), func() error { return saveLocal(s.profileFile(league), p) })
}
func saveLocal(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".profile-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
