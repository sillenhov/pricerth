package htc

import (
	"fmt"
	"time"

	"github.com/dop251/goja"
)

// evalForTest evaluates a JavaScript expression in the engine's runtime and returns it as a string.
func (e *Engine) evalForTest(expr string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, err := e.vm.RunString("String(" + expr + ")")
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

// runForTest runs JavaScript statements in the engine's runtime: how a test injects a fault into the
// glue, by replacing one of its global functions.
func (e *Engine) runForTest(src string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.vm.RunString(src)
	return err
}

// setForTest defines a global in the engine's runtime from a Go value (a Go function, for one).
func (e *Engine) setForTest(name string, v any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.vm.Set(name, v)
}

// callForTest defines a function from src and calls it under budget, as a glue call would be.
func (e *Engine) callForTest(budget time.Duration, src string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, err := e.vm.RunString(src)
	if err != nil {
		return "", err
	}
	fn, ok := goja.AssertFunction(v)
	if !ok {
		return "", fmt.Errorf("%s is not a function", src)
	}
	return e.callLocked(budget, "test", fn)
}

// setBudgetsForTest sets the three budgets apart, which SetBudget scales together.
func (e *Engine) setBudgetsForTest(batch, step, total time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.b = budgets{batch: batch, step: step, total: total}
}

// interruptedForTest calls a glue function under a budget of its own, bypassing the Engine's.
func (e *Engine) interruptedForTest(budget time.Duration, name string, args ...string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.callLocked(budget, name, e.fns[name], args...)
}
