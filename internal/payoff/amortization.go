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
	// MoreMonths and Ahead say how the first payment is not like the others. MoreMonths is for how many months of
	// interest it is charged besides its own, at once and without interest on interest: those in which nothing was
	// charged, or -1 when its own month is charged already. Ahead was paid toward it before and is not in Balance
	// any more; it is below zero when more than Payment is asked for.
	MoreMonths int
	Ahead      int64
	// Restated is what the interest that is booked with the first payment differs from that of those months, because
	// they had other rates or the payment moves an older charge. It can be more than all of it, so that the interest is below zero.
	Restated int64
	// First is the date of the first payment, which is one month after the interest starts to run.
	First time.Time
	// On is the day on which that payment is really due, when it is late or somebody moved it. The others are counted
	// from First. Zero means First.
	On time.Time
	// DueDay is the day of the month of the payments, 1 to 31, for a First that falls in a month
	// without that day. Zero means the day of First.
	DueDay int
	// Later are the rates that take over from APRPercent, by payment. A loan with a Term gets a new level
	// payment with each of them, for what is owed then and the payments that are left; without one Payment
	// stays what it is.
	Later []RateStep
}

// RateStep is a yearly rate in percent that holds from a payment on. The first payment is 1.
type RateStep struct {
	Payment    int
	APRPercent float64 // float: the rate as the account stores it, read as a decimal number
}

// stepAt returns the rate that begins with a payment.
func stepAt(later []RateStep, payment int) (RateStep, bool) {
	for _, step := range later {
		if step.Payment == payment {
			return step, true
		}
	}
	return RateStep{}, false
}

// lastStep is the payment with which the last of the rates begins that come within some payments, or 1.
func lastStep(later []RateStep, months int) int {
	last := 1
	for _, step := range later {
		if step.Payment <= months {
			last = max(last, step.Payment)
		}
	}
	return last
}

// Schedule is how a loan is paid off, one row per payment.
//
// Every payment is its interest plus its principal, the principals add up to the balance, and Paid is
// the balance plus Interest. formal/lean/CashFlux/Amortize.lean proves it, also for a rate that changes
// on the way. While a payment is below the interest its principal is below zero.
type Schedule struct {
	Rows []AmortRow
	// Payment is the regular payment without the extra. The last one can differ. Final is what it is
	// after the last change of the rate, and the same as Payment without one.
	Payment, Final int64
	// Interest and Paid are the totals of the rows.
	Interest, Paid int64
	// Clears is false when the debt does not end: the payment does not cover the interest once the rate
	// changes no more, and there are no rows, or a hundred years are not enough.
	Clears bool
	// Short is the first payment, and its interest, that shows that. Both are zero when Clears.
	Short Shortfall
}

// Shortfall is a payment from which on a debt never goes down, and the interest it does not exceed.
type Shortfall struct {
	Payment  int
	Interest int64
}

// Summary holds the totals and end date of a loan payoff without allocating per-month rows.
type Summary struct {
	Payment   int64
	Final     int64
	Interest  int64
	Paid      int64
	Months    int
	LastDate  time.Time
	Clears    bool
	AtBalance int64 // remaining balance after payment atMonth, or 0 when cleared by then
	Short     Shortfall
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
		first, err := forMonths(rate, l.MoreMonths)
		if err != nil {
			return Schedule{}, Summary{}, err
		}
		if out.Payment, err = LevelPaymentAfter(l.Balance, l.APRPercent, l.Term, first); err != nil {
			return Schedule{}, Summary{}, err
		}
	}
	out.Final = out.Payment
	want, err := money.Add(out.Payment, max(0, l.Extra))
	if err != nil {
		return Schedule{}, Summary{}, fmt.Errorf("payoff: monthly payment: %w", err)
	}
	months := MaxPaymentMonths
	if l.Term > 0 {
		months = min(l.Term, MaxPaymentMonths)
	}
	sum := Summary{Payment: out.Payment}
	balance, settles := l.Balance, lastStep(l.Later, months)
	if l.MoreMonths != 0 || l.Ahead != 0 || l.Restated != 0 {
		settles = max(settles, 2) // the first payment says nothing about the others
	}
	for i := 0; i < months && balance > 0; i++ {
		if step, changes := stepAt(l.Later, i+1); changes {
			if rate, err = monthlyRate(step.APRPercent); err != nil {
				return Schedule{}, Summary{}, err
			}
			if l.Term > 0 {
				if out.Final, err = LevelPayment(balance, step.APRPercent, l.Term-i); err != nil {
					return Schedule{}, Summary{}, err
				}
				if want, err = money.Add(out.Final, max(0, l.Extra)); err != nil {
					return Schedule{}, Summary{}, fmt.Errorf("payoff: monthly payment: %w", err)
				}
			}
		}
		charged, pays := rate, want
		if i == 0 {
			if charged, err = forMonths(rate, l.MoreMonths); err != nil {
				return Schedule{}, Summary{}, err
			}
			if pays, err = money.Sub(want, l.Ahead); err != nil {
				return Schedule{}, Summary{}, fmt.Errorf("payoff: first payment: %w", err)
			}
		}
		interest, err := charged.Of(balance, money.RoundHalfAwayFromZero)
		if err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: interest: %w", err)
		}
		if i == 0 {
			if interest, err = money.Add(interest, l.Restated); err != nil {
				return Schedule{}, Summary{}, fmt.Errorf("payoff: first interest: %w", err)
			}
		}
		if i+1 == settles && pays <= interest {
			// The debt never goes down any more.
			short := Shortfall{Payment: i + 1, Interest: interest}
			return Schedule{Payment: out.Payment, Final: out.Final, Short: short}, Summary{Payment: out.Payment, Final: out.Final, Short: short}, nil
		}
		principal, err := money.Sub(pays, interest)
		if err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: principal: %w", err)
		}
		if principal >= balance || i+1 == l.Term {
			principal = balance
		}
		paid, err := money.Add(principal, interest)
		if err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: payment: %w", err)
		}
		if balance, err = money.Sub(balance, principal); err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: balance: %w", err)
		}
		if out.Interest, err = money.Add(out.Interest, interest); err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: total interest: %w", err)
		}
		if out.Paid, err = money.Add(out.Paid, paid); err != nil {
			return Schedule{}, Summary{}, fmt.Errorf("payoff: total paid: %w", err)
		}
		date := PaymentDate(l.First, l.DueDay, i)
		if i == 0 && !l.On.IsZero() {
			date = l.On
		}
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
	sum.Final, sum.Interest, sum.Paid, sum.Clears = out.Final, out.Interest, out.Paid, out.Clears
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
	rate, err := monthlyRate(aprPercent)
	if err != nil {
		return 0, err
	}
	return LevelPaymentAfter(balance, aprPercent, months, rate)
}

