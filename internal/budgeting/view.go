// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ViewPeriod holds the resolved dates shared by all steps of a budget view. Anchor and Now are compared with days, so
// they are what the clock on the wall shows, written in UTC: see dateutil.WallClockUTC.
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
	// Given says what every transfer to a debt paid, as Bills has it.
	Given Given
	// Matched says which due date of a bill each payment belongs to, from bill-match links and
	// booked recurring payments: see bills.MatchesOf.
	Matched bills.Matches
	// Earlier has the entries of other days, for a caller whose Ledger has only those of the period. Nil asks the Ledger.
	Earlier Earlier
	// Asks says which payments of a bill there are, as Bills lists them. Without it all days of its rhythm count.
	Asks Asks
	// HouseholdMethod is how the household budgets. A budget can have a method of its own.
	HouseholdMethod Methodology
	// Everyday is what the flex method allows month by month. See EverydayBudget.
	Everyday FlexPlan
	// Followed keeps what is found out about periods for the next question about the same figures. Nil keeps it for one budget.
	Followed *Followed
}

// periodTxns returns what counts from start to before end, as CountedUntil says.
func (in ViewInput) periodTxns(start, end time.Time) []domain.Transaction {
	until := CountedUntil(start, end, in.Period.Now)
	if f := in.Followed; f != nil && f.spans != nil && sameRows(f.rawTxns, in.Transactions) {
		key := normalizeSpan(PeriodSpan{Start: start, End: until})
		if cached, ok := f.spans[key]; ok {
			return cached
		}
		txns, ok := in.PeriodIndex.lookup(start, end)
		if !ok {
			txns = in.Transactions
		}
		if !ok || !until.Equal(end) {
			txns = transactionsInPeriod(txns, start, until)
		}
		f.spans[key] = txns
		return txns
	}
	txns, ok := in.PeriodIndex.lookup(start, end)
	if !ok {
		txns = in.Transactions
	}
	if ok && until.Equal(end) {
		return txns
	}
	return transactionsInPeriod(txns, start, until)
}

// Carries reports whether what is left in a budget, or missing from it, stays in it for the next period, as it is set today:
// either the budget is set to, or it is an envelope.
func (in ViewInput) Carries(b domain.Budget) bool {
	return EffectiveRolloverMode(b, in.HouseholdMethod) == domain.RolloverCategory
}

// Pools reports whether positive unused money in b flows into the shared overflow pool
// under its current rollover mode.
func (in ViewInput) Pools(b domain.Budget) bool {
	return EffectiveRolloverMode(b, in.HouseholdMethod) == domain.RolloverPool
}

// PoolsOn reports whether the period of b containing day uses the shared overflow pool.
func (in ViewInput) PoolsOn(b domain.Budget, day time.Time) bool {
	start, _ := RangeOn(b, day, in.Period.WeekStart, in.Period.PayCycleAnchor)
	return RolloverModeOn(b, start, in.HouseholdMethod) == domain.RolloverPool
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
	CommitmentError                *BudgetEvaluationError
	Error                          *BudgetEvaluationError
	PeriodStatus                   PeriodStatus
	Projection                     Pace
	FreeAfterCommitted             money.Money
	Rollover                       RolloverView
	Budget                         domain.Budget
	Start, End                     time.Time
	Status                         Status
	Valid                          bool
	Covers                         map[string]bool
	Carry                          money.Money
	HasCarry                       bool
	CarryDelta, Boost              int64
	Covered, Early                 bool
	Committed                      CommittedResult
	LandingItems                   []CommittedItem
	Prior                          Status
	HasPrior                       bool
	PriorSpentBase, PriorLimitBase int64
	PaceOver                       money.Money
	RestPerDay                     int64
	Issues                         []ViewIssue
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

// PostedRecurring adds up what posted transactions paid for the recurring charges a budget tracks, from
// start to before end, in one currency. A charge that is spread over months is not in it.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func PostedRecurring(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, start, end time.Time, targetCurrency string, rates currency.Rates) (money.Money, error) {
	total := money.Zero(targetCurrency)
	for _, r := range recurrings {
		for _, then := range billTimes(r, start, end) {
			bill := then.bill
			if then.spread || !bill.Amount.IsNegative() || bill.CategoryID == "" || !budget.TracksCategory(bill.CategoryID) {
				continue
			}
			contributions, err := postedContributions(budget, posted, bill, then.start, then.end, rates)
			if err != nil {
				return money.Money{}, err
			}
			for _, contribution := range contributions {
				converted, err := rates.Convert(contribution, targetCurrency)
				if err != nil {
					return money.Money{}, fmt.Errorf("convert posted recurring %q: %w", bill.ID, err)
				}
				if total, err = total.Add(converted); err != nil {
					return money.Money{}, fmt.Errorf("sum posted recurring spend: %w", err)
				}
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
	carries := in.CarriesOn(b, v.Start)
	if carries {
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
	}
	v.Boost = eval.PeriodBoosts[KeyOn(b, p.Anchor, p.WeekStart, p.PayCycleAnchor)]
	if v.Boost != 0 && !carries {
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

// addGone fills in which bills a period before the one in view paid by transfer, and what it put aside for later
// ones. The CategoryIDs of the budget are all it tracks.
func (s *Status) addGone(budget domain.Budget, in ViewInput, posted []domain.Transaction, start, end time.Time) (err error) {
	if budget.IsSaving() || budget.TrackingOnly {
		return nil
	}
	code := s.Remaining.Currency
	if s.Committed.PaidByTransfer, err = PaidByTransferWithAccounts(budget, in.Recurring, posted, in.known(), start, end, code, in.Rates); err == nil {
		s.Committed.SetAside, err = SetAsideForLater(budget, in.Recurring, in.known(), start, end, code, in.Rates)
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
	} else if in.CarriesOn(v.Budget, start) { // It stopped with this period.
		then := in
		then.Period.Anchor = start
		chain, err := EvaluateRolloverView(v.Budget, then, v.Covers)
		if err != nil {
			v.issue("evaluate prior rollover period", err)
			return
		}
		eval.Limit = chain.Current.EffectiveCap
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
	offset, _, err := SmoothingLandingItemsWithKnown(smoothingBudget, in.Recurring, prevTxns, in.known(), prevWin.ActiveStart, end, in.Rates)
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
	return keptInPeriod(txns, start, end, nil)
}

// keptInPeriod is transactionsInPeriod for those that keep says yes to, or for all without it.
func keptInPeriod(txns []domain.Transaction, start, end time.Time, keep func(*domain.Transaction) bool) []domain.Transaction {
	kept := func(t *domain.Transaction) bool {
		return dateutil.InRange(t.Date, start, end) && (keep == nil || keep(t))
	}
	count := 0
	for i := range txns {
		if kept(&txns[i]) {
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
		if kept(&txns[i]) {
			out = append(out, txns[i])
		}
	}
	return out
}
