// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/periodage"
)

// ViewPeriod holds the resolved dates shared by all steps of a budget view.
type ViewPeriod struct {
	Anchor, Now, PayCycleAnchor time.Time
	WeekStart                   time.Weekday
}

// ResolveViewPeriod anchors a live window to now and any other window to its start.
func ResolveViewPeriod(start, end, now time.Time, weekStart time.Weekday, payCycleAnchor time.Time) ViewPeriod {
	now = dateutil.WallClockUTC(now)
	anchor := start
	if !now.Before(start) && now.Before(end) {
		anchor = now
	}
	return ViewPeriod{Anchor: anchor, Now: now, WeekStart: weekStart, PayCycleAnchor: payCycleAnchor}
}

// For returns when to measure a budget in a view that ends before end: the moment of the view, or the
// first day of the budget when it began later. ok is false for a budget that begins after the view. A
// budget with a period shorter than a month can begin in the middle of one.
func (p ViewPeriod) For(b domain.Budget, end time.Time) (at ViewPeriod, ok bool) {
	p = p.ahead(b)
	if b.EffectiveFrom.IsZero() {
		return p, true
	}
	begins := dateutil.DayStart(b.EffectiveFrom)
	if p.Anchor.Before(begins) {
		p.Anchor = begins
	}
	return p, begins.Before(end)
}

// ahead looks at a month that has not begun in the first period of a budget that begins in it, the one that a new
// amount for that month starts with. The week before it may be running already. In a longer period it stays on the
// day of the view: going back to the first day of a year would take finished months along.
func (p ViewPeriod) ahead(b domain.Budget) ViewPeriod {
	if p.Anchor.Day() == 1 && p.Anchor.After(p.Now) {
		p.Anchor = latest(p.Anchor, AmountStart(b, p.Anchor, p.WeekStart, p.PayCycleAnchor))
	}
	return p
}

// Begun reports whether a budget began by the day of the view. Until then it has no limit, so nothing can be
// over it.
func (p ViewPeriod) Begun(b domain.Budget) bool {
	return b.EffectiveFrom.IsZero() || b.EffectiveFrom.Format(time.DateOnly) <= p.Anchor.Format(time.DateOnly)
}

// Own returns the view for a budget that began within its month but after its day, and by now: that is its
// first day. A month that is over is looked at from its first day, and until a budget began it has no limit.
// For every other budget it is the view itself. A change that a person makes in the view holds for that day too,
// whatever it is and on whatever page: ChangePeriod and NewAmount say from where on.
func (p ViewPeriod) Own(b domain.Budget) ViewPeriod {
	p = p.ahead(b)
	at, within := p.For(b, dateutil.AddMonths(dateutil.MonthStart(p.Anchor), 1))
	if !within || at.Anchor.After(p.Now) {
		return p
	}
	return at
}

// ViewInput contains the immutable ledger inputs for evaluating one budget.
type ViewInput struct {
	// Ledger is an explicit scope-local refund read model. When nil, the legacy
	// transaction/netting adapter is used for compatibility with older callers.
	Ledger *NettedLedger
	// PeriodIndex optionally holds pre-sliced transaction windows built in one pass over Ledger.
	// Nil falls back to scanning Transactions directly.
	PeriodIndex             *PeriodIndex
	Period                  ViewPeriod
	Transactions            []domain.Transaction
	Accounts                []domain.Account
	Categories              []domain.Category
	Recurring               []domain.Recurring
	Rates                   currency.Rates
	Base                    string
	PoolRollover, ShowPrior bool
	// StillDue says what is still to be paid of a bill, as Bills and Home have it. Without it only the
	// payments inside a period are known, so a bill that was paid early counts as open.
	StillDue StillDue
	// Asks says which payments of a bill there are, as Bills lists them. Without it all days of its rhythm count.
	Asks Asks
	// HouseholdMethod is how the household budgets. A budget can have a method of its own.
	HouseholdMethod Methodology
	// Everyday is what the flex method allows month by month. See EverydayBudget.
	Everyday FlexPlan
}

