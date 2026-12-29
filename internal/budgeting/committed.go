// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// CommittedItem is one recurring's contribution to a budget's committed total,
// kept for explainability (the "no black boxes" rule) — the row can name each
// commitment, e.g. "Netflix $16" or "set-aside for Insurance $50".
type CommittedItem struct {
	// RecurringID is the recurring cash flow this commitment comes from.
	RecurringID string
	// Label is the recurring's plain-English label.
	Label string
	// Amount is the still-to-come amount this period (positive magnitude).
	Amount money.Money
	// Due is the first day the bill is still to be paid. For a set-aside it can be in a later period.
	Due time.Time
	// Payments are what Amount is made of, by day and in its currency. They are only known with StillDue.
	Payments []OpenPayment
	// Interest is what the bill counts less, because the budget has that much interest and fees on its debt in what was spent
	// already. The payment of the bill covers it. It has no currency when there is none.
	Interest money.Money
	// Smoothed is true when this is what the period sets aside for a yearly or quarterly bill,
	// rather than a directly-expected recurring charge (XC4).
	Smoothed bool
}

// CommittedWithRates is the FX-aware committed calculation. Recurring amounts
// and smoothing accruals are converted into the budget's remaining currency;
// missing rates and arithmetic overflow are returned as errors.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func CommittedWithRates(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, remaining money.Money, start, end time.Time, rates currency.Rates) (CommittedResult, error) {
	return CommittedWithAccounts(budget, recurrings, posted, Known{}, remaining, start, end, rates, nil)
}

// CommittedWithAccounts is CommittedWithRates with account metadata so outgoing
// transfers to non-liability accounts (such as savings transfers) cannot settle
// recurring bills unless explicitly linked. ask says what is still to be paid of a bill; without it only the
// payments of these days are known.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func CommittedWithAccounts(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, remaining money.Money, start, end time.Time, rates currency.Rates, ask StillDue) (CommittedResult, error) {
	return counterOf(budget, known.Accounts).committed(recurrings, posted, known, remaining, start, end, rates, ask)
}

func (one billCounter) committed(recurrings []domain.Recurring, posted []domain.Transaction, known Known, remaining money.Money, start, end time.Time, rates currency.Rates, ask StillDue) (CommittedResult, error) {
	cur := remaining.Currency
	bills, interest, err := one.pay(recurrings, posted, known, start, end, cur, rates)
	if err != nil {
		return CommittedResult{}, err
	}
	paidByTransferRaw, transferItems, err := transferred(bills, cur)
	if err != nil {
		return CommittedResult{}, err
	}
	var committedRaw int64
	var items []CommittedItem
	for _, bill := range bills {
		if !bill.Active() || txnclassify.PaysArchived(bill.Recurring, known.Accounts) {
			continue // nothing more is asked for, and what was paid is above
		}
		var item CommittedItem
		if bill.Smooths() {
			item, err = setAsideItem(bill.Recurring, start, end, cur, rates)
			if err == nil && !item.Amount.IsPositive() {
				continue
			}
		} else {
			item, err = bill.paid.openItem(bill.Recurring, cur, rates, ask, interest)
		}
		if err != nil {
			return CommittedResult{}, err
		}
		if !bill.Smooths() && !item.Amount.IsPositive() {
			continue
		}
		if committedRaw, err = money.Add(committedRaw, item.Amount.Amount); err != nil {
			return CommittedResult{}, fmt.Errorf("sum committed recurring amounts: %w", err)
		}
		items = append(items, item)
	}
	afterTransfer, err := PeriodLeft(remaining, money.New(paidByTransferRaw, cur))
	if err != nil {
		return CommittedResult{}, fmt.Errorf("deduct transfer-paid recurring amounts: %w", err)
	}
	if afterTransfer.Amount <= 0 {
		return CommittedResult{
			Required:            money.New(committedRaw, cur),
			PaidByTransfer:      money.New(paidByTransferRaw, cur),
			PaidByTransferItems: transferItems,
			Committed:           money.Zero(cur),
			Free:                afterTransfer,
			Items:               items,
		}, nil
	}
	committed := committedRaw
	if committed > afterTransfer.Amount {
		committed = afterTransfer.Amount
	}
	return CommittedResult{
		Required:            money.New(committedRaw, cur),
		PaidByTransfer:      money.New(paidByTransferRaw, cur),
		PaidByTransferItems: transferItems,
		Committed:           money.New(committed, cur),
		Free:                money.New(afterTransfer.Amount-committed, cur),
		Items:               items,
	}, nil
}

