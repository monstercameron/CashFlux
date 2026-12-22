// SPDX-License-Identifier: MIT

// Package payoff computes debt-payoff projections: given a balance owed, an
// annual interest rate, and a fixed monthly payment, it simulates the month-by-
// month paydown and reports how long it takes and how much interest accrues.
//
// Amounts are integer minor units (e.g. cents); rates are annual percentages
// (e.g. 19.99 for 19.99% APR). Pure Go, no platform dependencies; unit-tested on
// native Go. The planning UI calls into here.
package payoff

// Result summarizes a payoff projection.
type Result struct {
	Months        int   // months until the balance reaches zero
	TotalInterest int64 // total interest accrued over the payoff, in minor units
	TotalPaid     int64 // principal + interest paid, in minor units
}

// MinimumViablePayment is MinimumPayment for callers that show nothing when it cannot be worked out;
// it is 0 then.
func MinimumViablePayment(balance int64, aprPercent float64) int64 {
	payment, err := MinimumPayment(balance, aprPercent)
	if err != nil {
		return 0
	}
	return payment
}

// Project works out how long a fixed monthly payment takes to pay off a balance, and what it costs in
// interest. It returns ok=false when the payment never pays it off, or takes more than a hundred
// years. A balance of zero or less is already paid.
func Project(balance int64, aprPercent float64, payment int64) (Result, bool) {
	if balance <= 0 {
		return Result{}, true
	}
	if payment <= 0 {
		return Result{}, false
	}
	out, err := Amortize(Loan{Balance: balance, APRPercent: aprPercent, Payment: payment})
	if err != nil || !out.Clears {
		return Result{}, false
	}
	return Result{Months: len(out.Rows), TotalInterest: out.Interest, TotalPaid: out.Paid}, true
}
