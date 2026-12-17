package project

import (
	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"testing"
)

func TestRecoveryCheckpoint(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	it := &parser.Item{ItemLevel: 80}
	key := RecoveryKey("A", it, craft.GoalSet{}, craft.Economics{})
	if e := s.SaveCheckpoint(Checkpoint{key, 24}); e != nil {
		t.Fatal(e)
	}
	if n, e := s.NextHorizon(key); e != nil || n != 48 {
		t.Fatal(n, e)
	}
	it.ItemLevel++
	if _, e := s.NextHorizon(RecoveryKey("A", it, craft.GoalSet{}, craft.Economics{})); e == nil {
		t.Fatal("wrong item")
	}
}