// PeriodLeft returns what a period truly left: its remaining amount less any
// recurring bills of that period that were paid by transfer. A zero
// paidByTransfer with an empty currency is treated as zero in remaining's
// currency. Negative transfer-paid amounts are rejected.
func PeriodLeft(remaining, paidByTransfer money.Money) (money.Money, error) {
	if paidByTransfer.Amount < 0 {
		return money.Money{}, fmt.Errorf("period leftover: transfer-paid bills must be non-negative")
	}
	if paidByTransfer.Amount == 0 && paidByTransfer.Currency == "" {
		return remaining, nil
	}
	return remaining.Sub(paidByTransfer)
}

// StatusLeft returns what an evaluated budget status truly left: its remaining
// amount less any recurring bills of that period that were paid by transfer,
// and less what a period that is over put aside for later bills.
func StatusLeft(s Status) (money.Money, error) {
	if s.Error != nil {
		return money.Money{}, s.Error
	}
	if s.CommitmentError != nil {
		return money.Money{}, s.CommitmentError
	}
	left, err := PeriodLeft(s.Remaining, s.Committed.PaidByTransfer)
	if err != nil || s.Committed.SetAside.IsZero() {
		return left, err
	}
	return left.Sub(s.Committed.SetAside)
}

// SetAsideForLater adds up what a budget put aside from start to before end for its bills that are spread
// over months, in one currency. A period that is over does not have it left: the period in which such a bill
// is paid does not count it as spent, because it is paid from this.
func SetAsideForLater(budget domain.Budget, recurrings []domain.Recurring, accounts []domain.Account, start, end time.Time, code string, rates currency.Rates) (money.Money, error) {
	return counterOf(budget, accounts).setAsideForLater(recurrings, start, end, code, rates)
}

func (one billCounter) setAsideForLater(recurrings []domain.Recurring, start, end time.Time, code string, rates currency.Rates) (money.Money, error) {
	return one.setAsideForLaterAt(recurrings, start, end, time.Time{}, code, rates)
}

func (one billCounter) setAsideForLaterAt(recurrings []domain.Recurring, start, end, now time.Time, code string, rates currency.Rates) (money.Money, error) {
	total := money.Zero(code)
	for _, r := range recurrings {
		if !r.HasSpread() {
			continue
		}
		if end.After(start) && splitAcrossMonths(r, start, end.AddDate(0, 0, -1)) {
			for segStart := start; segStart.Before(end); {
				segEnd := time.Date(segStart.Year(), segStart.Month()+1, 1, 0, 0, 0, 0, time.UTC)
				if end.Before(segEnd) {
					segEnd = end
				}
				part, err := one.setAsideForLaterAt([]domain.Recurring{r}, segStart, segEnd, now, code, rates)
				if err == nil {
					total, err = total.Add(part)
				}
				if err != nil {
					return money.Money{}, err
				}
				segStart = segEnd
			}
			continue
		}
		if !one.counts(billForPeriod(r, start, end)) {
			continue
		}
		part, err := setAsideForPeriodAt(r, start, end, now, code, rates)
		if err == nil {
			total, err = total.Add(part)
		}
		if err != nil {
			return money.Money{}, fmt.Errorf("recurring %q set-aside: %w", r.ID, err)
		}
	}
	return total, nil
}

// spreadCheckDay returns the day that decides whether a spread bill puts aside for [start, end):
// today for the running period, otherwise the last day of the period.
func spreadCheckDay(start, end, now time.Time) time.Time {
	if !now.IsZero() && !now.Before(start) && now.Before(end) {
		return dateutil.CalendarDayUTC(now)
	}
	return end.AddDate(0, 0, -1)
}