// periodTxns returns what counts from start to before end, as CountedUntil says.
func (in ViewInput) periodTxns(start, end time.Time) []domain.Transaction {
	txns, ok := in.PeriodIndex.lookup(start, end)
	if !ok {
		txns = in.Transactions
	}
	until := CountedUntil(start, end, in.Period.Now)
	if ok && until.Equal(end) {
		return txns
	}
	return transactionsInPeriod(txns, start, until)
}

// Carries reports whether what is left in a budget, or missing from it, stays in it for the next period:
// either the budget is set to, or it is an envelope.
func (in ViewInput) Carries(b domain.Budget) bool {
	return b.Rollover || in.HouseholdMethod.Of(b) == MethodEnvelope
}

// ViewIssue identifies a failed or informational step without hiding successfully evaluated figures.
type ViewIssue struct {
	Operation, BudgetID, Field string
	Kind, Message              string
	Informational              bool
	Err                        error
}

const (
	// ViewIssueKindFailure marks an issue that makes a calculated figure unavailable.
	ViewIssueKindFailure = "failure"
)

// ViewIssueRolloverStartAssumed identifies the compatibility fallback for
// legacy rollover budgets without a recorded first period.
const ViewIssueRolloverStartAssumed = "RolloverStartAssumed"

// ViewBudget holds unformatted figures and their provenance for a budget card.
type ViewBudget struct {
	CommitmentError                   *BudgetEvaluationError
	Error                             *BudgetEvaluationError
	PeriodStatus                      PeriodStatus
	Projection                        Pace
	FreeAfterCommitted                money.Money
	Rollover                          RolloverView
	Budget                            domain.Budget
	Start, End                        time.Time
	Status                            Status
	Valid                             bool
	Covers                            map[string]bool
	Carry                             money.Money
	HasCarry                          bool
	CarryDelta, Boost, PooledRollover int64
	Covered, Early                    bool
	Committed                         CommittedResult
	LandingItems                      []CommittedItem
	Prior                             Status
	HasPrior                          bool
	PriorSpentBase, PriorLimitBase    int64
	PaceOver                          money.Money
	RestPerDay                        int64
	Issues                            []ViewIssue
	// NoRate names the currencies that keep a part out of the figures of EverydayBudget.
	NoRate []string
}

func (v *ViewBudget) issue(operation string, err error) {
	v.Issues = append(v.Issues, ViewIssue{Operation: operation, BudgetID: v.Budget.ID, Kind: ViewIssueKindFailure, Err: err})
}

