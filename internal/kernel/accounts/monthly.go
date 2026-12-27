// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"encoding/json"
	"fmt"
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
	sweepMonth   = "sweepLastPeriod"
	roundUpMonth = "roundUpLastPeriod"
)

// AutomaticMove is what a monthly automatic transfer did. Amount is zero when there was nothing to
// move.
type AutomaticMove struct {
	kernel.Receipt
	From   string
	To     string
	Amount money.Money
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
}

func (s service) RunMonthlySweep(ctx context.Context, description string) (AutomaticMove, error) {
	return s.runMonthly(ctx, "accounts.monthly-sweep", func(p prefs.Prefs) automation {
		return automation{id: "monthly-sweep", field: sweepMonth, description: description, enabled: p.SweepEnabled,
			from: p.SweepFromAccountID, to: p.SweepToAccountID, last: p.SweepLastPeriod,
			amount: func(_ *kernel.Tx, h holdings, from domain.Account, _ time.Time) (int64, bool, error) {
				if !transfer.CanSend(from) {
					return 0, false, automaticProblem(ProblemAutomaticAccount)
				}
				// The amount to keep is entered in the household's currency.
				keep, err := h.rates.Convert(money.New(max(0, p.SweepBufferMinor), h.rates.Base), from.Currency)
				if err != nil {
					return 0, false, automaticProblem(ProblemAutomaticRate, h.rates.Base, from.Currency)
				}
				held, problem := h.of(from)
				if problem != nil {
					return 0, false, automaticProblem(problem.Code, problem.Args...)
				}
				amount, err := sweep.Excess(held.balance, keep.Amount, held.reserved)
				return amount, false, err
			}}
	})
}

func (s service) RunMonthlyRoundUp(ctx context.Context, description string) (AutomaticMove, error) {
	return s.runMonthly(ctx, "accounts.monthly-round-up", func(p prefs.Prefs) automation {
		return automation{id: "monthly-round-up", field: roundUpMonth, description: description, enabled: p.RoundUpEnabled,
			from: p.RoundUpFromAccountID, to: p.RoundUpToAccountID, last: p.RoundUpLastPeriod,
			amount: func(tx *kernel.Tx, h holdings, from domain.Account, now time.Time) (int64, bool, error) {
				if on, err := rounding.On(tx); err != nil || on.Rests() {
					return 0, false, err // the month waits, see rounding.Monthly
				}
				if p.RoundUpLastPeriod == "" {
					// It was only just turned on. The first full month is moved when it is over.
					return 0, true, nil
				}
				step := p.RoundUpGranularityMinor
				if step <= 0 {
					step = sweep.Unit(from.Currency, h.rates.TwoDecimals)
				}
				amount, err := rounding.Monthly(tx, h.transactions, from.ID, step, now)
				return amount, false, err
			}}
	})
}

func (s service) runMonthly(ctx context.Context, name string, configure func(prefs.Prefs) automation) (AutomaticMove, error) {
	var out AutomaticMove
	receipt, err := s.do(ctx, name, func(tx *kernel.Tx) error {
		out = AutomaticMove{}
		raw, _, err := kernel.Value(tx, kernel.SettingValues, prefs.StorageKey)
		if err != nil {
			return err
		}
		p, err := prefs.Parse(raw)
		if err != nil {
			return err
		}
		a := configure(p)
		month := savings.PeriodKey(tx.Now(), "monthly")
		if !a.enabled || a.from == "" || a.to == "" || a.last == month {
			return nil
		}
		move, done, err := a.run(tx, month)
		if err != nil || !done {
			return err
		}
		out = move
		if raw, err = withField(raw, a.field, month); err != nil {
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
	// The id is the same on every device, so the month is moved once however many of them start.
	id := a.id + "|" + month
	row := transfer.RowID(id, "out")
	if _, found, err := kernel.Get(tx, kernel.Transactions, row); err != nil || found {
		return move, found, err
	}
	// Somebody took it back. Nothing is written about that, so that they can still put it back in Activity.
	if before, err := kernelread.WasAdded(tx, kernel.Transactions.Table(), row); err != nil || before[row] {
		return move, false, err
	}
	amount, done, err := a.amount(tx, h, from, today)
	if err != nil || amount == 0 {
		return move, done, err
	}
	move = AutomaticMove{From: from.Name, To: to.Name, Amount: money.New(amount, from.Currency)}
	return move, true, book(tx, Transfer{ID: id, FromAccountID: from.ID, ToAccountID: to.ID, Amount: move.Amount,
		Description: a.description, Source: domain.TxnSourceRecurring}, today)
}

func automaticProblem(code string, args ...any) error {
	var problems kernel.Problems
	problems.Add("automatic", code, args...)
	return problems.Err()
}

// withField changes one field of a stored setting and keeps all the others as they are.
func withField(raw, field string, value any) (string, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return "", fmt.Errorf("read preferences: %w", err)
	}
	text, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	fields[field] = text
	out, err := json.Marshal(fields)
	return string(out), err
}

// stopAutomatic turns the monthly transfers off that use an account.
func stopAutomatic(tx *kernel.Tx, accountID string) error {
	raw, _, err := kernel.Value(tx, kernel.SettingValues, prefs.StorageKey)
	if err != nil {
		return err
	}
	p, err := prefs.Parse(raw)
	if err != nil {
		return err
	}
	for _, a := range []struct {
		field    string
		enabled  bool
		from, to string
	}{
		{"sweepEnabled", p.SweepEnabled, p.SweepFromAccountID, p.SweepToAccountID},
		{"roundUpEnabled", p.RoundUpEnabled, p.RoundUpFromAccountID, p.RoundUpToAccountID},
	} {
		if !a.enabled || (a.from != accountID && a.to != accountID) {
			continue
		}
		if raw, err = withField(raw, a.field, false); err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.SettingValues, prefs.StorageKey, raw); err != nil {
			return err
		}
	}
	return nil
}
