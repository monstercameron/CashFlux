// SPDX-License-Identifier: MIT

package appstate

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Upkeep is the work on recurring items and loans that the kernel does. The parts of the App
// that still save transactions themselves ask for it here.
type Upkeep interface {
	// Match links new payments to the due date of the bill they pay.
	Match(ctx context.Context) error
	// PostDue books everything that is due and returns the names of what could not be booked.
	PostDue(ctx context.Context) (failed []string, err error)
	// Settle brings the interest that is booked with the payments of loans up to date. payments are the
	// ids of new ones.
	Settle(ctx context.Context, payments []string) error
}

// NewUpkeep returns the Upkeep of an App. internal/kernel/apphost sets it, because this package
// cannot import the kernel. Without it, no upkeep is done.
var NewUpkeep func(*App) (Upkeep, error)

func (a *App) recurringUpkeep() (Upkeep, error) {
	if a.upkeep == nil && NewUpkeep != nil {
		work, err := NewUpkeep(a)
		if err != nil {
			return nil, err
		}
		a.upkeep = work
	}
	return a.upkeep, nil
}

// matchBills looks for the bills that new transactions pay.
func (a *App) matchBills() {
	work, err := a.recurringUpkeep()
	if err == nil && work != nil {
		err = work.Match(context.Background())
	}
	a.logErr("match bills", err)
}

// settleLoans keeps the estimated interest of loan payments in step with what was saved here: it goes
// with its payment, and makes way for the interest that a lender's statement brings.
func (a *App) settleLoans(payments ...string) {
	booked := func(t domain.Transaction) bool {
		return strings.HasPrefix(t.ID, repay.InterestPrefix) || strings.HasPrefix(t.ID, repay.IncludedPrefix)
	}
	if a.settling || len(payments) == 0 && !slices.ContainsFunc(a.Transactions(), booked) {
		return
	}
	a.settling = true
	defer func() { a.settling = false }()
	work, err := a.recurringUpkeep()
	if err == nil && work != nil {
		err = work.Settle(context.Background(), payments)
	}
	a.logErr("settle loans", err)
}

// postDueBills books what is due, for a workflow.
func (a *App) postDueBills() {
	work, err := a.recurringUpkeep()
	if err != nil || work == nil {
		a.logErr("workflowPostRecurring", err)
		return
	}
	failed, err := work.PostDue(context.Background())
	a.logErr("workflowPostRecurring", err)
	if a.Notifier != nil {
		for _, name := range failed {
			a.Notifier("Could not post " + name)
		}
	}
}

// findRecurring returns one recurring item.
func (a *App) findRecurring(id string) (domain.Recurring, bool) {
	for _, r := range a.Recurring() {
		if r.ID == id {
			return r, true
		}
	}
	return domain.Recurring{}, false
}
