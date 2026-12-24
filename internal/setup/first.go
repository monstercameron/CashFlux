// SPDX-License-Identifier: MIT

package setup

import "github.com/monstercameron/CashFlux/internal/domain"

// First is one of the things that make CashFlux useful. Home and Help count them, and Setup names
// those that are still open. This is the one place that says what they are and when one is done.
type First string

// The first steps. Each is done with one record, whoever it belongs to and whatever kind it is, and
// opens again when the last one is deleted. An account has to be in use: with nothing but archived
// ones Home has no money to tell about.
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

// InUse counts the accounts that are not archived. Whatever asks if the household has an account to
// work with asks this.
func InUse(accounts []domain.Account) int {
	count := 0
	for _, a := range accounts {
		if !a.Archived {
			count++
		}
	}
	return count
}

// AllArchived reports that there are accounts and none of them is in use. Bringing one back helps
// then as much as adding one.
func AllArchived(accounts []domain.Account) bool {
	return len(accounts) > 0 && InUse(accounts) == 0
}

// FirstSteps returns all of them in their order, for a household with these accounts and that many
// other records.
func FirstSteps(accounts []domain.Account, transactions, budgets, goals int) []FirstState {
	return []FirstState{
		{FirstAccount, InUse(accounts) > 0},
		{FirstTransaction, transactions > 0},
		{FirstBudget, budgets > 0},
		{FirstGoal, goals > 0},
	}
}