func (v *ViewBudget) fail(operation string, err error) {
	v.Error = &BudgetEvaluationError{BudgetID: v.Budget.ID, Operation: operation, Err: err}
	v.Valid = false
	v.Status.Error = v.Error
	v.Status.State = StateUnavailable
	v.issue(operation, v.Error)
	v.Status.Issues = DeduplicateViewIssues(v.Issues)
}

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
	ledger = WithAccountOwners(ledger, in.Accounts)
	in.Ledger = &ledger
	in.Transactions = ledger
	b = b.WithBaseCurrency(in.Base)
	p := in.Period
	p.Now = dateutil.WallClockUTC(p.Now)
	in.Period = p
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
	// Spent and the observed pace count what is posted through today (#144). A payment dated after today is not
	// spent yet, so it has not paid its bill either: until its day the bill is still to be paid.
	spendStart, active := ActiveRange(b, start, end)
	spendEnd := CountedUntil(start, end, p.Now)
	// All current-period checks only read transactions in [spendStart, spendEnd).
	var periodTxns []domain.Transaction
	if active {
		periodTxns = in.periodTxns(start, end)
		if spendStart.After(start) {
			periodTxns = transactionsInPeriod(periodTxns, spendStart, end)
		}
	}
	periodLedger := NettedLedger(periodTxns)
	st, err := evaluateWith(eval, periodLedger, spendStart, spendEnd, in.Rates, DefaultNearThreshold, func(id string) bool { return eval.TracksCategory(id) || v.Covers[id] })
	if err != nil {
		v.fail("evaluate budget", err)
		return v
	}
	st.Start, st.End = start, end
	smoothingBudget := b
	smoothingBudget.CategoryIDs = ScopeOf(b, v.Covers).CategoryIDs
	offset, items, err := SmoothingLandingItemsWithRates(smoothingBudget, in.Recurring, periodTxns, in.Accounts, spendStart, end, in.Rates)
	if err != nil {
		v.fail("calculate smoothed budget spend", err)
		return v
	}
	if offset > 0 {
		st, err = ApplySmoothingOffsetChecked(st, offset, DefaultNearThreshold)
		if err != nil {
			v.fail("offset smoothed budget spend", err)
			return v
		}
	}
	st.Base = v.Status.Base
	v.Status, v.Valid, v.LandingItems = st, true, items
	// Preserve the standing configuration for editing and annual planning; the
	// evaluated cap lives only in Status.Limit.
	v.Status.Budget = b
	commitBudget := b
	commitBudget.CategoryIDs = ScopeOf(b, v.Covers).CategoryIDs
	if !b.IsSaving() && !b.TrackingOnly {
		ended := !p.Now.IsZero() && !p.Now.Before(end)
		switch {
		case !active:
			cur := st.Remaining.Currency
			v.Committed = CommittedResult{Required: money.Zero(cur), PaidByTransfer: money.Zero(cur), Committed: money.Zero(cur), Free: st.Remaining}
			v.FreeAfterCommitted = st.Remaining
		case ended:
			// An ended period has no bills still to come, only what was already paid by transfer and what
			// it put aside for later ones.
			var paid money.Money
			var transferItems []CommittedItem
			paid, transferItems, err = paidByTransferWithAccounts(commitBudget, in.Recurring, periodTxns, in.Accounts, spendStart, end, st.Remaining.Currency, in.Rates)
			var later money.Money
			if err == nil {
				later, err = SetAsideForLater(commitBudget, in.Recurring, in.Accounts, spendStart, end, st.Remaining.Currency, in.Rates)
			}
			if err == nil {
				var free money.Money
				if free, err = PeriodLeft(st.Remaining, paid); err == nil {
					free, err = free.Sub(later)
				}
				if err == nil {
					cur := st.Remaining.Currency
					v.Committed = CommittedResult{
						Required:            money.Zero(cur),
						PaidByTransfer:      paid,
						PaidByTransferItems: transferItems,
						SetAside:            later,
						Committed:           money.Zero(cur),
						Free:                free,
					}
					v.FreeAfterCommitted = free
				}
			}
		default:
			v.Committed, err = CommittedWithAccounts(commitBudget, in.Recurring, periodTxns, in.Accounts, st.Remaining, spendStart, end, in.Rates, in.StillDue)
			if err == nil {
				var afterTransfer money.Money
				afterTransfer, err = PeriodLeft(st.Remaining, v.Committed.PaidByTransfer)
				if err == nil {
					v.FreeAfterCommitted, err = afterTransfer.Sub(v.Committed.Required)
				}
			}
		}
		if noRate := (*NoRateError)(nil); errors.As(err, &noRate) {
			v.fail("calculate committed budget", err)
			return v
		}
		if err != nil {
			v.CommitmentError = &BudgetEvaluationError{BudgetID: b.ID, Operation: "calculate committed budget", Err: err}
			v.issue(v.CommitmentError.Operation, v.CommitmentError)
			v.FreeAfterCommitted = money.Money{}
		}
	}
	v.Early = periodage.Of(spendStart, end, p.Now).Early()
	v.PeriodStatus = periodStatus(start, end, p.Now, v.Early)
	if v.PeriodStatus != PeriodEarly {
		v.Early = false
	}
	if in.ShowPrior || v.Early {
		v.previousPeriod(in)
	}
	postedRecurring := money.Zero(st.Spent.Currency)
	var matchErr error
	days := 0
	if !b.IsSaving() && !b.TrackingOnly && active {
		postedRecurring, matchErr = PostedRecurring(commitBudget, in.Recurring, periodTxns, spendStart, end, st.Spent.Currency, in.Rates)
		if matchErr == nil {
			days, matchErr = SpendingDays(commitBudget, in.Recurring, periodTxns, spendStart, spendEnd, in.Rates)
		}
		if matchErr != nil {
			v.issue("match posted recurring spending", matchErr)
		}
	}
	scheduledRecurring := v.Committed.Required
	if scheduledRecurring.Currency == "" {
		scheduledRecurring = money.Zero(st.Spent.Currency)
	}
	var pacePrepErr error
	if !b.IsSaving() && !b.TrackingOnly && v.CommitmentError == nil && v.Committed.PaidByTransfer.IsPositive() {
		scheduledRecurring, pacePrepErr = scheduledRecurring.Add(v.Committed.PaidByTransfer)
	}
	var pace Pace
	switch {
	case b.TrackingOnly:
		// Tracking-only budgets have no cap, so they have no pace projection or overage.
	case matchErr != nil:
		pace = Pace{Error: matchErr}
	case v.CommitmentError != nil:
		pace = Pace{Error: v.CommitmentError}
	case pacePrepErr != nil:
		pace = Pace{Error: pacePrepErr}
	default:
		pace = ProjectBudgetPace(st, postedRecurring, scheduledRecurring, days, spendStart, end, p.Now)
	}
	v.Projection = pace
	if pace.Error != nil {
		v.issue("project budget pace", pace.Error)
	}
	if !b.IsSaving() && !b.TrackingOnly && !pace.PeriodEnded && !pace.OnTrack && pace.Elapsed > 0 && pace.Elapsed < 1 && st.State != StateOver {
		v.PaceOver = pace.OverBy
	}
	remainingForDaily := st.Remaining.Amount
	if !b.IsSaving() && v.CommitmentError == nil {
		afterTransfer, subErr := PeriodLeft(st.Remaining, v.Committed.PaidByTransfer)
		if subErr != nil {
			v.issue("calculate remaining budget per day", subErr)
			remainingForDaily = 0
		} else {
			remainingForDaily = afterTransfer.Amount
		}
	}
	if remainingForDaily > 0 {
		from := p.Now
		if from.Before(spendStart) {
			from = spendStart // a period that has not begun is spread over its active days
		}
		left := int((end.Sub(from) + 23*time.Hour) / (24 * time.Hour))
		if left > 0 {
			v.RestPerDay, err = money.MulDiv(remainingForDaily, 1, int64(left), money.RoundTowardZero)
			if err != nil {
				v.issue("calculate remaining budget per day", err)
			}
		}
	}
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

