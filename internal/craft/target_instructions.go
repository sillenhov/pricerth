package craft

import (
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"
)

type routeLine struct {
	supply                      Supply
	action                      string
	cost, finish, success, loss float64
	paths                       []routeLink
}
type routeLink struct {
	on          string
	line        int
	probability float64
}

func (g *craftGraph) rollLabel(mask uint) string {
	var names []string
	for mask != 0 {
		i := bits.TrailingZeros(mask)
		if g.s.rules != nil && 1<<i == g.s.rules.either {
			names = append(names, g.s.rules.label)
			mask &= mask - 1
			continue
		}
		goal := g.s.goals[i]
		m := g.p.mods[goal.ID]
		text := strings.ReplaceAll(m.Label(), " · ", " + ")
		if goal.Tier == 1 {
			text = "T1 " + text
		} else if goal.Tier > 1 {
			text = fmt.Sprintf("T%d+ %s", goal.Tier, text)
		}
		names = append(names, text)
		mask &= mask - 1
	}
	return strings.Join(names, " or ")
}

// Two possible first hits often share the same next action. Describe a
// remaining goal relative to the preceding roll in that case, so both
// branches can share a single instruction.
func (g *craftGraph) needLabel(mask, need uint) string {
	if g.s.rules != nil && g.s.rules.either != 0 {
		return g.rollLabel(mask)
	}
	if mask == need && bits.OnesCount(g.s.want) > 1 {
		var side string
		t := -1
		same := true
		for left := g.s.want; left != 0; left &= left - 1 {
			goal := g.s.goals[bits.TrailingZeros(left)]
			m := g.p.mods[goal.ID]
			if side != "" && side != m.Side || t >= 0 && t != goal.Tier {
				same = false
				break
			}
			side, t = m.Side, goal.Tier
		}
		if same {
			if t == 1 {
				side = "T1 " + side
			} else if t > 1 {
				side = fmt.Sprintf("T%d+ %s", t, side)
			}
			if bits.OnesCount(need) == 1 {
				return "the remaining " + side + " target"
			}
			if mask == g.s.want && bits.OnesCount(mask) == 2 {
				if t > 0 {
					return "either new " + side + " target"
				}
				return "either new target"
			}
		}
		if bits.OnesCount(mask) > 1 {
			return "any missing target at its chosen tier"
		}
	}
	return g.rollLabel(mask)
}

// List exceptions only when the complete complement is shorter. This
// includes rolls with no continuation, so "any" never includes a miss.
func setupLabel(side string, accepted, all []string) string {
	name := "an unselected " + side
	if len(accepted) == len(all) {
		return "any unselected " + side
	}
	list := strings.Join(accepted, " or ")
	var other []string
	for _, s := range all {
		if !slices.Contains(accepted, s) {
			other = append(other, s)
		}
	}
	if len(other) > 0 {
		except := name + " except " + strings.Join(other, " or ")
		if len(except) < len(list) {
			return except
		}
	}
	return list
}

// Merge equivalent continuations before numbering them. Edges point to
// larger numbers. A branch is a choice tied to an observed roll, never an
// instruction to pay for every numbered row.
func (g *craftGraph) instructions(root *craftPolicy) TargetRoute {
	var lines []routeLine
	seen := map[*craftPolicy]int{}
	var emit func(*craftPolicy) int
	emit = func(p *craftPolicy) int {
		if i, ok := seen[p]; ok {
			return i
		}
		l := routeLine{supply: p.move.supply, action: p.move.instruction, cost: p.move.cost, finish: p.move.hit, success: p.chance, loss: p.move.loss}
		type branch struct {
			next        int
			removed     string
			added       uint
			side        string
			names       []string
			probability float64
		}
		var groups []branch
		for _, b := range p.branches {
			next := emit(b.policy)
			idx := slices.IndexFunc(groups, func(x branch) bool { return next == x.next && x.removed == b.arm.removed && x.side == b.arm.setupSide })
			if idx < 0 {
				idx = len(groups)
				groups = append(groups, branch{next: next, removed: b.arm.removed, side: b.arm.setupSide})
			}
			groups[idx].probability += b.arm.p
			groups[idx].added |= b.arm.added
			if b.arm.setupSide != "" {
				groups[idx].names = append(groups[idx].names, b.arm.setupName)
			}
		}
		for _, b := range groups {
			var tests []string
			if b.side != "" {
				trigger := setupLabel(b.side, b.names, p.move.setup[b.side])
				tests = append(tests, "roll "+trigger)
			}
			if b.added != 0 {
				tests = append(tests, "roll "+g.needLabel(b.added, p.move.need))
			}
			if b.removed != "" {
				tests = append(tests, "lose "+b.removed)
			}
			l.paths = append(l.paths, routeLink{strings.Join(tests, " and "), b.next, b.probability})
		}
		if p.move.hit > 0 && len(l.paths) > 0 {
			// A continuation is optional when this roll can already finish.
			// In particular an annulment can remove the unwanted affix now.
			if g.s.rules == nil && p.move.need == 0 && p.move.remove != 0 {
				id := g.s.goals[bits.TrailingZeros(p.move.remove)].ID
				l.action += "\nStop if " + g.p.mods[id].Label() + " is gone."
			} else {
				l.action += "\nStop if all goals match."
			}
		}
		if len(l.paths) == 0 {
			if p.move.need != 0 && !strings.Contains(l.action, "\nAdds ") {
				l.action += "\nAim for " + g.needLabel(p.move.need, p.move.need) + "."
			}
			if p.move.remove != 0 {
				id := g.s.goals[bits.TrailingZeros(p.move.remove)].ID
				l.action += "\nFinish without " + g.p.mods[id].CurrentText + "."
			}
		}
		i := slices.IndexFunc(lines, func(a routeLine) bool {
			return l.action == a.action && l.cost == a.cost && l.finish == a.finish && l.success == a.success && l.loss == a.loss && slices.Equal(l.paths, a.paths)
		})
		if i < 0 {
			i = len(lines)
			lines = append(lines, l)
		}
		seen[p] = i
		return i
	}
	emit(root)
	r := TargetRoute{MeanActions: root.actions, Depth: root.depth, Chance: root.chance, Known: root.known}
	if root.known {
		r.Cost = root.cost
		r.MaxCost = root.maxCost
	}
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		s := l.action
		forecast := StepForecast{Finish: l.finish, Success: l.success, Loss: l.loss}
		var choices []TargetChoice
		for _, path := range l.paths {
			idx := len(lines) - path.line
			when := ""
			if path.on != "" {
				when = "If you " + path.on
			}
			forecast.Branches = append(forecast.Branches, RollBranch{when, path.probability, idx})
			choices = append(choices, TargetChoice{When: path.on, Next: idx})
			n := strconv.Itoa(idx)
			if path.on == "" {
				s += "\nGo to step " + n + "."
			} else {
				s += "\nIf you " + path.on + " → " + n
			}
		}
		r.Forecast = append(r.Forecast, forecast)
		r.Supplies = append(r.Supplies, l.supply)
		r.Steps = append(r.Steps, s)
		r.Choices = append(r.Choices, choices)
		if r.Known {
			r.StepCosts = append(r.StepCosts, l.cost)
		}
	}
	r.risks(root.loss, root.assumed)
	return r
}
