// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MaxRolloverPeriods bounds work for corrupt or mistyped start dates (about 46
// years of weekly periods). Longer histories require repairing the start date.
const MaxRolloverPeriods = 2400

// ErrRolloverHistoryTooLong marks an incomplete carry calculation, never a
// silently truncated balance.
var ErrRolloverHistoryTooLong = errors.New("rollover history exceeds 2400 periods; check the start date")

// BudgetBaseAt returns the base limit in force at start, before carry and boosts.
// Before the first recorded change, the oldest recorded base is used; with no
// history the standing limit is used. Invalid history fails
// visibly rather than silently picking a different base.
func BudgetBaseAt(b domain.Budget, start time.Time) (money.Money, error) {
	if !b.EffectiveFrom.IsZero() && start.Format(time.DateOnly) < b.EffectiveFrom.Format(time.DateOnly) {
		return money.Zero(b.Limit.Currency), nil
	}
	amount := b.Limit.Amount
	latest := ""
	earliest := ""
	initial := amount
	key := start.Format(time.DateOnly)
	for date, value := range b.LimitHistory {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return money.Money{}, fmt.Errorf("limit history date %q: %w", date, err)
		}
		if earliest == "" || date < earliest {
			earliest = date
			initial = value
		}
		if date <= key && date > latest {
			latest = date
			amount = value
		}
	}
	if latest == "" && earliest != "" {
		amount = initial
	}
	return money.New(amount, b.Limit.Currency), nil
}

