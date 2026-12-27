// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

type service struct{ k *kernel.Kernel }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan})
}

func (s service) SetAside(ctx context.Context, aside SetAside) (Aside, error) {
	saved, err := s.Save(ctx, aside)
	return saved.Aside, err
}

func (s service) TakeBack(ctx context.Context, goalID, entryID string) (kernel.Receipt, error) {
	return s.do(ctx, "goals.take-back", func(tx *kernel.Tx) error {
		if err := settleDueSpending(tx); err != nil {
			return err
		}
		goal, err := kernel.Require(tx, kernel.Goals, goalID)
		if err != nil {
			return err
		}
		for i, entry := range goal.Contributions {
			if idOf(entry) == entryID {
				return takeBack(tx, goal, i)
			}
		}
		return fmt.Errorf("%w (an entry of goal %q)", kernel.ErrNotFound, goalID)
	})
}

func (s service) TakeOut(ctx context.Context, out TakeOut) (kernel.Receipt, error) {
	return s.do(ctx, "goals.take-out", func(tx *kernel.Tx) error {
		if err := settleDueSpending(tx); err != nil {
			return err
		}
		goal, err := kernel.Require(tx, kernel.Goals, out.GoalID)
		if err != nil || moved(goal, out.ID) {
			return err
		}
		have := inPlace(goal, out.AccountID)
		if err := usable(out.ID, goal, out.Amount, have.Currency); err != nil {
			return err
		}
		if goal, err = take(goal, out.AccountID, *out.Amount, ProblemHasLess); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Goals, goal.RecordMove(domain.GoalMove{
			ID: out.ID, Kind: domain.GoalMoveOut, Day: tx.Today(), AccountID: out.AccountID, Amount: *out.Amount,
		}))
	})
}

func (s service) Locate(ctx context.Context, where Locate) (kernel.Receipt, error) {
	return s.do(ctx, "goals.locate", func(tx *kernel.Tx) error {
		if err := settleDueSpending(tx); err != nil {
			return err
		}
		goal, err := kernel.Require(tx, kernel.Goals, where.GoalID)
		if err != nil || moved(goal, where.ID) {
			return err
		}
		if err := saves(tx, goal); err != nil {
			return err
		}
		if err := usable(where.ID, goal, where.Amount, inPlace(goal, "").Currency); err != nil {
			return err
		}
		account, err := holder(tx, "account", where.AccountID)
		if err != nil {
			return err
		}
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		rates := kernelread.Rates(household)
		there, err := convert(*where.Amount, account.Currency, rates)
		if err != nil {
			return err
		}
		most, err := unclaimed(tx, account, tx.Today(), rates)
		if err != nil {
			return err
		}
		if goal, err = take(goal, "", *where.Amount, ProblemHasLess); err != nil {
			return err
		}
		if err := fits(account, there, most); err != nil {
			return err
		}
		if goal, err = goals.Earmark(goal, account, there, rates); err != nil {
			return unusable(err)
		}
		return kernel.Put(tx, kernel.Goals, goal.RecordMove(domain.GoalMove{
			ID: where.ID, Kind: domain.GoalMoveLocated, Day: tx.Today(), AccountID: account.ID, Amount: there,
		}))
	})
}

// setAside sets money aside for a goal, after a transfer when it has to come from another account.
// It returns the goal before and after.
func setAside(tx *kernel.Tx, aside SetAside, roundUp bool) (before, after domain.Goal, rates currency.Rates, err error) {
	if err := settleDueSpending(tx); err != nil {
		return before, after, rates, err
	}
	household, err := kernel.Settings(tx)
	if err != nil {
		return before, after, rates, err
	}
	rates = kernelread.Rates(household)
	goal, err := kernel.Require(tx, kernel.Goals, aside.GoalID)
	if err != nil {
		return before, after, rates, err
	}
	if aside.ID != "" && slices.ContainsFunc(goal.Contributions, func(c domain.GoalContribution) bool { return c.ID == aside.ID }) {
		return goal, goal, rates, nil
	}
	if err := saves(tx, goal); err != nil {
		return before, after, rates, err
	}
	after, err = addAside(tx, goal, aside, roundUp, rates)
	if err != nil {
		return before, after, rates, err
	}
	if err := counts(tx, after, *aside.Amount, rates); err != nil {
		return before, after, rates, err
	}
	return goal, after, rates, kernel.Put(tx, kernel.Goals, after)
}

