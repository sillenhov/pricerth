package main

import (
	"context"
	"testing"

	"pricerth/internal/ui"
)

func TestResidentRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &residentCheck{ctx: ctx, cancel: cancel, ready: make(chan ui.Check, 1)}
	l := &listener{request: r}
	l.abortCheck()
	l.abortCheck()
	if ctx.Err() == nil || l.request != nil {
		t.Fatal("abandoned check still pending")
	}
	r.ready <- ui.Check{}
	ctx2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()
	l.request = &residentCheck{ctx: ctx2, cancel: cancel2, ready: make(chan ui.Check, 1)}
	l.pollCheck()
	if l.request == nil || ctx2.Err() != nil {
		t.Fatal("late result replaced a new check")
	}
	l.stopPolling()
	l.abortCheck()
	if l.request != nil || ctx2.Err() != nil {
		t.Fatal("cancelled a request already handed to a window")
	}
}
