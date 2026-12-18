//go:build !windows

package ui

import (
	"context"
	"slices"
	"time"

	"github.com/diamondburned/gotk4/pkg/glib/v2"
)

func (o *overlay) startTargets() {
	s := &o.vm.target
	if s.loading || s.backend != nil || o.opts.Targets == nil || o.vm.res == nil {
		return
	}
	s.loading = true
	s.problem = ""
	ctx, load, res := o.ctx, o.opts.Targets, o.vm.res
	go func() {
		p, err := loadTargets(ctx, load, res)
		glib.IdleAdd(func() {
			if o.closed.Load() {
				return
			}
			s.loading = false
			if err != nil {
				s.problem = err.Error()
			} else if p != nil {
				s.backend = p
				s.mods = p.Mods()
				o.vm.restoreSession()
				o.vm.enterBench()
				if o.opts.StartTargets {
					s.preview(o.opts.DemoGoals)
					s.query = o.opts.DemoQuery
					if v := o.targetView; v != nil {
						v.search.SetText(s.query)
						v.search.SetPosition(-1)
					}
				}
			} else {
				s.problem = "No modifier pool available."
			}
			if s.selectedCount() > 0 {
				o.solveGoals()
			} else {
				o.refreshTargets(true)
				o.targetsPNG()
			}
		})
	}()
}

func (o *overlay) solveGoals() {
	o.vm.saveDraft()
	s := &o.vm.target
	if o.targetCancel != nil {
		o.targetCancel()
		o.targetCancel = nil
	}
	if v := o.targetView; v != nil {
		v.showMarks = false
	}
	id, goals := s.begin()
	if !o.vm.canSpend() {
		s.solving = false
		o.refreshTargets(true)
		return
	}
	keep, remove := slices.Clone(s.keep), slices.Clone(s.remove)
	o.refreshTargets(true)
	if !s.solving {
		o.targetsPNG()
		return
	}
	ctx, cancel := context.WithCancel(o.ctx)
	o.targetCancel = cancel
	planner := o.vm.sessionPlanner()
	// Let rapid selection and tier changes settle before asking the engine.
	glib.TimeoutAdd(110, func() bool {
		if ctx.Err() != nil {
			return false
		}
		go func() {
			result, err := solveTargets(ctx, planner, goals, keep, remove)
			glib.IdleAdd(func() {
				if o.closed.Load() || ctx.Err() != nil || !o.vm.finishPlan(id, planner, result, err) {
					return
				}
				o.refreshTargets(false)
				o.targetsPNG()
			})
		}()
		return false
	})
}

func (o *overlay) targetsPNG() {
	if o.opts.StartTargets && o.opts.DemoPNG != "" && o.opts.DemoPNGAt <= 0 {
		o.schedulePNG(300 * time.Millisecond)
	}
}