// PostedRecurring adds up what posted transactions paid for the recurring charges a budget tracks, from
// start to before end, in one currency. A charge that is spread over months is not in it.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func PostedRecurring(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, start, end time.Time, targetCurrency string, rates currency.Rates) (money.Money, error) {
	total := money.Zero(targetCurrency)
	for _, recurring := range recurrings {
		if !recurring.Active() || !recurring.Amount.IsNegative() || recurring.CategoryID == "" || !budget.TracksCategory(recurring.CategoryID) || recurring.Smooths() {
			continue
		}
		contributions, err := postedContributions(budget, posted, recurring, start, end, rates)
		if err != nil {
			return money.Money{}, err
		}
		for _, contribution := range contributions {
			converted, err := rates.Convert(contribution, targetCurrency)
			if err != nil {
				return money.Money{}, fmt.Errorf("convert posted recurring %q: %w", recurring.ID, err)
			}
			total, err = total.Add(converted)
			if err != nil {
				return money.Money{}, fmt.Errorf("sum posted recurring spend: %w", err)
			}
		}
	}
	return total, nil
}

func (v *ViewBudget) effectiveBudget(in ViewInput) domain.Budget {
	b, p := v.Budget, in.Period
	eval := b
	win, err := ActivePeriod(b, v.Start, v.End)
	if err != nil {
		v.fail("resolve budget base", err)
		return eval
	}
	eval.Limit = win.Base
	v.Status.Base = win.Base
	if in.Carries(b) {
		chain, err := EvaluateRolloverView(b, in, v.Covers)
		if err != nil {
			v.fail("evaluate prior rollover period", err)
			return eval
		}
		v.Rollover = chain
		if chain.StartAssumed {
			v.Issues = append(v.Issues, ViewIssue{
				Operation:     "evaluate prior rollover period",
				BudgetID:      b.ID,
				Kind:          ViewIssueRolloverStartAssumed,
				Informational: true,
			})
		}
		eval.Limit = chain.Current.EffectiveCap
		v.Carry, v.HasCarry = chain.Current.CarryIn, len(chain.Prior) > 0
		v.CarryDelta = v.Carry.Amount
	} else if in.PoolRollover && !b.IsSaving() && !b.TrackingOnly {
		v.evaluatePooledRollover(in)
	}
	v.Boost = eval.PeriodBoosts[KeyOn(b, p.Anchor, p.WeekStart, p.PayCycleAnchor)]
	if v.Boost != 0 && !in.Carries(b) {
		var err error
		eval.Limit, err = eval.Limit.Add(money.New(v.Boost, eval.Limit.Currency))
		if err != nil {
			v.fail("apply budget period boost", err)
			return eval
		}
	}
	// Preserve the effective cap even when current-period evaluation subsequently fails.
	v.Status.Limit = eval.Limit
	return eval
}