// setAsideForPeriod returns what a spread bill puts aside in [start, end) using the amount that held
// during those days (PastAmounts / AmountOn). A multi-month window whose price changed across months
// sums calendar month by calendar month so earlier months keep their own price.
func setAsideForPeriod(r domain.Recurring, start, end time.Time, code string, rates currency.Rates) (money.Money, error) {
	return setAsideForPeriodAt(r, start, end, time.Time{}, code, rates)
}

func setAsideForPeriodAt(r domain.Recurring, start, end, now time.Time, code string, rates currency.Rates) (money.Money, error) {
	if !end.After(start) {
		return money.Zero(code), nil
	}
	if !r.SpreadOn(spreadCheckDay(start, end, now)) {
		return money.Zero(code), nil
	}
	last := end.AddDate(0, 0, -1)
	if !splitAcrossMonths(r, start, last) {
		whole, err := r.AmountOn(last).AbsChecked()
		if err == nil {
			whole, err = rates.Convert(whole, code)
		}
		if err != nil {
			return money.Money{}, err
		}
		began, firstDue := r.SpreadFirstCycle()
		return smoothing.FirstCycle(whole, r.Cadence, began, firstDue, start, end)
	}
	total := money.Zero(code)
	for segStart := start; segStart.Before(end); {
		segEnd := time.Date(segStart.Year(), segStart.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		if end.Before(segEnd) {
			segEnd = end
		}
		part, err := setAsideForPeriodAt(r, segStart, segEnd, now, code, rates)
		if err == nil {
			total, err = total.Add(part)
		}
		if err != nil {
			return money.Money{}, err
		}
		segStart = segEnd
	}
	return total, nil
}

func splitAcrossMonths(r domain.Recurring, start, last time.Time) bool {
	if start.Year() == last.Year() && start.Month() == last.Month() {
		return false
	}
	sDay, lDay := dateutil.CalendarDayUTC(start), dateutil.CalendarDayUTC(last)
	inRange := func(t time.Time) bool {
		until := dateutil.CalendarDayUTC(t)
		return !until.Before(sDay) && until.Before(lDay)
	}
	for _, past := range r.PastAmounts {
		if inRange(past.Until) {
			return true
		}
	}
	for _, past := range r.PastCategories {
		if inRange(past.Until) {
			return true
		}
	}
	for _, past := range r.PastAccounts {
		if inRange(past.Until) {
			return true
		}
	}
	return false
}

// PaidByTransferWithAccounts sums recurring bills of budget in [start, end)
// that were settled by outgoing transfer legs, converted to targetCurrency.
// Unlike CommittedWithAccounts, it ignores unpaid bills and set-asides so
// ended periods still know what was paid by transfer while reporting nothing
// still to come.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func PaidByTransferWithAccounts(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, targetCurrency string, rates currency.Rates) (money.Money, error) {
	paid, _, err := paidByTransferWithAccounts(budget, recurrings, posted, known, start, end, targetCurrency, rates)
	return paid, err
}

func paidByTransferWithAccounts(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, targetCurrency string, rates currency.Rates) (money.Money, []CommittedItem, error) {
	bills, _, err := counterOf(budget, known.Accounts).pay(recurrings, posted, known, start, end, targetCurrency, rates)
	if err != nil {
		return money.Money{}, nil, err
	}
	paid, items, err := transferred(bills, targetCurrency)
	if err != nil {
		return money.Money{}, nil, err
	}
	return money.New(paid, targetCurrency), items, nil
}

// transferred adds up what transfers paid for bills, and names the bills.
func transferred(bills []countedBill, code string) (total int64, items []CommittedItem, err error) {
	for _, bill := range bills {
		if bill.paid.byTransfer <= 0 {
			continue
		}
		if total, err = money.Add(total, bill.paid.byTransfer); err != nil {
			return 0, nil, fmt.Errorf("sum transfer-paid recurring amounts: %w", err)
		}
		items = append(items, bill.paid.item(bill.Recurring, code))
	}
	return total, items, nil
}

