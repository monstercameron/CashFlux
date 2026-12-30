// SPDX-License-Identifier: MIT

package budgeting

// Problem is one budget flagged as needing attention: its evaluated Status plus
// whether a PACE projection (rather than the state itself) is what flagged it —
// i.e. the budget is trending over though it hasn't yet crossed the limit.
type Problem struct {
	Status   Status
	PaceRisk bool
}