// evaluatePooledRollover sums positive funded leftovers from every period of v.Budget that ended
// within the calendar month preceding in.Period.Anchor, so each ended period counts once in the
// month immediately following it (never re-counting quarterly/yearly leftovers or a current-month week).
func (v *ViewBudget) evaluatePooledRollover(in ViewInput) {
	b, p := v.Budget, in.Period
	monthStart := dateutil.MonthStart(dateutil.DayStart(p.Anchor))
	prevMonthStart := dateutil.AddMonths(monthStart, -1)
	totalLeft := money.Zero(b.Limit.Currency)
	for _, span := range EndedIn(b, prevMonthStart, monthStart, p.WeekStart, p.PayCycleAnchor) {
		left, err := v.pooledPeriodLeftover(in, span.Start, span.End)
		if err != nil {
			v.issue("evaluate pooled rollover", err)
			return
		}
		if left.Amount > 0 {
			if totalLeft, err = totalLeft.Add(left); err != nil {
				v.issue("evaluate pooled rollover", err)
				return
			}
		}
	}
	if totalLeft.Amount > 0 {
		amount, err := currency.ConvertBetween(totalLeft.Amount, totalLeft.Currency, in.Base, in.Rates)
		if err != nil {
			v.issue("convert pooled rollover", err)
		} else {
			v.PooledRollover = amount
		}
	}
}