// setAsideItem is what the days from start to before end put aside for a bill that is spread over months, also when it lands
// in them: it is paid from what was set aside, and they put their own part aside like all others.
func setAsideItem(r domain.Recurring, start, end time.Time, code string, rates currency.Rates) (CommittedItem, error) {
	part, err := setAsideForPeriod(r, start, end, code, rates)
	if err != nil {
		return CommittedItem{}, fmt.Errorf("recurring %q set-aside: %w", r.ID, err)
	}
	return CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: part, Due: smoothing.NextFrom(r, start), Smoothed: true}, nil
}

// PartitionCommitted splits remaining money into the meter's committed segment,
// the meter's free figure, and the signed free-after-obligations figure once
// unpaid recurring bills (required) and transfer-paid bills (paidByTransfer)
// are deducted. Mirrors CashFlux.Budgets (committedHeld, freeMeter, freeSigned):
// committed + paidByTransfer + free == remaining and
// required + paidByTransfer + freeSigned == remaining.
func PartitionCommitted(remaining, required, paidByTransfer int64) (committed, free, freeSigned int64, err error) {
	if required < 0 || paidByTransfer < 0 {
		return 0, 0, 0, fmt.Errorf("committed obligations must be non-negative")
	}
	afterTransfer, err := money.Sub(remaining, paidByTransfer)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("deduct transfer-paid bills: %w", err)
	}
	freeSigned, err = money.Sub(afterTransfer, required)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("deduct required bills: %w", err)
	}
	if afterTransfer <= 0 {
		return 0, afterTransfer, freeSigned, nil
	}
	committed = required
	if committed > afterTransfer {
		committed = afterTransfer
	}
	free, err = money.Sub(afterTransfer, committed)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("compute free money after committed: %w", err)
	}
	return committed, free, freeSigned, nil
}

// CommittedResult splits a budget's remaining money into what is already
// settled by outgoing bill transfers (PaidByTransfer), what is spoken for by
// recurring commitments still due this period (Committed), and what is
// genuinely free to spend (Free). Committed + PaidByTransfer + SetAside + Free always
// equals Remaining, so the meter segments and the "free" figure reconcile
// exactly.
type CommittedResult struct {
	// Required is the full outstanding unpaid amount, before clipping to
	// available funds for the meter. Remaining minus PaidByTransfer minus
	// Required can reveal a shortfall.
	Required money.Money
	// PaidByTransfer is the amount of recurring bills this period settled by
	// outgoing transfer legs (e.g., checking → auto loan). Because transfers
	// are excluded from spending totals, keeping this amount deducted prevents
	// paying a bill by transfer from freeing its budget room again.
	PaidByTransfer money.Money
	// SetAside is what a period that is over put aside for bills of later periods. It is in Remaining and
	// not in Free. A running period has it in Required and Committed, and no amount here.
	SetAside money.Money
	// Committed is remaining money (after PaidByTransfer) already claimed by
	// recurring items expected this period but not yet posted, plus what is
	// set aside for later bills.
	Committed money.Money
	// Free is Remaining minus PaidByTransfer minus Committed (never below zero
	// unless Remaining minus PaidByTransfer is itself negative).
	Free money.Money
	// Items enumerates each still-unpaid commitment for the explainer caption.
	Items []CommittedItem
	// PaidByTransferItems enumerates each recurring bill settled by outgoing
	// transfer this period so explainers can name the bills behind PaidByTransfer.
	PaidByTransferItems []CommittedItem
}

type postedMatch struct {
	index      int
	isTransfer bool
	amount     money.Money
}

