// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/periodage"
)

// EvaluateViewBudget resolves carry, boosts, spending, smoothing, commitments and prior-period figures.
// The stored budget is never modified; Status.Limit carries the effective cap
// while Status.Budget retains the standing plan for editing and annual totals.
func EvaluateViewBudget(b domain.Budget, in ViewInput) ViewBudget {
	var ledger NettedLedger
	if in.Ledger != nil {
		ledger = *in.Ledger
	} else {
		ledger = NewNettedLedger(in.Transactions)
	}
	if !in.Followed.knows(ledger, in.Accounts) { // else they have their owners
		ledger = WithAccountOwners(ledger, in.Accounts)
	}
	in.Ledger, in.Transactions = &ledger, ledger
	in.Period.Now = dateutil.WallClockUTC(in.Period.Now)
	in = in.follows()
	p := in.Period
	b = b.WithBaseCurrency(in.Base)
	start, end := RangeOn(b, p.Anchor, p.WeekStart, p.PayCycleAnchor)
	calendar := periodStatus(start, end, p.Now, periodage.Of(start, end, p.Now).Early())
	v := ViewBudget{Budget: b, Start: start, End: end, PeriodStatus: calendar, Status: Status{Budget: b, Start: start, End: end, Base: b.Limit, Limit: b.Limit, PeriodStatus: calendar}, Covers: categorytree.DescendantsOfAll(in.Categories, b.TrackedCategoryIDs())}
	v.Covered = !b.CoveredAt.IsZero() && !b.CoveredAt.Before(start) && b.CoveredAt.Before(end)
	eval := v.effectiveBudget(in)
	if v.Error != nil {
		return v
	}
	if _, err := in.Rates.Convert(eval.Limit, in.Base); err != nil {
		v.fail("convert budget limit", err)
		return v
	}
	days := v.days(in)
	st := v.spend(eval, days, in)
	if v.Error != nil {
		return v
	}
	if v.commit(days, in); v.Error != nil {
		return v
	}
	v.Early = periodage.Of(days.start, end, p.Now).Early()
	v.PeriodStatus = periodStatus(start, end, p.Now, v.Early)
	if v.PeriodStatus != PeriodEarly {
		v.Early = false
	}
	if in.ShowPrior || v.Early {
		v.previousPeriod(in)
	}
	v.project(st, days, in)
	v.perDay(days, p.Now)
	v.Status.CommitmentError = v.CommitmentError
	v.Status.FreeAfterCommitted = v.FreeAfterCommitted
	v.Status.PeriodStatus = v.PeriodStatus
	v.Status.Projection = v.Projection
	v.Status.Committed = v.Committed
	v.Status.Rollover = v.Rollover
	v.Issues = DeduplicateViewIssues(v.Issues)
	v.Status.Issues = v.Issues
	return v
}

// viewDays are the days of a period on which a budget counts, and what was booked on them.
type viewDays struct {
	start, end time.Time
	// until is the end of what is posted by now. A payment dated after today is not spent yet, so it has not
	// paid its bill either: until its day the bill is still to be paid (#144).
	until time.Time
	// active is false when the budget has none of the days. Then posted is empty.
	active bool
	posted []domain.Transaction
	// budget is the budget with every category below its own.
	budget domain.Budget
}

func (v *ViewBudget) days(in ViewInput) viewDays {
	d := viewDays{end: v.End, until: CountedUntil(v.Start, v.End, in.Period.Now), budget: v.Budget}
	d.budget.CategoryIDs = ScopeOf(v.Budget, v.Covers).CategoryIDs
	if d.start, d.active = ActiveRange(v.Budget, v.Start, v.End); !d.active {
		return d
	}
	d.posted = in.periodTxns(v.Start, v.End)
	if d.start.After(v.Start) {
		d.posted = transactionsInPeriod(d.posted, d.start, d.end)
	}
	return d
}

// spend works out what was spent against the limit of eval, and returns it with eval as its budget.
// Status keeps the stored one, for editing and annual planning.
func (v *ViewBudget) spend(eval domain.Budget, d viewDays, in ViewInput) Status {
	st, err := evaluateWith(eval, NettedLedger(d.posted), d.start, d.until, in.Rates, DefaultNearThreshold, func(id string) bool { return eval.TracksCategory(id) || v.Covers[id] })
	if err != nil {
		v.fail("evaluate budget", err)
		return st
	}
	st.Start, st.End, st.Base = v.Start, v.End, v.Status.Base
	offset, items, err := SmoothingLandingItemsWithKnown(d.budget, in.Recurring, d.posted, in.known(), d.start, d.end, in.Rates)
	if err != nil {
		v.fail("calculate smoothed budget spend", err)
		return st
	}
	if offset > 0 {
		if st, err = ApplySmoothingOffsetChecked(st, offset, DefaultNearThreshold); err != nil {
			v.fail("offset smoothed budget spend", err)
			return st
		}
	}
	v.Status, v.Valid, v.LandingItems = st, true, items
	v.Status.Budget = v.Budget
	return st
}

