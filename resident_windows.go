package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/windows"

	"pricerth/internal/clipboard"
	"pricerth/internal/ui"
)

// The listener owns the context until it hands the result to one window.
// Each request has a private delivery channel, so a superseded worker can
// never publish into a later request's popup.
type residentCheck struct {
	ctx            context.Context
	cancel         context.CancelFunc
	game           windows.HWND
	trigger, timer uintptr
	releaseBy      time.Time
	ready          chan ui.Check
}

func (l *listener) beginCheck() {
	game := l.windows.Game()
	if game == 0 {
		return
	}
	l.abortCheck()
	if l.windows.CheckRuneGem(l.runCheck) {
		return
	}
	// A thread timer works even when the notification area is unavailable.
	timer, _, err := winUser.NewProc("SetTimer").Call(0, 0, 15, 0)
	if timer == 0 {
		fmt.Fprintln(os.Stderr, "Could not start check:", err)
		return
	}
	ctx, cancel := context.WithCancel(l.ctx)
	l.request = &residentCheck{ctx: ctx, cancel: cancel, game: game, trigger: l.key.vk, timer: timer, releaseBy: time.Now().Add(1500 * time.Millisecond)}
}

func (l *listener) stopPolling() {
	if l.request.timer != 0 {
		winUser.NewProc("KillTimer").Call(0, l.request.timer)
	}
	l.request = nil
}

func (l *listener) abortCheck() {
	if l.request != nil {
		l.request.cancel()
		l.stopPolling()
	}
}

func (l *listener) pollCheck() {
	r := l.request
	if r.ready == nil {
		if clipboard.ShortcutDown(r.trigger) {
			if time.Now().After(r.releaseBy) {
				fmt.Fprintln(os.Stderr, "Release the shortcut keys.")
				l.abortCheck()
			}
			return
		}
		if !l.windows.PrepareHover(r.game) {
			l.abortCheck()
			return
		}
		r.ready = make(chan ui.Check, 1)
		l.work.Add(1)
		go func() {
			defer l.work.Done()
			text, err := clipboard.Hover(r.ctx, r.game, r.trigger)
			if err != nil {
				r.ready <- ui.Check{Err: err}
				return
			}
			l.runCheck(r.ctx, text, func(c ui.Check) { r.ready <- c })
		}()
		return
	}
	select {
	case c := <-r.ready:
		l.stopPolling()
		if c.Err == context.Canceled {
			r.cancel()
			return
		}
		if err := l.windows.ShowCheck(r.ctx, r.cancel, r.game, c); err != nil && err != context.Canceled {
			fmt.Fprintln(os.Stderr, err)
		}
	default:
	}
}
