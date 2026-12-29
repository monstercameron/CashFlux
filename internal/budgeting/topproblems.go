// SPDX-License-Identifier: MIT

package budgeting

// Problem is one budget flagged as needing attention: its evaluated Status plus
// whether a PACE projection (rather than the state itself) is what flagged it —
// i.e. the budget is trending over though it hasn't yet crossed the limit.
type Problem struct {
	Status   Status
	PaceRisk bool
}

// problemSeverity ranks how much a budget needs attention: over-budget is the
// most urgent, then near the limit, then merely trending over (pace risk). A
// healthy budget scores 0 and is never surfaced. paceRisk is the raw pace flag;
// the state always wins over it (an over/near budget isn't downgraded to "pace").
func problemSeverity(s Status, paceRisk bool) int {
	switch {
	case s.State == StateOver:
		return 3
	case s.State == StateNear:
		return 2
	case paceRisk:
		return 1
	}
	return 0
}
