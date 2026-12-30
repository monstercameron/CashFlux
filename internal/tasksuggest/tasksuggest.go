// SPDX-License-Identifier: MIT

// Package tasksuggest scans the household's data for unresolved conditions
// worth a to-do — stale account balances, a pile of unreviewed transactions,
// overspent budgets — and proposes tasks for them. Deterministic suggestions,
// never silent creation: the UI shows each proposal with Add/Dismiss, and the
// added task carries a TaskResolve condition where the engine variable surface
// can express "this condition cleared" (so taskresolve auto-completes it).
//
// Pure Go, no platform dependencies; unit-tested on native Go.
package tasksuggest

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

// Kind names a suggestion's condition family.
type Kind string

const (
	KindStaleAccount    Kind = "stale-account"
	KindUnreviewed      Kind = "unreviewed"
	KindOverspentBudget Kind = "overspent-budget"
)

// UnreviewedThreshold is how many unreviewed transactions it takes before the
// review-backlog suggestion appears — a couple of pending rows is normal life,
// a pile is a chore worth scheduling.
const UnreviewedThreshold = 5

// maxPerKind caps how many same-kind suggestions surface at once so a neglected
// dataset proposes a short list, not a wall.
const maxPerKind = 3

// ReviewInboxRelatedID is the sentinel RelatedID the aggregate review-backlog
// task carries (there is no single entity — the "entity" is the Review inbox
// itself). tasklink resolves RelatedReviewQueue + this ID to the inbox.
const ReviewInboxRelatedID = "review-inbox"

// Suggestion is one proposed task. Key is the stable dismissal identity (same
// condition → same key, so a dismissal holds until the condition changes
// entity). Name/Count parameterize the localized title at the UI layer.
type Suggestion struct {
	Key         string
	Kind        Kind
	Name        string // account / budget name ("" for aggregate kinds)
	Count       int    // e.g. unreviewed transactions
	RelatedType domain.RelatedType
	RelatedID   string
	// Resolve, when non-nil, auto-completes the created task once the condition
	// clears (taskresolve). Nil = manual close (no engine var can express it).
	Resolve *domain.TaskResolve
	// DueDays is the proposed due date, days from now.
	DueDays int
}

// Scan produces the current suggestions in a stable order (stale accounts,
// review backlog, overspent budgets). in is the same input the Budgets page
// evaluates its cards with, so both call the same budgets overspent.
func Scan(accounts []domain.Account, budgets []domain.Budget, windows freshness.Windows, in budgeting.ViewInput) []Suggestion {
	var txns budgeting.NettedLedger
	if in.Ledger != nil {
		txns = *in.Ledger
	} else {
		txns = budgeting.NewNettedLedger(in.Transactions)
	}
	now := in.Period.Now

	var out []Suggestion

	// Stale balances: one suggestion per stale account (capped). No engine var
	// expresses "this account was updated", so these close manually — or vanish
	// from the strip the moment the balance is confirmed.
	for i, a := range freshness.StaleAccounts(accounts, windows, now) {
		if i >= maxPerKind {
			break
		}
		out = append(out, Suggestion{
			Key: "stale:" + a.ID, Kind: KindStaleAccount, Name: a.Name,
			RelatedType: domain.RelatedAccount, RelatedID: a.ID, DueDays: 3,
		})
	}

	// Review backlog: a single aggregate suggestion once the pile clears the
	// threshold. UX-10: this counts the SAME population as the transactions
	// page's Review inbox (reviewqueue.Count — uncategorized or #needs-review,
	// non-transfer), not the ledger-wide !Reviewed tally — two different numbers
	// under one "review" verb read as a contradiction. The suggestion links to
	// the inbox (RelatedReviewQueue) and resolves itself when the queue empties.
	if queued := reviewqueue.Count(txns); queued >= UnreviewedThreshold {
		out = append(out, Suggestion{
			Key: "unreviewed", Kind: KindUnreviewed, Count: queued,
			RelatedType: domain.RelatedReviewQueue, RelatedID: ReviewInboxRelatedID,
			Resolve: &domain.TaskResolve{Condition: "txns_review_queue == 0"},
			DueDays: 7,
		})
	}

	// Overspent budgets: one per budget (capped), the largest amounts first, resolving via the budget's own
	// engine variable (budget_<slug>_over) the moment it stops being overspent.
	type overspent struct {
		Suggestion
		left money.Money
	}
	var over []overspent
	for _, base := range engineenv.BudgetVarBases(budgeting.OneByOne(budgets, in.HouseholdMethod)) {
		b := base.Budget
		if b.IsSaving() || b.Limit.Amount <= 0 {
			continue // passing a savings target is good news
		}
		view := budgeting.EvaluateViewBudget(b, in)
		status := view.Status.Stands()
		if !view.Valid || status.State != budgeting.StateOver {
			continue
		}
		suggestion := Suggestion{
			Key: "overspent:" + b.ID, Kind: KindOverspentBudget, Name: b.Name,
			RelatedType: domain.RelatedBudget, RelatedID: b.ID,
			DueDays: 5,
		}
		// The engine variable compares spending with the standing limit, without
		// money carried over or added this period. When the budget is only over
		// because of those, the variable already reads "not over" and the task
		// would close at once, so it is left to be closed by hand.
		if spent := status.Spent; spent.Currency == b.Limit.Currency && spent.Amount > b.Limit.Amount {
			suggestion.Resolve = &domain.TaskResolve{Condition: fmt.Sprintf("%sover <= 0", base.Prefix)}
		}
		over = append(over, overspent{suggestion, status.Remaining})
	}
	slices.SortStableFunc(over, func(a, b overspent) int { return in.Rates.LargerFirst(a.left, b.left) })
	for _, o := range over[:min(len(over), maxPerKind)] {
		out = append(out, o.Suggestion)
	}

	return out
}