// LevelPaymentAfter is LevelPayment when first is charged with the first payment (MonthsAt), and not the interest of one
// month. What is owed after that payment then falls to zero with the others.
func LevelPaymentAfter(balance int64, aprPercent float64, months int, first money.Rate) (int64, error) {
	if balance <= 0 || months <= 0 {
		return 0, nil
	}
	rate, err := monthlyRate(aprPercent)
	if err != nil {
		return 0, err
	}
	one, _ := money.NewRate(1, 1)
	// It is as if this much of the balance were owed and only its own month charged.
	as, err := first.Add(one).Div(rate.Add(one))
	if err != nil {
		return 0, err
	}
	if rate.Sign() == 0 {
		return equalParts(balance, as, months)
	}
	minusOne, _ := money.NewRate(-1, 1)
	growth, err := rate.Add(one).Pow(months)
	if err != nil {
		return 0, err
	}
	share, err := rate.Mul(growth).Div(growth.Add(minusOne))
	if err != nil {
		return 0, err
	}
	owing, err := as.Of(balance, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("payoff: level payment: %w", err)
	}
	payment, err := share.Mul(as).Of(balance, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, fmt.Errorf("payoff: level payment: %w", err)
	}
	least, err := MinimumPayment(owing, aprPercent)
	return max(payment, least), err
}

// equalParts is a part of a balance in equal payments, rounded up.
func equalParts(balance int64, part money.Rate, months int) (int64, error) {
	one, err := money.NewRate(1, int64(months))
	if err != nil {
		return 0, err
	}
	return part.Mul(one).Of(balance, money.RoundCeiling)
}

// MonthsAt is what is charged for months together that have a yearly rate in percent each. A negative one counts as zero.
func MonthsAt(aprPercents []float64) (money.Rate, error) { // float: the rates as the account stores them, read as decimal numbers
	var sum money.Rate
	for _, apr := range aprPercents {
		rate, err := monthlyRate(apr)
		if err != nil {
			return money.Rate{}, err
		}
		sum = sum.Add(rate)
	}
	return sum, nil
}

// forMonths is the rate that a payment is charged for its own month and some more, or for one less.
func forMonths(monthly money.Rate, more int) (money.Rate, error) {
	if more == 0 {
		return monthly, nil
	}
	months, err := money.NewRate(int64(max(0, 1+more)), 1)
	return monthly.Mul(months), err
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

// PaymentDate is the date of a payment, counted from the first one. A payment day that a month does
// not have falls on its last day, and the one after it is back on its own day.
func PaymentDate(first time.Time, day, months int) time.Time {
	if day <= 0 {
		day = first.Day()
	}
	month := time.Date(first.Year(), first.Month()+time.Month(months), 1, first.Hour(), first.Minute(), first.Second(), first.Nanosecond(), first.Location())
	last := month.AddDate(0, 1, -1).Day()
	return month.AddDate(0, 0, min(day, last)-1)
}
