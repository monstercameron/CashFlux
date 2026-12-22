// SPDX-License-Identifier: MIT

package payoff

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// AmortRow is one month's entry in a fixed-rate amortization schedule.
// All monetary fields are integer minor units (e.g. cents for USD).
// BalanceMinor is the remaining principal after this payment is applied.
type AmortRow struct {
	PaymentNo      int
	Date           time.Time
	PaymentMinor   int64
	PrincipalMinor int64
	InterestMinor  int64
	BalanceMinor   int64
}

// MaxPaymentMonths bounds a schedule at a hundred years. It is a backstop for a payment that only just
// exceeds the interest, and not a realistic term.
const MaxPaymentMonths = 1200

// Loan is one debt that is paid off with a payment every month.
type Loan struct {
	// Balance is the amount owed, in minor units.
	Balance int64
	// APRPercent is the yearly interest rate in percent. Each month a twelfth of it is charged. A
	// negative rate counts as zero.
	APRPercent float64
	// Term is the number of payments. Zero means that Payment is paid until nothing is owed.
	Term int
	// Payment is what is paid each month. Zero with a Term means the level payment of that term.
	Payment int64
	// Extra is paid each month on top of Payment.
	Extra int64
	// First is the date of the first payment, which is one month after the interest starts to run.
	First time.Time
	// DueDay is the day of the month of the payments, 1 to 31, for a First that falls in a month
	// without that day. Zero means the day of First.
	DueDay int
}

// Schedule is how a loan is paid off, one row per payment.
//
// Every payment is its interest plus its principal, the principals add up to the balance, and Paid is
// the balance plus Interest. formal/lean/CashFlux/Amortize.lean proves it.
type Schedule struct {
	Rows []AmortRow
	// Payment is the regular payment without the extra. The last one can differ.
	Payment int64
	// Interest and Paid are the totals of the rows.
	Interest, Paid int64
	// Clears is false when the debt does not end: the payment does not cover the first month's
	// interest, and there are no rows, or a hundred years are not enough.
	Clears bool
}

// Amortize works out every payment of a loan. A month's interest is rounded to the nearest minor
// unit, as a lender books it, and the last payment takes the difference, so the balance ends at
// exactly zero. An error means a rate that is no number, or an amount that does not fit.
func Amortize(l Loan) (Schedule, error) {
	if l.Balance <= 0 {
		return Schedule{Clears: true}, nil
	}
	rate, err := monthlyRate(l.APRPercent)
	if err != nil {
		return Schedule{}, err
	}
	out := Schedule{Payment: l.Payment}
	if l.Payment == 0 && l.Term > 0 {
		if out.Payment, err = LevelPayment(l.Balance, l.APRPercent, l.Term); err != nil {
			return Schedule{}, err
		}
	}
	want, err := money.Add(out.Payment, max(0, l.Extra))
	if err != nil {
		return Schedule{}, fmt.Errorf("payoff: monthly payment: %w", err)
	}
	months := MaxPaymentMonths
	if l.Term > 0 {
		months = min(l.Term, MaxPaymentMonths)
	}
	balance := l.Balance
	for i := 0; i < months && balance > 0; i++ {
		interest, err := rate.Of(balance, money.RoundHalfAwayFromZero)
		if err != nil {
			return Schedule{}, fmt.Errorf("payoff: interest: %w", err)
		}
		if i == 0 && want <= interest {
			return out, nil // the debt never goes down
		}
		principal := want - interest
		if principal >= balance || i+1 == l.Term {
			principal = balance
		}
		paid, err := money.Add(principal, interest)
		if err != nil {
			return Schedule{}, fmt.Errorf("payoff: payment: %w", err)
		}
		balance -= principal
		if out.Interest, err = money.Add(out.Interest, interest); err != nil {
			return Schedule{}, fmt.Errorf("payoff: total interest: %w", err)
		}
		if out.Paid, err = money.Add(out.Paid, paid); err != nil {
			return Schedule{}, fmt.Errorf("payoff: total paid: %w", err)
		}
		out.Rows = append(out.Rows, AmortRow{
			PaymentNo: i + 1, Date: paymentDate(l.First, l.DueDay, i),
			PaymentMinor: paid, PrincipalMinor: principal, InterestMinor: interest, BalanceMinor: balance,
		})
	}
	out.Clears = balance == 0
	return out, nil
}

// LevelPayment is the equal monthly payment that pays off a balance in the given number of months:
// balance × r(1+r)ⁿ / ((1+r)ⁿ − 1), worked out exactly and rounded once to the nearest minor unit. It
// is always more than the first month's interest. Without interest it is the balance in equal parts,
// rounded up.
func LevelPayment(balance int64, aprPercent float64, months int) (int64, error) {
	if balance <= 0 || months <= 0 {
		return 0, nil
	}
	rate, err := monthlyRate(aprPercent)
	if err != nil {
		return 0, err
	}
	if rate.Sign() == 0 {
		return money.CeilDiv(balance, int64(months))
	}
	one, _ := money.NewRate(1, 1)
	minusOne, _ := money.NewRate(-1, 1)
	growth, err := rate.Add(one).Pow(months)
	if err != nil {
		return 0, err
	}
	share, err := rate.Mul(growth).Div(growth.Add(minusOne))
	if err != nil {
		return 0, err
	}
	payment, err := share.Of(balance, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("payoff: level payment: %w", err)
	}
	least, err := MinimumPayment(balance, aprPercent)
	return max(payment, least), err
}

