package htc

import (
	"errors"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func TestBudgetLateReturn(t *testing.T) {
	e := engine(t)
	e.mu.Lock()
	defer e.mu.Unlock()
	late := func(goja.Value, ...goja.Value) (goja.Value, error) {
		time.Sleep(3 * time.Millisecond)
		return e.vm.ToValue("late"), nil
	}
	if out, err := e.callLocked(time.Millisecond, "late", late); out != "" || !errors.Is(err, ErrTimeout) {
		t.Fatalf("returned %q · %v", out, err)
	}
	fast := func(goja.Value, ...goja.Value) (goja.Value, error) { return e.vm.ToValue("ok"), nil }
	if out, err := e.callLocked(time.Second, "next", fast); out != "ok" || err != nil {
		t.Fatalf("next call %q · %v", out, err)
	}
}
