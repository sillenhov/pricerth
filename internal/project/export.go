package project

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Each export gets a new file to avoid overwriting a previous report.
func (s Store) export(name string, b []byte) (string, error) {
	if s.Dir == "" {
		return "", fmt.Errorf("no project directory")
	}
	dir := filepath.Join(s.Dir, "exports")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, name)
	if err != nil {
		return "", err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (s Store) WritePreset(p Preset) (string, error) {
	raw, err := ExportPreset(p)
	if err != nil {
		return "", err
	}
	return s.export("preset-*.txt", []byte(raw+"\n"))
}

// Project names and action descriptions can contain accidental pastes.
func reportLabel(text string) string {
	if !libraryLabel(text) {
		return "[omitted]"
	}
	return text
}

func (s Store) ExportHistory(league string) (string, error) {
	type step struct {
		Action, Change string
		Cost           float64
		Known          bool
		At             time.Time
	}
	type summary struct {
		Name, Status  string
		Budget, Spent float64
		Known         bool
		Steps         []step
	}
	report := struct {
		Version  int
		League   string
		Projects []summary
		Sales    []Sale
	}{Version: 1, League: league}
	list, err := s.List()
	if err != nil {
		return "", err
	}
	for _, session := range list {
		if session.League != league {
			continue
		}
		x := summary{Name: reportLabel(session.Name), Status: session.Status, Budget: session.Budget}
		x.Spent, x.Known = session.Spent()
		for _, e := range session.History {
			change := e.Change
			if privateLabel.MatchString(change) {
				change = "[omitted]"
			}
			x.Steps = append(x.Steps, step{reportLabel(e.Action), change, e.Cost, e.Known, e.At})
		}
		report.Projects = append(report.Projects, x)
	}
	lib, err := s.LoadLibrary()
	if err != nil {
		return "", err
	}
	for _, sale := range lib.Sales {
		if sale.League == league {
			report.Sales = append(report.Sales, sale)
		}
	}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	return s.export("history-*.json", b)
}
