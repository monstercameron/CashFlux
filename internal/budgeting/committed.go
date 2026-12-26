// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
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
	// Smoothed is true when this is what the period sets aside for a yearly or quarterly bill,
	// rather than a directly-expected recurring charge (XC4).
	Smoothed bool
}

// CommittedWithRates is the FX-aware committed calculation. Recurring amounts
// and smoothing accruals are converted into the budget's remaining currency;
// missing rates and arithmetic overflow are returned as errors.
func CommittedWithRates(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, remaining money.Money, start, end time.Time, rates currency.Rates) (CommittedResult, error) {
	cur := remaining.Currency
	var committedRaw int64
	var items []CommittedItem
	claimed := make([]bool, len(posted))
	convert := func(amount int64, from, id string) (int64, error) {
		mag, err := money.Abs(amount)
		if err != nil {
			return 0, fmt.Errorf("recurring %q amount: %w", id, err)
		}
		converted, err := rates.Convert(money.New(mag, from), cur)
		if err != nil {
			return 0, fmt.Errorf("convert recurring %q to %s: %w", id, cur, err)
		}
		return converted.Amount, nil
	}
	for _, r := range recurrings {
		if !r.Active() || !r.Amount.IsNegative() || r.CategoryID == "" || !budget.TracksCategory(r.CategoryID) {
			continue
		}
		mag, err := money.Abs(r.Amount.Amount)
		if err != nil {
			return CommittedResult{}, fmt.Errorf("recurring %q magnitude: %w", r.ID, err)
		}
		if mag == 0 {
			continue
		}
		if r.Smooths() {
			// Also in the period the bill lands in: it is paid from what was set aside, and this
			// period puts its own part aside like every other.
			whole, err := convert(mag, r.Amount.Currency, r.ID)
			if err != nil {
				return CommittedResult{}, err
			}
			part, err := smoothing.SetAside(money.New(whole, cur), r.Cadence, start, end)
			if err != nil {
				return CommittedResult{}, fmt.Errorf("recurring %q set-aside: %w", r.ID, err)
			}
			committedRaw, err = money.Add(committedRaw, part.Amount)
			if err != nil {
				return CommittedResult{}, fmt.Errorf("sum committed recurring amounts: %w", err)
			}
			items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: part, Due: smoothing.NextFrom(r, start), Smoothed: true})
			continue
		}
		days := smoothing.OccurrencesIn(r, start, end)
		expected := len(days)
		if expected == 0 {
			continue
		}
		postedCount, err := claimPostedMatchesWithRates(budget, posted, claimed, r, mag, expected, start, end, rates)
		if err != nil {
			return CommittedResult{}, err
		}
		notPosted := expected - postedCount
		if notPosted <= 0 {
			continue
		}
		converted, err := convert(mag, r.Amount.Currency, r.ID)
		if err != nil {
			return CommittedResult{}, err
		}
		amount, err := money.Mul(converted, int64(notPosted))
		if err != nil {
			return CommittedResult{}, fmt.Errorf("scale recurring %q commitment: %w", r.ID, err)
		}
		committedRaw, err = money.Add(committedRaw, amount)
		if err != nil {
			return CommittedResult{}, fmt.Errorf("sum committed recurring amounts: %w", err)
		}
		items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: money.New(amount, cur), Due: days[postedCount]})
	}
	rem := remaining.Amount
	if rem <= 0 {
		return CommittedResult{Required: money.New(committedRaw, cur), Committed: money.Zero(cur), Free: remaining, Items: items}, nil
	}
	committed := committedRaw
	if committed > rem {
		committed = rem
	}
	return CommittedResult{Required: money.New(committedRaw, cur), Committed: money.New(committed, cur), Free: money.New(rem-committed, cur), Items: items}, nil
}

// CommittedResult splits a budget's remaining money into the part already
// spoken-for by recurring commitments this period (Committed) and the part
// genuinely free to spend (Free). Committed + Free always equals Remaining, so
// the meter's committed segment and the "free" figure reconcile exactly.
type CommittedResult struct {
	// Required is the full outstanding amount, before clipping to available
	// funds for the meter. Remaining minus Required can reveal a shortfall.
	Required money.Money
	// Committed is remaining money already claimed by recurring items expected
	// this period but not yet posted, plus what is set aside for later bills.
	Committed money.Money
	// Free is Remaining minus Committed (never below zero unless Remaining is
	// itself negative, i.e. the budget is already over).
	Free money.Money
	// Items enumerates each commitment for the explainer caption.
	Items []CommittedItem
}

// amountTolerance is the minor-unit slack allowed when matching a posted
// transaction to an expected recurring charge (v1: exact category + amount within
// 1% of the recurring's magnitude, minimum 1 unit).
func amountTolerance(magnitude int64) int64 {
	tol := magnitude / 100
	if tol < 1 {
		tol = 1
	}
	return tol
}

// countPostedMatches counts posted expense transactions in [start, end) that plausibly
// settle recurring r: a tracked-category expense whose magnitude is within tolerance of
// the recurring's amount. Split lines are matched per-line against the tracked category.
func countPostedMatches(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, mag int64, start, end time.Time) int {
	n, _ := countPostedMatchesWithRates(budget, posted, r, mag, start, end, currency.Rates{Base: r.Amount.Currency})
	return n
}

func countPostedMatchesWithRates(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, mag int64, start, end time.Time, rates currency.Rates) (int, error) {
	contributions, err := postedContributions(budget, posted, r, mag, start, end, rates)
	return len(contributions), err
}