// claimPostedMatchesWithRates matches at most limit unclaimed posted
// expenses to recurring schedule r, preferring description/label matches
// before falling back to same-category-and-amount matches (#138). Outgoing
// transfer legs (e.g. checking → auto loan payments) also settle matching bills
// when their amount is within tolerance, they satisfy account/destination rules,
// and they explicitly or strictly identify the bill; their converted total is
// returned in transferPaid so the budget keeps that money deducted from Free.
// Transfers to the debt that the bill pays are not looked at here: debtBill.paidTo adds those up.
// All transfers that pay the bill are matched, also one that is late or early and comes on top of the payment
// of these days: all of that money left, and none of it is in the spending.
// Each matched transaction index is marked claimed so one posting never clears
// two bills.
func claimPostedMatchesWithRates(budget domain.Budget, posted []domain.Transaction, claimed []bool, accounts map[string]domain.Account, categories []domain.Category, debt debtBill, r domain.Recurring, limit int, start, end time.Time, targetCurrency string, rates currency.Rates) (int, int64, error) {
	var expenseLabelMatches []postedMatch
	var transferLabelMatches []postedMatch
	var expenseAmountMatches []postedMatch
	var transferAmountMatches []postedMatch
	for i, t := range posted {
		if i < len(claimed) && claimed[i] {
			continue
		}
		if !dateutil.InRange(t.Date, start, end) {
			continue
		}
		if t.IsTransfer() {
			if debt.id != "" && t.TransferAccountID == debt.id || !ownsTransactionScope(budget, t) {
				continue // debt.paidTo has it, or it is somebody else's
			}
			matched, byLabel := txnclassify.TransferPays(r, t, accounts)
			if !matched {
				continue
			}
			full, err := transferWorth(t, posted, targetCurrency, rates)
			if currency.NoRate(err) {
				continue // nobody can say whether it paid the bill, so the bill still counts as open
			}
			if err != nil {
				return 0, 0, err
			}
			if !withinBillTolerance(r, full, t.Date, rates) {
				continue
			}
			m := postedMatch{index: i, isTransfer: true, amount: full}
			if byLabel {
				transferLabelMatches = append(transferLabelMatches, m)
			} else {
				transferAmountMatches = append(transferAmountMatches, m)
			}
			continue
		}
		if t.IsMoneyBack() || debt.id != "" && (t.AccountID == debt.id || lookback.PaidWithDebt(accounts[t.AccountID], t, nameOf(categories, t.CategoryID))) {
			continue // what is charged on a debt never pays its bill, and the interest of another one does not either
		}
		_, ok, err := ContributionChecked(budget, t, nil)
		if err != nil {
			return 0, 0, err
		}
		if !ok {
			continue
		}
		candidate := domain.Budget{CategoryID: r.CategoryID, Direction: budget.Direction}
		full, ok, err := ContributionChecked(candidate, t, nil)
		if err != nil {
			return 0, 0, err
		}
		if !ok {
			continue
		}
		if !withinBillTolerance(r, full, t.Date, rates) {
			continue
		}
		m := postedMatch{index: i}
		if txnclassify.HasNameOf(t, r) {
			expenseLabelMatches = append(expenseLabelMatches, m)
		} else {
			expenseAmountMatches = append(expenseAmountMatches, m)
		}
	}
	candidates := make([]postedMatch, 0, len(expenseLabelMatches)+len(transferLabelMatches)+len(expenseAmountMatches)+len(transferAmountMatches))
	candidates = append(candidates, expenseLabelMatches...)
	candidates = append(candidates, transferLabelMatches...)
	candidates = append(candidates, expenseAmountMatches...)
	candidates = append(candidates, transferAmountMatches...)
	count := 0
	var transferPaid int64
	for _, m := range candidates {
		if count >= limit && !m.isTransfer {
			continue
		}
		if m.isTransfer {
			converted, err := rates.Convert(m.amount, targetCurrency)
			if err != nil {
				return 0, 0, fmt.Errorf("convert transfer-paid recurring %q to %s: %w", r.ID, targetCurrency, err)
			}
			transferPaid, err = money.Add(transferPaid, converted.Amount)
			if err != nil {
				return 0, 0, fmt.Errorf("sum transfer-paid recurring %q: %w", r.ID, err)
			}
		}
		if m.index < len(claimed) {
			claimed[m.index] = true
		}
		count++
	}
	return min(count, limit), transferPaid, nil
}
