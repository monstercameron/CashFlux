// SPDX-License-Identifier: MIT

package budgeting

import (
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
	// Smoothed is true when this is an off-period sinking-fund set-aside (XC3)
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
			if smoothing.LandsIn(r, start, end) {
				continue
			}
			accrual := smoothing.MonthlyAccrual(r)
			if accrual <= 0 {
				continue
			}
			converted, err := convert(accrual, r.Amount.Currency, r.ID)
			if err != nil {
				return CommittedResult{}, err
			}
			periodAccrual, err := PeriodEquivalent(money.New(converted, cur), domain.PeriodMonthly, budget.Period)
			if err != nil {
				return CommittedResult{}, fmt.Errorf("scale recurring %q set-aside to budget period: %w", r.ID, err)
			}
			committedRaw, err = money.Add(committedRaw, periodAccrual.Amount)
			if err != nil {
				return CommittedResult{}, fmt.Errorf("sum committed recurring amounts: %w", err)
			}
			items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: periodAccrual, Smoothed: true})
			continue
		}
		expected := len(smoothing.OccurrencesIn(r, start, end))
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
		items = append(items, CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: money.New(amount, cur)})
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
	// this period but not yet posted, plus smoothed off-period set-asides.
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

// abs64 returns the absolute value of a signed minor-unit amount.
func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// Committed derives the committed-vs-free split for a budget over its own period
// [start, end). It maps each recurring whose category the budget tracks to the
// amount still expected this period:
//
//   - A non-smoothed recurring contributes its expected occurrences in the period
//     minus those already posted (matched by tracked category + amount within
//     tolerance), each at the recurring's magnitude.
//   - A smoothed annual/quarterly recurring (XC3) contributes its virtual monthly
//     set-aside as committed in OFF periods; in its landing period it contributes
//     nothing (the accrued fund offsets the large posted charge elsewhere).
//
// remaining is the budget's remaining money for the period (limit minus spent).
// Committed is capped so it never exceeds a positive remaining; Free is the
// balance. When remaining is zero or negative (budget met or over), Committed is
// zero and Free carries the remaining as-is.
func Committed(budget domain.Budget, recurrings []domain.Recurring, posted []domain.Transaction, remaining money.Money, start, end time.Time) CommittedResult {
	cur := remaining.Currency

	var committedRaw int64
	var items []CommittedItem
	claimed := make([]bool, len(posted))
	for _, r := range recurrings {
		if r.CategoryID == "" || !budget.TracksCategory(r.CategoryID) {
			continue
		}
		mag := abs64(r.Amount.Amount)
		if mag == 0 {
			continue
		}

		if r.Smooths() {
			if smoothing.LandsIn(r, start, end) {
				continue // landing period — fund covers it, no committed set-aside
			}
			accrual := smoothing.MonthlyAccrual(r)
			if accrual <= 0 {
				continue
			}
			committedRaw += accrual
			items = append(items, CommittedItem{
				RecurringID: r.ID, Label: r.Label,
				Amount: money.New(accrual, cur), Smoothed: true,
			})
			continue
		}

		expected := len(smoothing.OccurrencesIn(r, start, end))
		if expected == 0 {
			continue
		}
		postedCount, _ := claimPostedMatchesWithRates(budget, posted, claimed, r, mag, expected, start, end, currency.Rates{Base: r.Amount.Currency})
		notPosted := expected - postedCount
		if notPosted <= 0 {
			continue
		}
		amt := mag * int64(notPosted)
		committedRaw += amt
		items = append(items, CommittedItem{
			RecurringID: r.ID, Label: r.Label,
			Amount: money.New(amt, cur), Smoothed: false,
		})
	}

	rem := remaining.Amount
	if rem <= 0 {
		// Budget met or over: nothing is "free to commit"; carry remaining as free.
		return CommittedResult{
			Committed: money.Zero(cur),
			Free:      remaining,
			Items:     items,
		}
	}
	committed := committedRaw
	if committed > rem {
		committed = rem
	}
	return CommittedResult{
		Committed: money.New(committed, cur),
		Free:      money.New(rem-committed, cur),
		Items:     items,
	}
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
// before falling back to same-category-and-amount matches (#138). Each matched
// transaction index is marked claimed so one posting never clears two bills.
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
		converted, err := rates.Convert(full, r.Amount.Currency)
		if err != nil {
			return 0, fmt.Errorf("match recurring %q contribution: %w", r.ID, err)
		}
		delta, err := money.Sub(converted.Amount, mag)
		if err != nil {
			return 0, err
		}
		difference, err := money.Abs(delta)
		if err != nil {
			return 0, err
		}
		if difference > tol {
			continue
		}
		descNorm := strings.ToLower(strings.TrimSpace(t.Note))
		if labelNorm != "" && descNorm != "" && (strings.Contains(descNorm, labelNorm) || strings.Contains(labelNorm, descNorm)) {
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

func postedContributions(budget domain.Budget, posted []domain.Transaction, r domain.Recurring, mag int64, start, end time.Time, rates currency.Rates) ([]money.Money, error) {
	tol := amountTolerance(mag)
	var out []money.Money
	for _, t := range posted {
		if !dateutil.InRange(t.Date, start, end) {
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
		converted, err := rates.Convert(full, r.Amount.Currency)
		if err != nil {
			return nil, fmt.Errorf("match recurring %q contribution: %w", r.ID, err)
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
