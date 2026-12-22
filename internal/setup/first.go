// SPDX-License-Identifier: MIT

package setup

// First is one of the things that make CashFlux useful. Home and Help count them, and Setup names
// those that are still open. This is the one place that says what they are and when one is done.
type First string

// The first steps. Each is done with one record, whoever it belongs to and whatever kind it is, and
// opens again when the last one is deleted.
const (
	FirstAccount     First = "account"
	FirstTransaction First = "transaction"
	FirstBudget      First = "budget"
	FirstGoal        First = "goal"
)

// FirstState is a first step and whether it is done.
type FirstState struct {
	ID   First
	Done bool
}

// FirstSteps returns all of them in their order, for a household with that many records.
func FirstSteps(accounts, transactions, budgets, goals int) []FirstState {
	return []FirstState{
		{FirstAccount, accounts > 0},
		{FirstTransaction, transactions > 0},
		{FirstBudget, budgets > 0},
		{FirstGoal, goals > 0},
	}
}