// counts refuses money that cannot be counted for the goal it was set aside for: there is no rate
// between its currency and that of the goal, or the sum of what the goal has is out of range. Such a
// goal could not be worked out any more, nor any page that shows it (#711).
func counts(tx *kernel.Tx, goal domain.Goal, amount money.Money, rates currency.Rates) error {
	converted, err := convert(amount, goal.TargetAmount.Currency, rates)
	if err != nil {
		return err
	}
	if converted.ExceedsMax() || goal.CurrentAmount.ExceedsMax() {
		return problem("amount", ProblemTooLarge)
	}
	for _, part := range goal.Allocations {
		if part.Amount.ExceedsMax() {
			return problem("amount", ProblemTooLarge)
		}
	}
	if _, err := goalplan.Of(goal, rates, tx.Today()); err != nil {
		return unusable(err)
	}
	return nil
}

func addAside(tx *kernel.Tx, goal domain.Goal, aside SetAside, roundUp bool, rates currency.Rates) (domain.Goal, error) {
	day := dateutil.CalendarDayUTC(aside.Day)
	if aside.Day.IsZero() {
		day = dateutil.CalendarDayUTC(tx.Today())
	}
	if day.After(dateutil.CalendarDayUTC(tx.Today())) {
		return goal, problem("day", ProblemFuture)
	}
	entry := domain.GoalContribution{ID: aside.ID, AccountID: aside.AccountID, At: day, RoundUp: roundUp}
	if aside.AccountID == "" {
		have := inPlace(goal, "")
		if err := usable(aside.ID, goal, aside.Amount, have.Currency); err != nil {
			return goal, err
		}
		if aside.FromID != "" {
			return goal, problem("account", ProblemEmpty)
		}
		total, err := have.Add(*aside.Amount)
		if err != nil {
			return goal, unusable(err)
		}
		if total.ExceedsMax() {
			return goal, problem("amount", ProblemTooLarge)
		}
		goal.CurrentAmount = total
	} else {
		account, err := holder(tx, "account", aside.AccountID)
		if err != nil {
			return goal, err
		}
		if err := usable(aside.ID, goal, aside.Amount, account.Currency); err != nil {
			return goal, err
		}
		most, err := unclaimed(tx, account, tx.Today(), rates)
		if err != nil {
			return goal, err
		}
		if aside.FromID != "" {
			if entry.TxnID, err = bring(tx, goal, account, aside, day, rates); err != nil {
				return goal, err
			}
			if most, err = most.Add(*aside.Amount); err != nil {
				return goal, unusable(err)
			}
		}
		if err := fits(account, *aside.Amount, most); err != nil {
			return goal, err
		}
		if goal, err = goals.Earmark(goal, account, *aside.Amount, rates); err != nil {
			return goal, unusable(err)
		}
	}
	entry.Amount = *aside.Amount
	goal, err := goal.RecordContributionChecked(entry)
	if err != nil {
		return goal, unusable(err)
	}
	goal.LastReviewedAt = tx.Now()
	return goal, nil
}

// bring books the transfer that moves money to the account it is set aside in, and returns the id
// of the transaction it leaves with. Net worth stays as it is (#586).
func bring(tx *kernel.Tx, goal domain.Goal, to domain.Account, aside SetAside, day time.Time, rates currency.Rates) (string, error) {
	if aside.FromID == to.ID {
		return "", problem("from", ProblemSame)
	}
	from, err := holder(tx, "from", aside.FromID)
	if err != nil {
		return "", err
	}
	leaving, err := convert(*aside.Amount, from.Currency, rates)
	if err != nil {
		return "", err
	}
	if !leaving.IsPositive() {
		return "", problem("amount", ProblemEmpty)
	}
	if leaving.ExceedsMax() {
		return "", problem("amount", ProblemTooLarge)
	}
	most, err := unclaimed(tx, from, tx.Today(), rates)
	if err != nil {
		return "", err
	}
	if err := fits(from, leaving, most); err != nil {
		return "", err
	}
	rows, err := transfer.Build(from, to, transfer.Details{
		ID: aside.ID, Amount: leaving.Amount, Received: aside.Amount.Amount, Date: day, Description: goal.Name,
	}, rates)
	if err != nil {
		return "", unusable(err)
	}
	for _, row := range rows.All() {
		if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
			return "", err
		}
	}
	return rows.Out.ID, nil
}