func (v *ViewBudget) pooledPeriodLeftover(in ViewInput, start, end time.Time) (money.Money, error) {
	b := v.Budget
	prevWin, err := ActivePeriod(b, start, end)
	if err != nil || !prevWin.Active {
		return money.Zero(b.Limit.Currency), err
	}
	previous := b
	previous.Limit = prevWin.Base
	// Only funded adjustments (moved from another budget) carry forward as pooled leftover.
	// Positive unfunded top-ups ("from nowhere", recorded in PeriodTopups) do not create next month's income.
	boost := previous.PeriodBoost(start)
	if topup := previous.PeriodTopups[start.Format(time.DateOnly)]; topup > 0 {
		if boost, err = money.Sub(boost, topup); err != nil {
			return money.Money{}, err
		}
	}
	if previous.Limit, err = previous.Limit.Add(money.New(boost, previous.Limit.Currency)); err != nil {
		return money.Money{}, err
	}
	prevTxns := in.periodTxns(start, end)
	if prevWin.ActiveStart.After(start) {
		prevTxns = transactionsInPeriod(prevTxns, prevWin.ActiveStart, end)
	}
	prev, err := evaluateWith(previous, NettedLedger(prevTxns), prevWin.ActiveStart, end, in.Rates, DefaultNearThreshold, func(id string) bool { return previous.TracksCategory(id) || v.Covers[id] })
	if err != nil {
		return money.Money{}, err
	}
	commitBudget := b
	commitBudget.CategoryIDs = ScopeOf(b, v.Covers).CategoryIDs
	offset, _, err := SmoothingLandingItemsWithRates(commitBudget, in.Recurring, prevTxns, in.Accounts, prevWin.ActiveStart, end, in.Rates)
	if err != nil {
		return money.Money{}, err
	}
	if prev, err = ApplySmoothingOffsetChecked(prev, offset, DefaultNearThreshold); err != nil {
		return money.Money{}, err
	}
	if err = prev.addGone(commitBudget, in, prevTxns, prevWin.ActiveStart, end); err != nil {
		return money.Money{}, err
	}
	return StatusLeft(prev)
}

// addGone fills in which bills a period before the one in view paid by transfer, and what it put aside for later
// ones. The CategoryIDs of the budget are all it tracks.
func (s *Status) addGone(budget domain.Budget, in ViewInput, posted []domain.Transaction, start, end time.Time) (err error) {
	if budget.IsSaving() || budget.TrackingOnly {
		return nil
	}
	code := s.Remaining.Currency
	if s.Committed.PaidByTransfer, err = PaidByTransferWithAccounts(budget, in.Recurring, posted, in.Accounts, start, end, code, in.Rates); err == nil {
		s.Committed.SetAside, err = SetAsideForLater(budget, in.Recurring, in.Accounts, start, end, code, in.Rates)
	}
	return err
}

func (v *ViewBudget) previousPeriod(in ViewInput) {
	p := in.Period
	start, end := RangeBefore(v.Budget, p.Anchor, p.WeekStart, p.PayCycleAnchor)
	eval := v.Budget
	prevWin, err := ActivePeriod(eval, start, end)
	if err != nil {
		v.issue("resolve previous budget base", err)
		return
	}
	if !prevWin.Active {
		return
	}
	base := prevWin.Base
	eval.Limit, err = base.Add(money.New(eval.PeriodBoosts[KeyOn(eval, start, p.WeekStart, p.PayCycleAnchor)], base.Currency))
	if err != nil {
		v.issue("apply previous budget boost", err)
		return
	}
	if len(v.Rollover.Prior) > 0 {
		eval.Limit = v.Rollover.Prior[len(v.Rollover.Prior)-1].EffectiveCap
	}
	prevTxns := in.periodTxns(start, end)
	if prevWin.ActiveStart.After(start) {
		prevTxns = transactionsInPeriod(prevTxns, prevWin.ActiveStart, end)
	}
	prev, err := evaluateWith(eval, NettedLedger(prevTxns), prevWin.ActiveStart, end, in.Rates, DefaultNearThreshold, func(id string) bool { return eval.TracksCategory(id) || v.Covers[id] })
	if err != nil {
		v.issue("evaluate prior budget spending", err)
		return
	}
	prev.Start, prev.End = start, end
	smoothingBudget := eval
	smoothingBudget.CategoryIDs = ScopeOf(eval, v.Covers).CategoryIDs
	offset, _, err := SmoothingLandingItemsWithRates(smoothingBudget, in.Recurring, prevTxns, in.Accounts, prevWin.ActiveStart, end, in.Rates)
	if err == nil {
		prev, err = ApplySmoothingOffsetChecked(prev, offset, DefaultNearThreshold)
	}
	if err != nil {
		v.issue("calculate previous smoothed spending", err)
		return
	}
	if err = prev.addGone(smoothingBudget, in, prevTxns, prevWin.ActiveStart, end); err != nil {
		v.issue("calculate what else is gone of the previous period", err)
		return
	}
	spent := prev.Stands().Spent
	v.PriorSpentBase, err = currency.ConvertBetween(spent.Amount, spent.Currency, in.Base, in.Rates)
	if err != nil {
		v.issue("convert previous budget spending", err)
		return
	}
	limit := prev.Limit
	v.PriorLimitBase, err = currency.ConvertBetween(limit.Amount, limit.Currency, in.Base, in.Rates)
	if err != nil {
		v.issue("convert previous budget limit", err)
		return
	}
	prev.Base = base
	prev.Budget = v.Budget
	v.Prior, v.HasPrior = prev, true
}