// EvaluateRolloverView evaluates the budget's full carry chain once and returns
// bounded display history. What is dated after today counts in no period, as in the
// periods themselves. For a legacy budget without a recorded first period, the chain
// starts with the period immediately before the viewed one.
func EvaluateRolloverView(b domain.Budget, in ViewInput, covers map[string]bool) (RolloverView, error) {
	b, in = b.WithBaseCurrency(in.Base), in.follows()
	p := in.Period
	current, _ := RangeOn(b, p.Anchor, p.WeekStart, p.PayCycleAnchor)
	first, assumed := CarriedSince(b, current, p)
	var ledger NettedLedger
	if in.Ledger != nil {
		ledger = *in.Ledger
	} else {
		ledger = NewNettedLedger(in.Transactions)
	}
	// Bucket the immutable netted ledger once, instead of scanning it per period.
	spends := make(map[time.Time]money.Money)
	postedByPeriod := make(map[time.Time][]domain.Transaction)
	txnsByPeriod := make(map[time.Time][]domain.Transaction)
	for _, t := range ledger {
		if t.Date.Before(first) || !ActiveOn(b, t.Date) || !countedBy(t.Date, p.Now) {
			continue
		}
		ps, _ := RangeOn(b, t.Date, p.WeekStart, p.PayCycleAnchor)
		if ps.After(current) {
			continue
		}
		txnsByPeriod[ps] = append(txnsByPeriod[ps], t)
		amount, ok, err := ContributionChecked(WithDirectionOf(b, ps), WholeIn(t, in.Rates, b.Limit.Currency), func(id string) bool { return covers[id] })
		if err != nil {
			return RolloverView{}, err
		}
		if !ok {
			continue
		}
		postedByPeriod[ps] = append(postedByPeriod[ps], t)
		converted, err := in.Rates.Convert(amount, b.Limit.Currency)
		if err != nil {
			return RolloverView{}, fmt.Errorf("rollover contribution %q: %w", t.ID, err)
		}
		total := spends[ps]
		if total.Currency == "" {
			total = money.Zero(b.Limit.Currency)
		}
		spends[ps], err = total.Add(converted)
		if err != nil {
			return RolloverView{}, fmt.Errorf("rollover spend bucket: %w", err)
		}
	}
	var inputs []RolloverPeriod
	known := in.known()
	for start := first; !start.After(current); {
		if len(inputs) >= MaxRolloverPeriods {
			return RolloverView{}, ErrRolloverHistoryTooLong
		}
		_, end := RangeOn(b, start, p.WeekStart, p.PayCycleAnchor)
		if !end.After(start) {
			return RolloverView{}, fmt.Errorf("rollover period did not advance")
		}
		win, err := ActivePeriod(b, start, end)
		if err != nil {
			return RolloverView{}, err
		}
		if !win.Active {
			zero := money.Zero(b.Limit.Currency)
			inputs = append(inputs, RolloverPeriod{Start: start, Base: zero, Boost: zero, Spend: zero, PaidByTransfer: zero})
			start = end
			continue
		}
		base := win.Base
		boost := money.New(b.PeriodBoosts[KeyOn(b, start, p.WeekStart, p.PayCycleAnchor)], base.Currency)
		spend := spends[start]
		if spend.Currency == "" {
			spend = money.Zero(b.Limit.Currency)
		}
		periodBudget := WithDirectionOf(b, start)
		smoothingBudget := periodBudget
		smoothingBudget.CategoryIDs = ScopeOf(b, covers).CategoryIDs
		offset, _, err := SmoothingLandingItemsWithKnown(smoothingBudget, in.Recurring, postedByPeriod[start], known, win.ActiveStart, end, in.Rates)
		if err != nil {
			return RolloverView{}, fmt.Errorf("rollover smoothing: %w", err)
		}
		if offset != 0 {
			spend, err = spend.Sub(money.New(offset, spend.Currency))
			if err != nil {
				return RolloverView{}, fmt.Errorf("rollover smoothed spend: %w", err)
			}
		}
		paidByTransfer := money.Zero(b.Limit.Currency)
		if !periodBudget.IsSaving() {
			commitBudget := periodBudget
			commitBudget.CategoryIDs = ScopeOf(b, covers).CategoryIDs
			paidByTransfer, err = in.Followed.paidByTransfer(commitBudget, start, func() (money.Money, error) {
				return PaidByTransferWithAccounts(commitBudget, in.Recurring, txnsByPeriod[start], known, win.ActiveStart, end, b.Limit.Currency, in.Rates)
			})
			if err != nil {
				return RolloverView{}, fmt.Errorf("rollover transfer-paid bills: %w", err)
			}
			// What was put aside for later bills has left the budget as well: the period in which such a bill is
			// paid does not count it as spent.
			later, err := SetAsideForLater(commitBudget, in.Recurring, known, win.ActiveStart, end, b.Limit.Currency, in.Rates)
			if err == nil {
				paidByTransfer, err = paidByTransfer.Add(later)
			}
			if err != nil {
				return RolloverView{}, fmt.Errorf("rollover set-aside: %w", err)
			}
		}
		viewDay := p.Anchor
		if viewDay.IsZero() {
			viewDay = current
		}
		inputs = append(inputs, RolloverPeriod{Start: start, Base: base, Whole: win.Whole, Boost: boost, Spend: spend, PaidByTransfer: paidByTransfer, AtMost: carryPeriodsAt(b, start, viewDay)})
		start = end
	}
	chain, err := BuildRolloverChain(inputs)
	if err != nil {
		return RolloverView{}, err
	}
	out := RolloverView{Start: first, StartAssumed: assumed, Periods: len(chain), Current: chain[len(chain)-1], TotalBase: money.Zero(b.Limit.Currency), TotalSpent: money.Zero(b.Limit.Currency)}
	for _, state := range chain {
		out.TotalBase, err = out.TotalBase.Add(state.Base)
		if err != nil {
			return RolloverView{}, fmt.Errorf("rollover base total: %w", err)
		}
		out.TotalSpent, err = out.TotalSpent.Add(state.Spend)
		if err != nil {
			return RolloverView{}, fmt.Errorf("rollover spend total: %w", err)
		}
	}
	from := len(chain) - 4
	if from < 0 {
		from = 0
	}
	out.Prior = append([]RolloverPeriodState(nil), chain[from:len(chain)-1]...)
	return out, nil
}
