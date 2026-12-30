// SPDX-License-Identifier: MIT

// Package ledger derives balances and totals from accounts and transactions:
// account balances, running balances, period income/expense, net worth, and
// per-owner rollups. Cross-currency aggregates convert to the base currency of
// the supplied rate table.
//
// Pure Go, no platform dependencies; unit-tested on native Go.
package ledger

import (
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// openingBalance returns the account's opening balance normalized to its
// currency, or an error if a non-empty opening balance uses a different currency.
func openingBalance(account domain.Account) (money.Money, error) {
	bal := account.OpeningBalance
	if bal.Currency == "" {
		return money.Zero(account.Currency), nil
	}
	if bal.Currency != account.Currency {
		return money.Money{}, fmt.Errorf("ledger: account %s opening balance currency %q != account currency %q", account.ID, bal.Currency, account.Currency)
	}
	return bal, nil
}

// Countable reports whether an amount can be part of the balance of account: it is in the currency of the
// account. Every balance leaves out the others, which only a version before the checks or a damaged file can have
// saved. The app names them on every page, see kernelread/unusable, so that one
// wrong transaction does not hide the whole account, and is not left out in silence.
func Countable(account domain.Account, amount money.Money) bool {
	return amount.Currency == account.Currency
}

// Balance returns an account's opening balance plus all of its transactions that are Countable.
// Transactions for other accounts are ignored.
func Balance(account domain.Account, all []domain.Transaction) (money.Money, error) {
	return BalanceThrough(account, all, time.Time{})
}

// BalanceThrough returns an account's opening balance plus its transactions
// dated on or before through (by UTC calendar day). A zero through includes all
// transactions (#62).
func BalanceThrough(account domain.Account, all []domain.Transaction, through time.Time) (money.Money, error) {
	return balance(account, all, false, through)
}

// ClearedBalance returns an account's opening balance plus only its cleared
// transactions — the figure to reconcile against a statement. Uncleared
// transactions are excluded.
func ClearedBalance(account domain.Account, all []domain.Transaction) (money.Money, error) {
	return ClearedBalanceThrough(account, all, time.Time{})
}

// ClearedBalanceThrough returns an account's opening balance plus cleared
// transactions dated on or before through (by UTC calendar day). A zero through
// includes all cleared transactions (#60, #62).
func ClearedBalanceThrough(account domain.Account, all []domain.Transaction, through time.Time) (money.Money, error) {
	return balance(account, all, true, through)
}

func balance(account domain.Account, all []domain.Transaction, clearedOnly bool, through time.Time) (money.Money, error) {
	bal, err := openingBalance(account)
	if err != nil {
		return money.Money{}, err
	}
	hasCutoff := !through.IsZero()
	var cutoff time.Time
	if hasCutoff {
		cutoff = dateutil.CalendarDayUTC(through)
	}
	for _, t := range all {
		if t.AccountID != account.ID || clearedOnly && !t.Cleared || !Countable(account, t.Amount) {
			continue
		}
		if hasCutoff && dateutil.CalendarDayUTC(t.Date).After(cutoff) {
			continue
		}
		next, err := bal.Add(t.Amount)
		if err != nil {
			return money.Money{}, fmt.Errorf("ledger: account %s: %w", account.ID, err)
		}
		bal = next
	}
	return bal, nil
}

// FutureNet sums transactions for account dated strictly after after (by UTC
// calendar day) and returns their net amount and count (#62).
func FutureNet(account domain.Account, all []domain.Transaction, after time.Time) (money.Money, int, error) {
	zero := money.Zero(account.Currency)
	if after.IsZero() {
		return zero, 0, nil
	}
	cutoff := dateutil.CalendarDayUTC(after)
	sum := zero
	count := 0
	for _, t := range all {
		if t.AccountID != account.ID || !Countable(account, t.Amount) {
			continue
		}
		if !dateutil.CalendarDayUTC(t.Date).After(cutoff) {
			continue
		}
		next, err := sum.Add(t.Amount)
		if err != nil {
			return money.Money{}, 0, fmt.Errorf("ledger: account %s future net: %w", account.ID, err)
		}
		sum = next
		count++
	}
	return sum, count, nil
}

// AdjustmentToTarget returns the cleared adjustment needed to make current
// equal target. ok=false means no adjustment is needed or the difference cannot
// be represented as an int64 amount.
func AdjustmentToTarget(current money.Money, targetMinor int64) (money.Money, bool) {
	if current.Amount < 0 && targetMinor > math.MaxInt64+current.Amount ||
		current.Amount > 0 && targetMinor < math.MinInt64+current.Amount {
		return money.Money{}, false
	}
	delta := targetMinor - current.Amount
	if delta == 0 {
		return money.Money{}, false
	}
	return money.New(delta, current.Currency), true
}

// RunningBalances returns the cumulative balance after each of the account's
// transactions, in the order given. One that is not Countable leaves it as it was. Sort by date beforehand for a chronological
// series.
func RunningBalances(account domain.Account, ordered []domain.Transaction) ([]money.Money, error) {
	bal, err := openingBalance(account)
	if err != nil {
		return nil, err
	}
	var out []money.Money
	for _, t := range ordered {
		if t.AccountID != account.ID {
			continue
		}
		if !Countable(account, t.Amount) {
			out = append(out, bal)
			continue
		}
		next, err := bal.Add(t.Amount)
		if err != nil {
			return nil, fmt.Errorf("ledger: account %s: %w", account.ID, err)
		}
		bal = next
		out = append(out, bal)
	}
	return out, nil
}

// PeriodTotals sums non-transfer income and expense within the half-open range
// [start, end), converting each transaction to the base currency. Income is
// non-negative; expense is reduced by unlinked MoneyBack entries and may be
// negative when money back exceeds spending. Both values are in the base currency.
func PeriodTotals(all []domain.Transaction, start, end time.Time, rates currency.Rates) (income, expense money.Money, err error) {
	income = money.Zero(rates.Base)
	expense = money.Zero(rates.Base)
	for _, t := range all {
		if t.IsTransfer() || !t.CountsInReports() || t.IsBalanceCheckpoint() || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		conv, err := rates.Convert(t.Amount, rates.Base)
		if err != nil {
			return money.Money{}, money.Money{}, err
		}
		switch {
		case t.IsMoneyBack():
			if expense, err = expense.Sub(conv); err != nil {
				return money.Money{}, money.Money{}, err
			}
		case t.IsIncome():
			if income, err = income.Add(conv); err != nil {
				return money.Money{}, money.Money{}, err
			}
		case t.IsExpense():
			magnitude, err := conv.AbsChecked()
			if err != nil {
				return money.Money{}, money.Money{}, err
			}
			if expense, err = expense.Add(magnitude); err != nil {
				return money.Money{}, money.Money{}, err
			}
		}
	}
	return income, expense, nil
}

// CategorySpendSeries buckets non-transfer expense into the consecutive periods
// defined by bounds — period i is the half-open range [bounds[i], bounds[i+1]) —
// returning each category's spend per period in base-currency minor units, oldest
// first as a positive magnitude. Income and transfers are ignored, and expense
// that falls outside every period is skipped. Uncategorized expense is grouped
// under the empty-string key. Each returned slice has exactly len(bounds)-1
// entries (zero where a category had no spend in that period), so it lines up with
// insights.CategorySeries for anomaly detection. bounds must be ascending; fewer
// than two bounds yields an empty result.
func CategorySpendSeries(all []domain.Transaction, bounds []time.Time, rates currency.Rates) (map[string][]int64, error) {
	return categorySpendSeries(all, bounds, rates, nil, false)
}

// NetWorth returns net worth (assets − liabilities) along with the asset and
// liability totals, all in the base currency. Archived accounts and accounts
// excluded from net worth by choice are omitted.
// Liability amounts are reported as positive amounts owed — taken as the magnitude
// of the balance so a debt stored either negative (the sample convention) or
// positive (the "amount you owe" add form) both subtract from net worth.
func NetWorth(accounts []domain.Account, all []domain.Transaction, rates currency.Rates) (net, assets, liabilities money.Money, err error) {
	res, err := strictAccountTotals(accounts, all, rates, accountTotalsPolicy{})
	if err != nil {
		return money.Money{}, money.Money{}, money.Money{}, err
	}
	return res.Net, res.Assets, res.Liabilities, nil
}

// NetWorthSeries returns net worth as of each cutoff time, all in the base
// currency. Transactions strictly before a cutoff are counted, so passing the
// first day of successive months yields an end-of-month net-worth trend.
// Archived accounts and accounts excluded by choice are omitted, as in NetWorth.
func NetWorthSeries(accounts []domain.Account, all []domain.Transaction, cutoffs []time.Time, rates currency.Rates) ([]money.Money, error) {
	return accountValueSeries(accounts, all, cutoffs, rates, accountTotalsPolicy{}, "net worth")
}

// NetByOwner returns each owner's net worth (sum of their account balances in
// base currency) keyed by owner ID — member IDs plus domain.GroupOwnerID for
// shared accounts. Archived accounts are excluded.
//
// When an account has a non-empty OwnershipShares map, its base-currency
// balance is split across the share members via SplitBySharesChecked
// (largest-remainder Hamilton apportionment) rather than attributed wholly to
// OwnerID. Invalid ownership shares and arithmetic failures return an error.
func NetByOwner(accounts []domain.Account, all []domain.Transaction, rates currency.Rates) (map[string]money.Money, error) {
	out := make(map[string]money.Money)
	for _, a := range accounts {
		if !a.CountsInNetWorth() {
			continue
		}
		bal, err := Balance(a, all)
		if err != nil {
			return nil, err
		}
		conv, err := rates.Convert(bal, rates.Base)
		if err != nil {
			return nil, err
		}
		if a.Class == domain.ClassLiability {
			stated, signErr := liabilityContributionChecked(a, conv)
			if signErr != nil {
				return nil, signErr
			}
			if stated.Amount < 0 {
				if _, negErr := stated.NegChecked(); negErr != nil {
					return nil, fmt.Errorf("ledger: account %s liability magnitude: %w", a.ID, negErr)
				}
			}
			conv = stated
		}

		if len(a.OwnershipShares) > 0 {
			// Fractional ownership: split the base-currency amount across share holders.
			parts, err := SplitBySharesChecked(conv.Amount, a.OwnershipShares)
			if err != nil {
				return nil, fmt.Errorf("ledger: account %s ownership: %w", a.ID, err)
			}
			for memberID, part := range parts {
				cur, ok := out[memberID]
				if !ok {
					cur = money.Zero(rates.Base)
				}
				if cur, err = cur.Add(money.New(part, rates.Base)); err != nil {
					return nil, err
				}
				out[memberID] = cur
			}
		} else {
			// Binary ownership: attribute the full balance to OwnerID.
			cur, ok := out[a.OwnerID]
			if !ok {
				cur = money.Zero(rates.Base)
			}
			if cur, err = cur.Add(conv); err != nil {
				return nil, err
			}
			out[a.OwnerID] = cur
		}
	}
	return out, nil
}

// ratioPercentTrunc computes (num - denomOffset) * 100 / |denom| truncated toward
// zero without int64 overflow, falling back to big.Int only for extreme values.
func ratioPercentTrunc(a, b, denom int64) int64 {
	if diff, err := money.Sub(a, b); err == nil {
		if denom != math.MinInt64 {
			mag := denom
			if mag < 0 {
				mag = -mag
			}
			if diff >= math.MinInt64/100 && diff <= math.MaxInt64/100 {
				return diff * 100 / mag
			}
		}
	}
	num := new(big.Int).Sub(big.NewInt(a), big.NewInt(b))
	num.Mul(num, big.NewInt(100))
	den := new(big.Int).Abs(big.NewInt(denom))
	quo := new(big.Int).Quo(num, den)
	if !quo.IsInt64() {
		if quo.Sign() < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return quo.Int64()
}

// SavingsRate returns the share of income that wasn't spent, as a whole percent
// (income and expense in the same minor units). It returns 0 when income is
// non-positive (no meaningful rate), can go negative when spending exceeds
// income, and rounds to the nearest whole percent, halves away from zero, so that
// every page says the same.
func SavingsRate(income, expense int64) int {
	if income <= 0 {
		return 0
	}
	// Twice the ratio, plus or minus one half, cut off: in big numbers, so nothing overflows.
	kept := new(big.Int).Sub(big.NewInt(income), big.NewInt(expense))
	twice := new(big.Int).Mul(kept, big.NewInt(200))
	twice.Add(twice, big.NewInt(int64(kept.Sign())*income))
	pct := twice.Quo(twice, new(big.Int).Mul(big.NewInt(income), big.NewInt(2)))
	switch {
	case pct.IsInt64() && pct.Int64() <= math.MaxInt && pct.Int64() >= math.MinInt:
		return int(pct.Int64())
	case pct.Sign() < 0:
		return math.MinInt
	}
	return math.MaxInt
}

// Utilization returns credit utilization as a whole percent — how much of a
// credit limit is used — from a balance and limit (same minor units). It uses
// the magnitude of the balance (a liability owed is typically negative), rounds
// half away from zero in exact integer arithmetic, and returns ok=false when
// the limit is non-positive (no meaningful utilization).
func Utilization(balance, limit int64) (pct int, ok bool) {
	if limit <= 0 {
		return 0, false
	}
	// Exact half-away-from-zero whole percent in big.Int: no float64 precision loss
	// and safe for MinInt64 balances.
	owed := new(big.Int).Abs(big.NewInt(balance))
	lim := big.NewInt(limit)
	twice := new(big.Int).Mul(owed, big.NewInt(200))
	twice.Add(twice, lim)
	q := twice.Quo(twice, new(big.Int).Mul(lim, big.NewInt(2)))
	if !q.IsInt64() || q.Int64() > math.MaxInt {
		return math.MaxInt, true
	}
	return int(q.Int64()), true
}

// PercentChange returns the whole-percent change from prev to curr (both in the
// same minor units), with ok=false when prev is zero (no meaningful baseline).
// It divides by the magnitude of prev so the sign always reflects the real
// direction even when the baseline is negative — e.g. a net worth moving from
// -100 to -50 is a +50% improvement, not a decline. The result truncates toward
// zero, matching integer division.
func PercentChange(curr, prev int64) (pct int64, ok bool) {
	if prev == 0 {
		return 0, false
	}
	return ratioPercentTrunc(curr, prev, prev), true
}
