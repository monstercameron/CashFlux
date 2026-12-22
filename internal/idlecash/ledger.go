// SPDX-License-Identifier: MIT

package idlecash

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// LedgerInputs are the household records the idle-cash figure is derived from.
type LedgerInputs struct {
	Accounts []domain.Account
	// Balances holds each account's booked balance. An account missing from it makes
	// the liquid total unavailable.
	Balances map[string]money.Money
	// Transactions and Settled say which bills are paid. Without them none is.
	Transactions []domain.Transaction
	Settled      bills.Settled
	Recurring    []domain.Recurring
	Goals        []domain.Goal
	// Earmarks are the transfers that somebody decided on and has not made.
	Earmarks []domain.Earmark
	// Keep is the cash that the household wants to have at all times. The zero value is none.
	Keep money.Money
	// Rates converts every figure to Rates.Base.
	Rates currency.Rates
	// Now fixes the month whose bills and goal set-asides are committed.
	Now time.Time
	// BenchmarkAPRPercent is the user-entered annual yield, as in Inputs.
	BenchmarkAPRPercent float64
}

// FromLedger derives the idle-cash breakdown from household records. Liquid cash is cash and
// savings. Committed is every bill that is late or still open until the end of this month, what is
// set aside for goals in that cash, what goals still ask for this month, what is still to be
// transferred and what the household wants to keep. All come from the function that answers what
// can be spent, so the two reconcile. All amounts are in Rates.Base minor units. An error means a
// figure could not be computed exactly, and no breakdown is returned.
func FromLedger(in LedgerInputs) (Result, error) {
	answer, err := safespend.Household{
		Accounts: in.Accounts, Balances: in.Balances, Transactions: in.Transactions, Recurring: in.Recurring,
		Goals: in.Goals, Earmarks: in.Earmarks, Keep: in.Keep, Settled: in.Settled, Rates: in.Rates, Today: in.Now,
	}.Answer()
	if err != nil {
		return Result{}, fmt.Errorf("idlecash: %w", err)
	}
	return Evaluate(Inputs{
		LiquidMinor:         answer.Cash,
		CommittedMinor:      answer.Cash - answer.Left,
		BenchmarkAPRPercent: in.BenchmarkAPRPercent,
	}), nil
}