// commit works out what bills still take of the budget, and what is free after them.
func (v *ViewBudget) commit(d viewDays, in ViewInput) {
	if v.Budget.IsSaving() || v.Budget.TrackingOnly {
		return
	}
	const operation = "calculate committed budget"
	var err error
	v.Committed, v.FreeAfterCommitted, err = d.committed(v.Status.Remaining, in)
	if noRate := (*NoRateError)(nil); errors.As(err, &noRate) {
		v.fail(operation, err)
	} else if err != nil {
		v.CommitmentError = &BudgetEvaluationError{BudgetID: v.Budget.ID, Operation: operation, Err: err}
		v.issue(operation, v.CommitmentError)
		v.FreeAfterCommitted = money.Money{}
	}
}

// committed returns what bills take of what remains, and what is free after them.
func (d viewDays) committed(remains money.Money, in ViewInput) (out CommittedResult, free money.Money, err error) {
	now, code := in.Period.Now, remains.Currency
	none := money.Zero(code)
	switch {
	case !d.active:
		return CommittedResult{Required: none, PaidByTransfer: none, Committed: none, Free: remains}, remains, nil
	case !now.IsZero() && !now.Before(d.end):
		// An ended period has no bills still to come, only what was already paid by transfer and what
		// it put aside for later ones.
		paid, items, err := paidByTransferWithAccounts(d.budget, in.Recurring, d.posted, in.known(), d.start, d.end, code, in.Rates)
		if err != nil {
			return out, free, err
		}
		later, err := SetAsideForLater(d.budget, in.Recurring, in.Accounts, d.start, d.end, code, in.Rates)
		if err != nil {
			return out, free, err
		}
		if free, err = leftAfter(remains, paid, later); err != nil {
			return out, free, err
		}
		return CommittedResult{Required: none, PaidByTransfer: paid, PaidByTransferItems: items, SetAside: later, Committed: none, Free: free}, free, nil
	}
	if out, err = CommittedWithAccounts(d.budget, in.Recurring, d.posted, in.known(), remains, d.start, d.end, in.Rates, in.StillDue); err != nil {
		return out, free, err
	}
	free, err = leftAfter(remains, out.PaidByTransfer, out.Required)
	return out, free, err
}

// leftAfter takes what was paid by transfer, and something else, off what remains.
func leftAfter(remains, paidByTransfer, other money.Money) (money.Money, error) {
	left, err := PeriodLeft(remains, paidByTransfer)
	if err != nil {
		return left, err
	}
	return left.Sub(other)
}

// project works out where the spending is going until the end of the period. A budget that only tracks has no
// limit, so it has no pace and nothing over it.
func (v *ViewBudget) project(st Status, d viewDays, in ViewInput) {
	if v.Budget.TrackingOnly {
		return
	}
	pace := v.pace(st, d, in)
	v.Projection = pace
	if pace.Error != nil {
		v.issue("project budget pace", pace.Error)
	}
	if !v.Budget.IsSaving() && !pace.PeriodEnded && !pace.OnTrack && pace.Elapsed > 0 && pace.Elapsed < 1 && st.State != StateOver {
		v.PaceOver = pace.OverBy
	}
}

func (v *ViewBudget) pace(st Status, d viewDays, in ViewInput) Pace {
	code := st.Spent.Currency
	posted, scheduled, days := money.Zero(code), v.Committed.Required, 0
	if scheduled.Currency == "" {
		scheduled = money.Zero(code)
	}
	var err error
	if d.active && !v.Budget.IsSaving() {
		if posted, err = PostedRecurring(d.budget, in.Recurring, d.posted, d.start, d.end, code, in.Rates); err == nil {
			days, err = SpendingDays(d.budget, in.Recurring, d.posted, d.start, d.until, in.Rates)
		}
		if err != nil {
			v.issue("match posted recurring spending", err)
			return Pace{Error: err}
		}
	}
	if v.CommitmentError != nil {
		return Pace{Error: v.CommitmentError}
	}
	if v.Committed.PaidByTransfer.IsPositive() {
		if scheduled, err = scheduled.Add(v.Committed.PaidByTransfer); err != nil {
			return Pace{Error: err}
		}
	}
	return ProjectBudgetPace(st, posted, scheduled, days, d.start, d.end, in.Period.Now)
}

// perDay spreads what is free after bills over the days that remain. A period that has not begun is spread over
// all days on which the budget counts.
func (v *ViewBudget) perDay(d viewDays, now time.Time) {
	const operation = "calculate remaining budget per day"
	left := v.Status.Remaining
	if !v.Budget.IsSaving() && !v.Budget.TrackingOnly && v.CommitmentError == nil {
		left = v.FreeAfterCommitted
	}
	if now.Before(d.start) {
		now = d.start
	}
	days := int((d.end.Sub(now) + 23*time.Hour) / (24 * time.Hour))
	if !left.IsPositive() || days <= 0 {
		return
	}
	var err error
	if v.RestPerDay, err = money.MulDiv(left.Amount, 1, int64(days), money.RoundTowardZero); err != nil {
		v.issue(operation, err)
	}
}
