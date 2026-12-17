package ui

import (
	"path/filepath"
	"pricerth/config"
	"pricerth/internal/project"
	"sync"
	"time"
)

var rotations sync.Map

func startRotation(dir string, keep int) {
	if dir == "" {
		return
	}
	if _, busy := rotations.LoadOrStore(dir, "Saving…"); busy {
		return
	}
	go func() {
		e := (project.Store{Dir: dir}).RotateBackup(config.CacheDir(), keep, time.Now())
		if e != nil {
			rotations.Store(dir, e.Error())
			return
		}
		rotations.Delete(dir)
	}()
}
func (vm *viewModel) backupChoices() []formRow {
	p := &vm.desk.prefs
	s := vm.sessions.store
	var choices []formButton
	for _, k := range []int{0, 3, 7} {
		label := "Off"
		if k > 0 {
			label = "Keep " + count(k)
		}
		choices = append(choices, formButton{label, func() {
			p.Copies = k
			rotations.Delete(s.Dir)
			if k > 0 {
				startRotation(s.Dir, k)
			}
			vm.saveDisplay()
		}, p.Copies == k})
	}
	rows := []formRow{heading("Daily backups"), buttons(choices...), hint("Once per active day when a window opens. Reducing the limit prunes older daily copies. Turning off keeps existing files. Manual exports stay separate."), buttons(button("Refresh copies", vm.redraw))}
	if msg, ok := rotations.Load(s.Dir); ok {
		rows = append(rows, hint(msg.(string)))
	}
	for _, path := range s.DailyBackups() {
		rows = append(rows, buttons(button("Select "+filepath.Base(path), func() { v := &vm.desk.settings.tools; v.path = path; v.preview = nil; vm.redraw() })))
	}
	return rows
}