// MinimumPayment is the smallest monthly payment that ends the debt: one minor unit more than the
// first month's interest, which is the largest. It is 0 when nothing is owed.
func MinimumPayment(balance int64, aprPercent float64) (int64, error) {
	if balance <= 0 {
		return 0, nil
	}
	rate, err := monthlyRate(aprPercent)
	if err != nil {
		return 0, err
	}
	interest, err := rate.Of(balance, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("payoff: interest: %w", err)
	}
	return money.Add(interest, 1)
}

// monthlyRate is a twelfth of a yearly rate in percent, exactly.
func monthlyRate(aprPercent float64) (money.Rate, error) {
	yearly, err := money.Percent(aprPercent)
	if err != nil {
		return money.Rate{}, fmt.Errorf("payoff: interest rate: %w", err)
	}
	if yearly.Sign() < 0 {
		return money.Rate{}, nil
	}
	twelve, _ := money.NewRate(12, 1)
	return yearly.Div(twelve)
}

// paymentDate is the date of a payment, counted from the first one. A payment day that a month does
// not have falls on its last day, and the one after it is back on its own day.
func paymentDate(first time.Time, day, months int) time.Time {
	if day <= 0 {
		day = first.Day()
	}
	month := time.Date(first.Year(), first.Month()+time.Month(months), 1, first.Hour(), first.Minute(), first.Second(), first.Nanosecond(), first.Location())
	last := month.AddDate(0, 1, -1).Day()
	return month.AddDate(0, 0, min(day, last)-1)
}

// AmortizeFixed is the schedule of a loan with equal payments over a term, starting on the date of
// the first payment. It is nil when there is no term or the figures cannot be worked out.
func AmortizeFixed(balanceMinor int64, aprPct float64, termMonths int, start time.Time) []AmortRow {
	return AmortizeWithExtra(balanceMinor, aprPct, termMonths, 0, start)
}

// AmortizeWithExtra is AmortizeFixed with an amount on top of every payment, which ends the loan
// earlier and never later than its term.
func AmortizeWithExtra(balanceMinor int64, aprPct float64, termMonths int, extraPerMonthMinor int64, start time.Time) []AmortRow {
	if termMonths <= 0 {
		return nil
	}
	out, err := Amortize(Loan{Balance: balanceMinor, APRPercent: aprPct, Term: termMonths, Extra: extraPerMonthMinor, First: start})
	if err != nil {
		return nil
	}
	return out.Rows
}

// AmortSummary returns headline statistics for a completed amortization
// schedule: the total interest paid, the total amount paid (principal +
// interest), and the date of the last payment. If rows is empty, all values are
// their zero values and payoffDate is the zero time.Time.
func AmortSummary(rows []AmortRow) (totalInterestMinor, totalPaidMinor int64, payoffDate time.Time) {
	for _, row := range rows {
		totalInterestMinor += row.InterestMinor
		totalPaidMinor += row.PaymentMinor
		payoffDate = row.Date
	}
	return totalInterestMinor, totalPaidMinor, payoffDate
}

// RemainingMonths reports how many scheduled payments a loan has left at `now`,
// given its term and when it originated (C204).
//
// It counts WHOLE elapsed months from origination, so a loan originated on the
// 15th has used one payment on the following 15th, not on the 1st. The result is
// clamped to [0, termMonths]: a loan past its term has nothing left rather than a
// negative count, and a loan whose origination is in the future has its full term
// rather than more than it.
//
// ok is false when the inputs cannot answer the question — no term, or no
// origination date. Callers must treat that as "we do not know" and ask for the
// missing field, never as "zero months remain", which would render as a loan
// that is already paid off.
func RemainingMonths(termMonths int, origination, now time.Time) (int, bool) {
	if termMonths <= 0 || origination.IsZero() {
		return 0, false
	}
	elapsed := wholeMonthsBetween(origination, now)
	if elapsed < 0 {
		elapsed = 0
	}
	left := termMonths - elapsed
	if left < 0 {
		left = 0
	}
	return left, true
}

// PaymentsMade is RemainingMonths' complement: how many of the term's payments
// have come due. Clamped to [0, termMonths] for the same reasons.
func PaymentsMade(termMonths int, origination, now time.Time) (int, bool) {
	left, ok := RemainingMonths(termMonths, origination, now)
	if !ok {
		return 0, false
	}
	return termMonths - left, true
}

// wholeMonthsBetween counts complete calendar months from a to b. The day of
// month decides the boundary: Jan 15 → Feb 14 is zero whole months, Jan 15 →
// Feb 15 is one.
func wholeMonthsBetween(a, b time.Time) int {
	months := (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
	if b.Day() < a.Day() {
		months--
	}
	return months
}

// AmortizeAtPayment is the schedule of a debt that is paid with a fixed amount every month, like a
// credit card, with the first payment one month after start. It is nil when that amount never pays
// the debt off.
func AmortizeAtPayment(balanceMinor int64, aprPct float64, paymentMinor int64, start time.Time) []AmortRow {
	if paymentMinor <= 0 {
		return nil
	}
	out, err := Amortize(Loan{Balance: balanceMinor, APRPercent: aprPct, Payment: paymentMinor, First: paymentDate(start, 0, 1), DueDay: start.Day()})
	if err != nil || !out.Clears {
		return nil
	}
	return out.Rows
}
