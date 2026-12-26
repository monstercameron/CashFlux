// SPDX-License-Identifier: MIT

// Package roundups is the pure logic for virtual round-up accrual (TX11).
//
// Each expense on a participating account "rounds up" to the next whole dollar;
// the accumulated spare change becomes a goal earmark on a weekly/monthly sweep.
// The accrual is VIRTUAL: it never mutates a transaction and never moves real
// money. It is a deterministic function over the transaction stream and the
// transaction-links (XC1/XC2), so it is fully explainable — every contributing
// transaction is listed — and unit-testable on native Go (no syscall/js).
package roundups

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// DollarMinor is the round-up granularity: the next whole dollar (100 cents).
const DollarMinor int64 = 100

// Delta returns the spare-change minor units needed to round the magnitude of
// amount up to the next multiple of step. Exact multiples and non-positive
// steps return 0. Computing the remainder before taking the magnitude avoids
// int64 negation overflow on math.MinInt64.
func Delta(amount, step int64) int64 {
	if step <= 0 {
		return 0
	}
	rem := amount % step
	if rem < 0 {
		rem = -rem
	}
	if rem == 0 {
		return 0
	}
	return step - rem
}

// ExpenseDelta returns the spare-change minor units accrued by a signed
// transaction amount rounded up to step. Only negative amounts (expenses)
// accrue spare change; zero and positive amounts (income) return 0.
func ExpenseDelta(amount, step int64) int64 {
	if amount >= 0 {
		return 0
	}
	return Delta(amount, step)
}

// Contribution is one transaction's spare-change contribution to the jar, kept
// for the determinism/explainability rule (list the contributing txns).
type Contribution struct {
	TxnID      string
	Payee      string
	Date       time.Time
	SpendCents int64 // the expense magnitude in minor units
	RoundCents int64 // the spare change accrued (ceil-to-dollar minus spend)
}

// Accrual is the result of an accrual pass: the running jar total plus the
// contributing transactions and the currency the total is expressed in.
type Accrual struct {
	TotalCents    int64
	Contributions []Contribution
	Currency      string
}

// HasSpareChange reports whether anything accrued.
func (a Accrual) HasSpareChange() bool { return a.TotalCents > 0 }

// MinRateDays is how long round-ups must have been running before a rate can be
// projected from them (EC-13).
//
// Sixty days. "This goal finishes seven weeks sooner" is a promise, and a
// promise extrapolated from a fortnight of spare change is a fantasy — one
// holiday week of shopping would double the rate and halve the estimate.
const MinRateDays = 60

// MonthlyRateCents is the spare change this household actually accrues per
// month, and whether that is knowable yet.
//
// It is the OBSERVED rate rather than a theoretical one: how much rounded up in
// the window, scaled to a month. A rate nobody has sustained is not a rate, so
// too short a window and too few contributions both report false rather than a
// confident number — the honest failure for a figure whose whole job is to set
// an expectation.
func (a Accrual) MonthlyRateCents(days int) (int64, bool) {
	if days < MinRateDays || a.TotalCents <= 0 || len(a.Contributions) < MinRateDays/10 {
		return 0, false
	}
	rate, err := money.MulDiv(a.TotalCents, 30, int64(days), money.RoundTowardZero)
	if err != nil {
		return 0, false
	}
	return rate, true
}

// MonthsSooner is how much earlier a goal lands once the round-up rate is added
// to what is already being put aside.
//
// remainingCents is what is left to save and monthlyCents is the current
// contribution. It reports false when the answer would not be a fact: nothing
// being contributed at all (the goal has no date to bring forward), or a rate so
// small it changes nothing — "0 months sooner" dressed up as an accelerator is
// worse than saying nothing.
func MonthsSooner(remainingCents, monthlyCents, rateCents int64) (int, bool) {
	if remainingCents <= 0 || monthlyCents <= 0 || rateCents <= 0 {
		return 0, false
	}
	before := ceilDiv(remainingCents, monthlyCents)
	var after int64
	if combined, err := money.Add(monthlyCents, rateCents); err != nil {
		// monthlyCents + rateCents exceeds MaxInt64 >= remainingCents, so
		// ceil(remainingCents / (monthlyCents + rateCents)) is exactly 1.
		after = 1
	} else {
		after = ceilDiv(remainingCents, combined)
	}
	diff := before - after
	if diff <= 0 || diff > int64(math.MaxInt) {
		return 0, false
	}
	return int(diff), true
}