// ViewBudgets selects member-owned and shared budgets without changing store order.
func ViewBudgets(all []domain.Budget, memberID string) []domain.Budget {
	selected := make([]domain.Budget, 0, len(all))
	for _, b := range all {
		if domain.InViewOf(b.OwnerID, memberID) {
			selected = append(selected, b)
		}
	}
	return selected
}

// NeedsViewAttention is the shared over-or-near predicate for the count and list filter.
func NeedsViewAttention(status Status) bool {
	return status.State == StateOver || status.State == StateNear
}

// ViewAttention selects the exact set counted by the attention chip, preserving order.
func ViewAttention(statuses []Status) []Status {
	selected := make([]Status, 0, len(statuses))
	for _, status := range statuses {
		if NeedsViewAttention(status) {
			selected = append(selected, status)
		}
	}
	return selected
}

// SortViewStatuses puts what is over its limit first, the largest amount before the others, as Accounts does it:
// $3,000 too much is worse than $50, also when the $50 are a larger part of their limit. Then comes what is near
// its limit, and the rest, each by the part that is used. A projected overspend shares the rank of near its limit
// but is not added to ViewAttention.
func SortViewStatuses(statuses []Status, paceOver map[string]bool, rates currency.Rates) {
	rank := func(s Status) int {
		if s.State == StateOver {
			return 0
		}
		if s.State == StateNear || paceOver[s.Budget.ID] {
			return 1
		}
		return 2
	}
	sort.SliceStable(statuses, func(i, j int) bool {
		a, b := rank(statuses[i]), rank(statuses[j])
		if a != b {
			return a < b
		}
		if a == 0 {
			if order := rates.LargerFirst(statuses[i].Remaining, statuses[j].Remaining); order != 0 {
				return order < 0
			}
		}
		return statuses[i].Percent > statuses[j].Percent
	})
}

// SummarizeViewStatuses converts complete statuses to base before the checked roll-up.
// An unconvertible budget is omitted as a whole, with a diagnostic for the caller.
func SummarizeViewStatuses(statuses []Status, base string, rates currency.Rates) (RollupSummary, []ViewIssue, error) {
	return SummarizeViewStatusesForPeriod(statuses, domain.PeriodMonthly, base, rates)
}

