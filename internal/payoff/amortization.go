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

// Summary holds the totals and end date of a loan payoff without allocating per-month rows.
type Summary struct {
	Payment   int64
	Interest  int64
	Paid      int64
	Months    int
	LastDate  time.Time
	Clears    bool
	AtBalance int64 // remaining balance after payment atMonth, or 0 when cleared by then
}

// Amortize works out every payment of a loan. A month's interest is rounded to the nearest minor
// unit, as a lender books it, and the last payment takes the difference, so the balance ends at
// exactly zero. An error means a rate that is no number, or an amount that does not fit.
func Amortize(l Loan) (Schedule, error) {
	out, _, err := amortize(l, 0, true)
	return out, err
}

// Summarize computes the same totals, payment count, end date, and balance after payment atMonth
// as Amortize without allocating the schedule rows.
func Summarize(l Loan, atMonth int) (Summary, error) {
	_, sum, err := amortize(l, atMonth, false)
	return sum, err
}

func amortize(l Loan, atMonth int, keepRows bool) (Schedule, Summary, error) {
	if l.Balance <= 0 {
		return Schedule{Clears: true}, Summary{Clears: true}, nil
	}
	rate, err := monthlyRate(l.APRPercent)
	if err != nil {
		return Schedule{}, Summary{}, err
	}
	out := Schedule{Payment: l.Payment}
	if l.Payment == 0 && l.Term > 0 {
		if out.Payment, err = LevelPayment(l.Balance, l.APRPercent, l.Term); err != nil {
			return Schedule{}, Summary{}, err
		}
	}
	sum := Summary{Payment: out.Payment}
	want, err := money.Add(out.Payment, max(0, l.Extra))
	if err != nil {
		return Schedule{}, Summary{}, fmt.Errorf("payoff: monthly payment: %w", err)
	}
	months := MaxPaymentMonths
	if l.Term > 0 {
		months = min(l.Term, MaxPaymentMonths)
	}
	balance := l.Balance
	for i := 0; i < months && balance > 0; i++ {
		interest, err := rate.Of(balance, money.RoundHalfAwayFromZero)
		if err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: interest: %w", err)
		}
		if i == 0 && want <= interest {
			return out, sum, nil // the debt never goes down
		}
		principal := want - interest
		if principal >= balance || i+1 == l.Term {
			principal = balance
		}
		paid, err := money.Add(principal, interest)
		if err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: payment: %w", err)
		}
		balance -= principal
		if out.Interest, err = money.Add(out.Interest, interest); err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: total interest: %w", err)
		}
		if out.Paid, err = money.Add(out.Paid, paid); err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: total paid: %w", err)
		}
		date := paymentDate(l.First, l.DueDay, i)
		sum.Months = i + 1
		sum.LastDate = date
		if atMonth > 0 && i+1 == atMonth {
			sum.AtBalance = balance
		}
		if keepRows {
			out.Rows = append(out.Rows, AmortRow{
				PaymentNo: i + 1, Date: date,
				PaymentMinor: paid, PrincipalMinor: principal, InterestMinor: interest, BalanceMinor: balance,
			})
		}
	}
	out.Clears = balance == 0
	sum.Interest, sum.Paid, sum.Clears = out.Interest, out.Paid, out.Clears
	if atMonth <= 0 || sum.Months <= atMonth {
		sum.AtBalance = 0
	}
	return out, sum, nil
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