// claimPostedMatchesWithRates matches at most limit unclaimed posted
// transactions to recurring schedule r, preferring description/label matches
// before falling back to same-category-and-amount matches (#138). Outgoing
// transfer legs (e.g. checking → auto loan payments) also settle matching bills
// when their amount is within tolerance and they plausibly identify the bill.
// Each matched transaction index is marked claimed so one posting never clears
// two bills.
func claimPostedMatchesWithRates(budget domain.Budget, posted []domain.Transaction, claimed []bool, r domain.Recurring, mag int64, limit int, start, end time.Time, rates currency.Rates) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	tol := amountTolerance(mag)
	labelNorm := strings.ToLower(strings.TrimSpace(r.Label))
	var labelMatches []int
	var amountMatches []int
	for i, t := range posted {
		if i < len(claimed) && claimed[i] {
			continue
		}
		if !dateutil.InRange(t.Date, start, end) {
			continue
		}
		if t.IsTransfer() {
			if !t.Amount.IsNegative() {
				continue
			}
			full, err := t.Amount.AbsChecked()
			if err != nil {
				return 0, err
			}
			if !withinBillTolerance(r, full, mag, tol, rates) {
				continue
			}
			if matchesBillLabel(labelNorm, t) {
				labelMatches = append(labelMatches, i)
			} else if matchesTransferBill(r, t) {
				amountMatches = append(amountMatches, i)
			}
			continue
		}
		_, ok, err := ContributionChecked(budget, t, nil)
		if err != nil {
			return 0, err
		}
		if !ok {
			continue
		}
		candidate := domain.Budget{CategoryID: r.CategoryID, Direction: budget.Direction}
		full, ok, err := ContributionChecked(candidate, t, nil)
		if err != nil {
			return 0, err
		}
		if !ok {
			continue
		}
		if !withinBillTolerance(r, full, mag, tol, rates) {
			continue
		}
		if matchesBillLabel(labelNorm, t) {
			labelMatches = append(labelMatches, i)
		} else {
			amountMatches = append(amountMatches, i)
		}
	}
	count := 0
	for _, idx := range append(labelMatches, amountMatches...) {
		if count >= limit {
			break
		}
		if idx < len(claimed) {
			claimed[idx] = true
		}
		count++
	}
	return count, nil
}

func withinBillTolerance(r domain.Recurring, full money.Money, mag, tol int64, rates currency.Rates) bool {
	converted, known, err := inCurrencyOf(r, full, rates)
	if err != nil || !known {
		return false
	}
	delta, err := money.Sub(converted.Amount, mag)
	if err != nil {
		return false
	}
	difference, err := money.Abs(delta)
	if err != nil {
		return false
	}
	return difference <= tol
}

func matchesBillLabel(labelNorm string, t domain.Transaction) bool {
	if labelNorm == "" {
		return false
	}
	for _, field := range []string{t.Note, t.Desc, t.Payee} {
		norm := strings.ToLower(strings.TrimSpace(field))
		if norm != "" && (strings.Contains(norm, labelNorm) || strings.Contains(labelNorm, norm)) {
			return true
		}
	}
	return false
}

func matchesTransferBill(r domain.Recurring, t domain.Transaction) bool {
	if r.CategoryID != "" && t.CategoryID == r.CategoryID {
		return true
	}
	return t.BillAccountID != "" && (t.BillAccountID == r.AccountID || t.BillAccountID == t.TransferAccountID)
}

// inCurrencyOf converts a posted payment into the currency of a bill. known is false without an exchange
// rate: then nobody can say whether it paid the bill, so the bill still counts as open.
func inCurrencyOf(bill domain.Recurring, paid money.Money, rates currency.Rates) (converted money.Money, known bool, err error) {
	converted, err = rates.Convert(paid, bill.Amount.Currency)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		return money.Money{}, false, nil
	}
	return converted, err == nil, err
}

func postedContributions(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, mag int64, start, end time.Time, rates currency.Rates) ([]money.Money, error) {
	tol := amountTolerance(mag)
	labelNorm := strings.ToLower(strings.TrimSpace(r.Label))
	var out []money.Money
	for _, t := range posted {
		if !dateutil.InRange(t.Date, start, end) {
			continue
		}
		if t.IsTransfer() {
			if !t.Amount.IsNegative() {
				continue
			}
			full, err := t.Amount.AbsChecked()
			if err != nil {
				return nil, err
			}
			if !withinBillTolerance(r, full, mag, tol, rates) {
				continue
			}
			if matchesBillLabel(labelNorm, t) || matchesTransferBill(r, t) {
				out = append(out, full)
			}
			continue
		}
		// Membership and validity are decided by the shared contribution rule before
		// matching the full recurring charge. The offset uses only the owned portion.
		amount, ok, err := ContributionChecked(budget, t, nil)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		candidate := domain.Budget{CategoryID: r.CategoryID, Direction: budget.Direction}
		full, ok, err := ContributionChecked(candidate, t, nil)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		converted, known, err := inCurrencyOf(r, full, rates)
		if err != nil {
			return nil, fmt.Errorf("match recurring %q contribution: %w", r.ID, err)
		}
		if !known {
			continue
		}
		delta, err := money.Sub(converted.Amount, mag)
		if err != nil {
			return nil, err
		}
		difference, err := money.Abs(delta)
		if err != nil {
			return nil, err
		}
		if difference <= tol {
			out = append(out, amount)
		}
	}
	return out, nil
}