// ceilDiv rounds up without overflowing int64 on a+b-1, because a goal is not
// reached until the last incomplete month has actually happened.
func ceilDiv(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	q, err := money.CeilDiv(a, b)
	if err != nil {
		return 0
	}
	return q
}

// AccrueStep computes the virtual round-up jar for the window (since, now] at
// rounding granularity step (in minor units):
//
//   - Only expenses count — income, transfers, and balance checkpoints are skipped
//     (transfers move money you already had; balance corrections are not spending).
//   - Only participating accounts count. An empty participating set means "all
//     accounts participate", the friendly default before the user narrows it.
//   - Refund-paired transactions (XC2) are skipped on both sides: a refunded
//     purchase should not seed the jar with spare change that was handed back.
//   - Exact multiples of step (round-up delta of 0) contribute nothing and are
//     not listed — there is no spare change to accrue.
//   - Returns money.ErrCurrencyMismatch if contributing expenses mix currencies,
//     and money.ErrOverflow if the running jar total exceeds int64.
//
// since is exclusive and now is inclusive, so a transaction dated exactly on the
// last sweep stamp is not double-counted by the next sweep.
func AccrueStep(txns []domain.Transaction, step int64, participating map[string]bool, links []domain.TxnLink, since, now time.Time) (Accrual, error) {
	out := Accrual{}
	if step <= 0 {
		return out, nil
	}
	for _, t := range txns {
		if !t.IsExpense() || t.IsBalanceCheckpoint() {
			continue
		}
		if len(participating) > 0 && !participating[t.AccountID] {
			continue
		}
		if !t.Date.After(since) || t.Date.After(now) {
			continue
		}
		if _, paired := txnlinks.PairOf(t.ID, links); paired {
			continue
		}
		delta := Delta(t.Amount.Amount, step)
		if delta <= 0 {
			continue
		}
		cur := strings.ToUpper(strings.TrimSpace(t.Amount.Currency))
		if out.Currency == "" {
			out.Currency = cur
		} else if cur != "" && out.Currency != cur {
			return Accrual{}, fmt.Errorf("roundups: %w: %q vs %q", money.ErrCurrencyMismatch, out.Currency, cur)
		}
		next, err := money.Add(out.TotalCents, delta)
		if err != nil {
			return Accrual{}, fmt.Errorf("roundups: total: %w", err)
		}
		spend, err := money.Abs(t.Amount.Amount)
		if err != nil {
			spend = math.MaxInt64
		}
		out.TotalCents = next
		out.Contributions = append(out.Contributions, Contribution{
			TxnID: t.ID, Payee: t.Payee, Date: t.Date,
			SpendCents: spend, RoundCents: delta,
		})
	}
	return out, nil
}

// Accrue computes the virtual round-up jar for the window (since, now] using
// DollarMinor (100 minor units). Expenses in currencies other than the first
// contributing currency are skipped rather than added across currencies.
func Accrue(txns []domain.Transaction, participating map[string]bool, links []domain.TxnLink, since, now time.Time) Accrual {
	out := Accrual{}
	for _, t := range txns {
		if !t.IsExpense() || t.IsBalanceCheckpoint() {
			continue
		}
		if len(participating) > 0 && !participating[t.AccountID] {
			continue
		}
		if !t.Date.After(since) || t.Date.After(now) {
			continue
		}
		if _, paired := txnlinks.PairOf(t.ID, links); paired {
			continue
		}
		delta := Delta(t.Amount.Amount, DollarMinor)
		if delta <= 0 {
			continue
		}
		cur := strings.ToUpper(strings.TrimSpace(t.Amount.Currency))
		if out.Currency == "" {
			out.Currency = cur
		} else if cur != "" && out.Currency != cur {
			continue
		}
		next, err := money.Add(out.TotalCents, delta)
		if err != nil {
			break
		}
		spend, err := money.Abs(t.Amount.Amount)
		if err != nil {
			spend = math.MaxInt64
		}
		out.TotalCents = next
		out.Contributions = append(out.Contributions, Contribution{
			TxnID: t.ID, Payee: t.Payee, Date: t.Date,
			SpendCents: spend, RoundCents: delta,
		})
	}
	return out
}