// takeBack takes back one entry of a goal, with the transactions booked for it.
func takeBack(tx *kernel.Tx, goal domain.Goal, index int) error {
	entry := goal.Contributions[index]
	if !entry.Amount.IsPositive() {
		return problem("amount", ProblemEmpty)
	}
	goal, err := take(goal, entry.AccountID, entry.Amount, ProblemUsed)
	if err != nil {
		return err
	}
	goal.Contributions = slices.Delete(slices.Clone(goal.Contributions), index, index+1)
	if err := deleteMovement(tx, entry); err != nil {
		return err
	}
	return kernel.Put(tx, kernel.Goals, goal)
}

// deleteMovement deletes the transactions booked for an entry, and what points to them. Entries from
// before #586 have one transaction, moved money has two. A person may have deleted some already.
func deleteMovement(tx *kernel.Tx, entry domain.GoalContribution) error {
	if entry.TxnID == "" {
		return nil
	}
	gone := []string{entry.TxnID}
	if entry.ID != "" {
		gone = append(gone, transfer.RowID(entry.ID, "in"))
	}
	for _, id := range gone {
		if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
			return err
		}
	}
	isGone := func(id string) bool { return slices.Contains(gone, id) }

	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	for _, link := range links {
		if !slices.ContainsFunc(link.TxnIDs, isGone) {
			continue
		}
		link.TxnIDs = slices.DeleteFunc(slices.Clone(link.TxnIDs), isGone)
		if link.Kind == domain.TxnLinkOrderGroup && len(link.TxnIDs) >= 2 {
			err = kernel.Put(tx, kernel.TxnLinks, link)
		} else {
			_, err = kernel.Delete(tx, kernel.TxnLinks, link.ID)
		}
		if err != nil {
			return err
		}
	}
	payments, err := kernel.List(tx, kernel.DebtPayments)
	if err != nil {
		return err
	}
	for _, link := range payments {
		if slices.ContainsFunc(link.TransactionIDs, isGone) {
			if _, err := kernel.Delete(tx, kernel.DebtPayments, link.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// idOf returns the id of an entry. Entries of older versions have none and get one from what they
// say. Two that say the same are interchangeable.
func idOf(entry domain.GoalContribution) string {
	switch {
	case entry.ID != "":
		return entry.ID
	case entry.TxnID != "":
		return "transaction-" + entry.TxnID
	}
	return fmt.Sprintf("before-%d-%d-%s", entry.At.UnixNano(), entry.Amount.Amount, entry.Amount.Currency)
}

func moved(goal domain.Goal, id string) bool {
	return id != "" && slices.ContainsFunc(goal.Moves, func(m domain.GoalMove) bool { return m.ID == id })
}

// usable refuses a request without an id, for a goal that takes no money, or without an amount in
// a currency.
func usable(id string, goal domain.Goal, amount *money.Money, code string) error {
	var problems kernel.Problems
	if id == "" {
		problems.Add("id", ProblemEmpty)
	}
	if !goal.IsFinancial() {
		problems.Add("goal", ProblemKind, goal.Name)
	} else if goal.Archived {
		problems.Add("goal", ProblemFinished, goal.Name)
	}
	if amount == nil || !amount.IsPositive() {
		problems.Add("amount", ProblemEmpty)
	} else if amount.ExceedsMax() {
		problems.Add("amount", ProblemTooLarge)
	} else if code != "" && amount.Currency != code {
		problems.Add("amount", ProblemCurrency)
	}
	return problems.Err()
}

// holder returns an account that can hold money for goals.
func holder(r kernel.Reader, field, id string) (domain.Account, error) {
	account, err := kernel.Require(r, kernel.Accounts, id)
	if err != nil {
		return account, err
	}
	if !goalplan.Holds(account) {
		return account, problem(field, ProblemAccount, account.Name)
	}
	return account, nil
}

func noRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

func convert(amount money.Money, code string, rates currency.Rates) (money.Money, error) {
	converted, err := rates.Convert(amount, code)
	if noRate(err) {
		missing := code
		if _, err := rates.Convert(amount, rates.Base); err != nil {
			missing = amount.Currency
		}
		return converted, problem("amount", ProblemRate, missing)
	}
	if err != nil {
		return converted, unusable(err)
	}
	return converted, nil
}

func problem(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

// unusable says that an amount cannot be worked with, and keeps the reason for the log.
func unusable(err error) error { return errors.Join(problem("amount", ProblemEmpty), err) }
