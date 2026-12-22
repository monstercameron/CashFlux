// SPDX-License-Identifier: MIT

// Package loanview prepares checked amortization facts for installment-loan cards.
package loanview

import (
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// Input provides the saved account and current editable loan-card values.
type Input struct {
	Account    domain.Account
	Balance    money.Money
	BalanceErr error
	TermMonths int
	ExtraText  string
	Now        time.Time
}

// Result contains amortization schedules and their summaries, with explicit source/input state.
type Result struct {
	Balance      money.Money
	BalanceKnown bool
	BalanceErr   error
	TermMonths   int
	// Remaining is how many payments are left. Without a start date the whole term counts from today,
	// and FromStart is false.
	Remaining int
	FromStart bool
	// TermErr is why there is no schedule: ErrPastTerm, a term out of range, or figures that cannot be
	// calculated with.
	TermErr                                  error
	ExtraMinor                               int64
	ExtraErr                                 error
	BaseRows, ExtraRows                      []payoff.AmortRow
	MonthlyPayment, TotalInterest, TotalPaid int64
	PayoffDate                               time.Time
	ExtraInterest, InterestSaved             int64
	MonthsSaved                              int
	ExtraPayoffDate                          time.Time
}

// ErrPastTerm means that the term of a loan has ended while something is still owed.
var ErrPastTerm = errors.New("loanview: the loan is past its term but still has a balance")

// Prepare works out the rest of a loan from what is owed today: level payments over the months that
// are left of its term, with and without an extra amount each month. The first payment is the next one
// after now. The extra is read exactly, in minor units of the account's currency.
func Prepare(in Input) Result {
	a := in.Account
	cur := a.Currency
	if cur == "" {
		cur = in.Balance.Currency
	}
	out := Result{Balance: in.Balance, BalanceErr: in.BalanceErr, BalanceKnown: in.BalanceErr == nil, TermMonths: in.TermMonths}
	if in.BalanceErr != nil {
		return out
	}
	if out.Balance.Amount < 0 {
		var err error
		out.Balance, err = out.Balance.AbsChecked()
		if err != nil {
			out.BalanceErr = err
			out.BalanceKnown = false
			return out
		}
	}
	term := in.TermMonths
	if term <= 0 || term > payoff.MaxPaymentMonths {
		out.TermErr = fmt.Errorf("loanview: term must be between 1 and %d months", payoff.MaxPaymentMonths)
		return out
	}
	if out.Balance.Amount <= 0 {
		return out
	}
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	out.Remaining = term
	if left, known := payoff.RemainingMonths(term, a.OriginationDate, in.Now); known {
		out.Remaining, out.FromStart = left, true
	}
	if out.Remaining == 0 {
		out.TermErr = ErrPastTerm
		return out
	}
	apr, _ := a.RateAPR()
	loan := payoff.Loan{Balance: out.Balance.Amount, APRPercent: apr, Term: out.Remaining}
	loan.First, loan.DueDay = nextPayment(a, in.Now)
	base, err := payoff.Amortize(loan)
	if err != nil {
		out.TermErr = err
		return out
	}
	out.BaseRows, out.MonthlyPayment = base.Rows, base.Rows[0].PaymentMinor
	out.TotalInterest, out.TotalPaid = base.Interest, base.Paid
	out.PayoffDate = base.Rows[len(base.Rows)-1].Date
	if in.ExtraText != "" {
		extra, err := money.ParseMinor(in.ExtraText, currency.Decimals(cur))
		if err != nil {
			out.ExtraErr = err
			return out
		}
		if extra < 0 {
			out.ExtraErr = fmt.Errorf("loanview: extra payment must not be negative")
			return out
		}
		out.ExtraMinor = extra
	}
	if out.ExtraMinor > 0 {
		loan.Extra = out.ExtraMinor
		faster, err := payoff.Amortize(loan)
		if err != nil {
			out.ExtraErr = err
			return out
		}
		out.ExtraRows, out.ExtraInterest = faster.Rows, faster.Interest
		out.ExtraPayoffDate = faster.Rows[len(faster.Rows)-1].Date
		out.MonthsSaved = len(base.Rows) - len(faster.Rows)
		out.InterestSaved = base.Interest - faster.Interest
	}
	return out
}

// nextPayment is the first payment date after now, and the day of the month of the payments: the due
// day of the account, or else the day the loan started, or else today's day.
func nextPayment(a domain.Account, now time.Time) (time.Time, int) {
	today := dateutil.DayStart(now)
	day := a.DueDayOfMonth
	if day <= 0 && !a.OriginationDate.IsZero() {
		day = a.OriginationDate.Day()
	}
	if day <= 0 {
		day = today.Day()
	}
	for month := dateutil.MonthStart(today); ; month = dateutil.AddMonths(month, 1) {
		last := month.AddDate(0, 1, -1).Day()
		if due := month.AddDate(0, 0, min(day, last)-1); due.After(today) {
			return due, day
		}
	}
}
