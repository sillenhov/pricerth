package craft

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
)

// SearchWork contains only hashed graph identity and run lengths of selected
// move indices. Rebuild the graph and re-evaluate those moves at current costs
// before using saved decisions. Never trust a saved probability or budget.
type SearchWork struct {
	Graph  [32]byte
	Layers [][]byte
}
type SearchJournal struct {
	OnLayer func(int)
	Saved   SearchWork
	Save    func(SearchWork) error
}

func (p *TargetPlanner) ContinueTrials(ctx context.Context, g GoalSet, budget float64, steps int, journal *SearchJournal) (RetryPlan, error) {
	plan, err := p.explore(ctx, g, budget, steps, retryMode{trace: true, journal: journal})
	if err == nil {
		plan.Alternatives, err = p.offerStrategies(ctx, g, plan.Budget, plan.Steps)
	}
	return plan, err
}

func (r *retrySearch) fingerprint() [32]byte {
	h := sha256.New()
	fmt.Fprintf(h, "recovery-v1/%d/%d/%x/%d;", r.steps, r.cells, math.Float64bits(r.budget), len(r.states))
	for _, node := range r.states {
		fmt.Fprintf(h, "%t/%d;", node.done, len(node.moves))
		for _, m := range node.moves {
			fmt.Fprintf(h, "%q/%x/%x/%d/%t;", m.name, math.Float64bits(m.cost), math.Float64bits(m.hit), m.units, m.bench)
			for _, e := range m.edges {
				fmt.Fprintf(h, "%d/%x;", e.id, math.Float64bits(e.p))
			}
		}
	}
	var k [32]byte
	copy(k[:], h.Sum(nil))
	return k
}

func (r *retrySearch) pack(trace retryTrace, key [32]byte) SearchWork {
	w := SearchWork{Graph: key}
	size := 0
	for _, layer := range trace {
		var data []byte
		for i, node := range r.states {
			if !node.done {
				continue
			}
			var prev *retryMove
			n := 0
			flush := func() {
				idx := 0
				if prev != nil {
					for j := range node.moves {
						if prev == &node.moves[j] {
							idx = j + 1
							break
						}
					}
				}
				data = binary.AppendUvarint(data, uint64(n))
				data = binary.AppendUvarint(data, uint64(idx))
			}
			for b := 0; b <= r.cells; b++ {
				var m *retryMove
				if layer[i] != nil {
					m = layer[i][b]
				}
				if n > 0 && prev != m {
					flush()
					n = 0
				}
				prev = m
				n++
			}
			flush()
		}
		size += len(data)
		if size > 8<<20 {
			break
		}
		w.Layers = append(w.Layers, data)
	}
	return w
}

// Replay has linear cost in the saved policy size, regardless of how many
// alternative actions competed at each state.
func (r *retrySearch) unpack(w SearchWork, key [32]byte, prev, next []retryValue, out *RetryPlan) retryTrace {
	if w.Graph != key || len(w.Layers) >= r.steps {
		return nil
	}
	var trace retryTrace
	for _, data := range w.Layers {
		clear(next)
		width := r.cells + 1
		for i, node := range r.states {
			if !node.done {
				continue
			}
			for b := 0; b < width; {
				n, k := binary.Uvarint(data)
				if k <= 0 || n == 0 || n > uint64(width-b) {
					return trace
				}
				data = data[k:]
				j, k := binary.Uvarint(data)
				if k <= 0 || j > uint64(len(node.moves)) {
					return trace
				}
				data = data[k:]
				if j > 0 {
					m := &node.moves[j-1]
					if m.bench || m.units > b {
						return trace
					}
					for t := b; t < b+int(n); t++ {
						v := r.scoreMove(m, t, prev)
						if v.chance <= 0 || r.budget > 0 && v.max > r.budget+eps {
							return trace
						}
						next[i*width+t] = v
					}
				}
				b += int(n)
			}
		}
		if len(data) > 0 {
			return trace
		}
		trace.remember(r, next)
		copy(prev, next)
		out.recordDepth(len(trace), prev[r.cells])
	}
	return trace
}
func (r *retrySearch) scoreMove(m *retryMove, b int, prev []retryValue) retryValue {
	v := retryValue{move: m, chance: m.hit, mean: m.cost, max: m.cost}
	for _, edge := range m.edges {
		c := prev[edge.id*(r.cells+1)+b-m.units]
		v.chance += edge.p * c.chance
		v.mean += edge.p * c.mean
		v.max = max(v.max, m.cost+c.max)
	}
	v.chance = min(v.chance, 1)
	return v
}
func (o *RetryPlan) recordDepth(turn int, v retryValue) {
	if v.move != nil && (turn == 1 || turn == 3 || turn == 6 || turn == 12 || turn == 24 || turn == 48 || turn == o.Steps) {
		o.Progress = append(o.Progress, RecoveryPoint{turn, v.move.name, v.chance, v.mean, v.max})
	}
}
