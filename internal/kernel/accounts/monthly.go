// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/savings"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// The names of the preferences that say in which month each automatic transfer last ran.
const (
	sweepMonth     = "sweepLastPeriod"
	roundUpMonth   = "roundUpLastPeriod"
	roundUpLeftOut = "roundUpLeftOut"
)

// AutomaticMove is what a monthly automatic transfer did. Amount is zero when there was nothing to
// move.
type AutomaticMove struct {
	kernel.Receipt
	From   string
	To     string
	Amount money.Money
	// LeftOut are the months whose change a round-up does not move, because it moves last month's only.
	// They are here also when there was nothing to move.
	LeftOut []time.Time
}

// automation is one monthly transfer as it is set up in the preferences.
type automation struct {
	id          string
	field       string
	description string
	enabled     bool
	from, to    string
	last        string
	// amount works out what to move, and whether the month is done although that is nothing.
	amount func(tx *kernel.Tx, h holdings, from domain.Account, now time.Time) (amount int64, done bool, err error)
	// leftOut finds the months that are never moved. It is nil for a transfer that leaves none out.
	leftOut func(tx *kernel.Tx, h holdings, from domain.Account, now time.Time) ([]time.Time, error)
}

func (s service) RunMonthlySweep(ctx context.Context, description string) (AutomaticMove, error) {
	return s.runMonthly(ctx, "accounts.monthly-sweep", func(p prefs.Prefs) automation {
		return automation{id: transfer.MonthlySweep, field: sweepMonth, description: description, enabled: p.SweepEnabled,
			from: p.SweepFromAccountID, to: p.SweepToAccountID, last: p.SweepLastPeriod,
			amount: func(tx *kernel.Tx, h holdings, from domain.Account, _ time.Time) (int64, bool, error) {
				if !transfer.CanSend(from) {
					return 0, false, automaticProblem(ProblemAutomaticAccount)
				}
				// The amount to keep is entered in the household's currency.
				keep, err := h.rates.Convert(money.New(max(0, p.SweepBufferMinor), h.rates.Base), from.Currency)
				if err != nil {
					return 0, false, automaticProblem(ProblemAutomaticRate, h.rates.Base, from.Currency)
				}
				if h.dues, err = h.readDues(tx, tx.Now()); err != nil {
					return 0, false, err
				}
				held, problem, err := h.of(from)
				if err != nil {
					return 0, false, err
				}
				if problem != nil {
					return 0, false, automaticProblem(problem.Code, problem.Args...)
				}
				amount, err := held.Spare(keep.Amount)
				return amount, false, err
			}}
	})
}

func (s service) RunMonthlyRoundUp(ctx context.Context, description string) (AutomaticMove, error) {
	return s.runMonthly(ctx, "accounts.monthly-round-up", func(p prefs.Prefs) automation {
		return automation{id: transfer.MonthlyRoundUp, field: roundUpMonth, description: description, enabled: p.RoundUpEnabled,
			from: p.RoundUpFromAccountID, to: p.RoundUpToAccountID, last: p.RoundUpLastPeriod,
			amount: func(tx *kernel.Tx, h holdings, from domain.Account, now time.Time) (int64, bool, error) {
				if on, err := rounding.On(tx); err != nil || on.Rests() {
					return 0, false, err // the month waits, see rounding.Monthly
				}
				if p.RoundUpLastPeriod == "" {
					// It was only just turned on. The first full month is moved when it is over.
					return 0, true, nil
				}
				amount, err := rounding.Monthly(tx, h.transactions, from.ID, roundUpStep(p, h, from), now)
				return amount, false, err
			},
			leftOut: func(tx *kernel.Tx, h holdings, from domain.Account, now time.Time) ([]time.Time, error) {
				return rounding.LeftOut(tx, h.transactions, p, roundUpStep(p, h, from), now)
			}}
	})
}

// roundUpStep returns what a purchase is rounded up to a multiple of, in minor units.
func roundUpStep(p prefs.Prefs, h holdings, from domain.Account) int64 {
	if p.RoundUpGranularityMinor > 0 {
		return p.RoundUpGranularityMinor
	}
	return sweep.Unit(from.Currency, h.rates.TwoDecimals)
}

func (s service) runMonthly(ctx context.Context, name string, configure func(prefs.Prefs) automation) (AutomaticMove, error) {
	var out AutomaticMove
	receipt, err := s.do(ctx, name, func(tx *kernel.Tx) error {
		out = AutomaticMove{}
		p, err := kernelread.Preferences(tx)
		if err != nil {
			return err
		}
		a := configure(p)
		month := savings.PeriodKey(tx.Now(), "monthly")
		if !a.enabled || a.from == "" || a.to == "" || a.last == month {
			return nil
		}
		move, done, err := a.run(tx, month)
		if err != nil {
			return err
		}
		out = move
		if !done {
			return nil
		}
		raw, _, err := kernel.Stored(tx, kernel.SettingValues, prefs.StorageKey)
		if err != nil {
			return err
		}
		changes := map[string]any{a.field: month}
		if left := rounding.Written(move.LeftOut); a.leftOut != nil && left != p.RoundUpLeftOut {
			changes[roundUpLeftOut] = left
		}
		if raw, err = prefs.WithFields(raw, changes); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, prefs.StorageKey, raw)
	})
	if err != nil {
		return AutomaticMove{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// run books the transfer of a month. done is false when the month may still bring something to move.
func (a automation) run(tx *kernel.Tx, month string) (move AutomaticMove, done bool, err error) {
	today := tx.Today()
	h, err := readHoldings(tx, today)
	if err != nil {
		return move, false, err
	}
	from, to := h.accounts[a.from], h.accounts[a.to]
	if from.ID == "" || to.ID == "" || from.ID == to.ID || !transfer.CanReceive(from) || !transfer.CanReceive(to) {
		return move, false, automaticProblem(ProblemAutomaticAccount)
	}
	var left []time.Time
	if a.leftOut != nil {
		if left, err = a.leftOut(tx, h, from, today); err != nil {
			return move, false, err
		}
	}
	// The id is the same on every device, so the month is moved once however many of them start.
	id := a.id + "|" + month
	row := transfer.RowID(id, "out")
	if _, found, err := kernel.Get(tx, kernel.Transactions, row); err != nil || found {
		return AutomaticMove{LeftOut: left}, found, err
	}
	// Somebody took it back. Nothing is written about that, so that they can still put it back in Activity.
	if before, err := kernelread.WasAdded(tx, kernel.Transactions.Table(), row); err != nil || before[row] {
		return move, false, err
	}
	move.LeftOut = left
	amount, done, err := a.amount(tx, h, from, today)
	if err != nil || amount == 0 {
		return move, done, err
	}
	move.From, move.To, move.Amount = from.Name, to.Name, money.New(amount, from.Currency)
	return move, true, book(tx, Transfer{ID: id, FromAccountID: from.ID, ToAccountID: to.ID, Amount: move.Amount,
		Description: a.description, Source: domain.TxnSourceRecurring}, today)
}

func automaticProblem(code string, args ...any) error {
	var problems kernel.Problems
	problems.Add("automatic", code, args...)
	return problems.Err()
}