// SummarizeViewStatusesForPeriod reduces budget amounts to one currency and
// cadence. A failed budget stays in the input, contributes no figures, and is
// counted once in Excluded; healthy budgets still produce a usable subtotal.
func SummarizeViewStatusesForPeriod(statuses []Status, period domain.Period, base string, rates currency.Rates) (RollupSummary, []ViewIssue, error) {
	converted := make([]Status, 0, len(statuses))
	var issues []ViewIssue
	excluded := 0
	for _, st := range statuses {
		if st.Error != nil {
			excluded++
			issues = append(issues, ViewIssue{BudgetID: st.Budget.ID, Operation: st.Error.Operation, Err: st.Error})
			continue
		}
		next := st
		b := st.Budget
		normalized, err := NormalizeBudgets([]domain.Budget{b}, period, rates)
		if err != nil {
			excluded++
			issues = append(issues, normalized.Issues...)
			continue
		}
		next.Limit = normalized.Total
		next.Limit, err = rates.Convert(next.Limit, base)
		if err != nil {
			excluded++
			issues = append(issues, ViewIssue{Operation: "convert normalized budget limit", BudgetID: st.Budget.ID, Err: err})
			continue
		}
		// Spent is the actual amount in this view window. Cadence normalization
		// applies to the standing plan only, never to posted money.
		next.Spent, err = rates.Convert(st.Spent, base)
		if err == nil {
			// Round each independent amount once; derive the remainder so the
			// normalized figures reconcile exactly even on a half-cent boundary.
			next.Remaining, err = next.Limit.Sub(next.Spent)
		}
		if err != nil {
			excluded++
			issues = append(issues, ViewIssue{Operation: "convert budget rollup", BudgetID: st.Budget.ID, Err: err})
			continue
		}
		converted = append(converted, next)
	}
	summary, err := SummarizeRollupChecked(converted)
	if err != nil {
		return RollupSummary{}, issues, fmt.Errorf("summarize budget rollup: %w", err)
	}
	summary.Excluded = excluded
	return summary, DeduplicateViewIssues(issues), nil
}

// ViewIncomeBasis is the saved or draft monthly income configuration.
type ViewIncomeBasis struct {
	Mode               string
	PaycheckMin, Fixed int64
	CategoryIDs        []string
	AverageMonths      int
	// Began is the first day of the records. When it is zero, the transactions at hand say it.
	Began time.Time
}

// Months returns the months that an income by what came in is the average of: those before the month of day
// that the records have from their first day on, at most AverageMonths. An unset mode looks at the last one.
func (b ViewIncomeBasis) Months(txns []domain.Transaction, day time.Time) (from, end time.Time, count int) {
	most := 1
	switch b.Mode {
	case IncomeModeAll, IncomeModePaychecks, IncomeModeCategories:
		most = max(most, b.AverageMonths)
	}
	first := b.Began
	if first.IsZero() {
		first, _ = cashflow.FirstDay(txns)
	}
	return cashflow.WholeMonths(first, day, most)
}

// ResolveViewIncome uses the months of basis before the view anchor, preserving legacy precedence for an unset
// mode. Without a whole month on record an income by what came in is not known yet, and zero.
// It looks at complete periods before now, so nothing that is dated after today is in it.
func ResolveViewIncome(basis ViewIncomeBasis, txns []domain.Transaction, categories []domain.Category, p ViewPeriod, base string, rates currency.Rates) (int64, error) {
	from, monthStart, months := basis.Months(txns, p.Anchor)
	switch basis.Mode {
	case IncomeModeAll, IncomeModePaychecks, IncomeModeFixed, IncomeModeCategories:
		if basis.Mode == IncomeModeCategories && len(basis.CategoryIDs) > 0 {
			missing := MissingIncomeCategories(categories, basis.CategoryIDs)
			if len(missing) > 0 && len(missing) == len(uniqueNonEmpty(basis.CategoryIDs)) {
				return 0, fmt.Errorf("%w: %s", ErrMissingIncomeCategories, strings.Join(missing, ", "))
			}
		}
		if months == 0 && basis.Mode != IncomeModeFixed {
			return 0, nil
		}
		sources := NewIncomeSources(categories, basis.CategoryIDs)
		return AveragedIncomeChecked(basis.Mode, basis.PaycheckMin, basis.Fixed, sources, txns, monthStart, months, base, rates)
	default:
		return IncomeForBudgetsChecked(basis.Fixed, txns, from, monthStart, base, rates)
	}
}

func transactionsInPeriod(txns []domain.Transaction, start, end time.Time) []domain.Transaction {
	count := 0
	for i := range txns {
		if dateutil.InRange(txns[i].Date, start, end) {
			count++
		}
	}
	if count == 0 {
		return nil
	}
	if count == len(txns) {
		return txns
	}
	out := make([]domain.Transaction, 0, count)
	for i := range txns {
		if dateutil.InRange(txns[i].Date, start, end) {
			out = append(out, txns[i])
		}
	}
	return out
}
