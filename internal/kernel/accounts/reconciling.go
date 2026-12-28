// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Adjustment books what is left between the ticked transactions and a statement.
type Adjustment struct {
	// EntryID comes from kernel.NewID. A new one is needed for the next adjustment. The entry gets
	// it with reconcile.AdjustmentPrefix in front.
	EntryID   string
	Statement Statement
	// Difference is the one the person saw. The command is refused when it is another one now.
	Difference  money.Money
	Description string
}

// Finish closes a reconciliation.
type Finish struct {
	Statement Statement
	// Accepted is the difference the person chose to leave unexplained. Without it the ticked
	// transactions have to match the statement.
	Accepted *money.Money
}

// Finished is the outcome of closing a reconciliation.
type Finished struct {
	kernel.Receipt
	Day time.Time
	// Replaced is how many balance corrections the statement made unnecessary.
	Replaced int
}

func (s service) KeepStatement(ctx context.Context, accountID string, statement Statement) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.keep-statement", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		if err := statement.check(account, tx.Now()); err != nil {
			return err
		}
		kept, _, err := unfinished(tx, account)
		if err != nil {
			return err
		}
		kept.Statement = statement
		return keepUnfinished(tx, account, kept)
	})
}

func (s service) SetCleared(ctx context.Context, accountID string, cleared bool, transactionIDs ...string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.set-cleared", func(tx *kernel.Tx) error {
		return setCleared(tx, accountID, cleared, transactionIDs)
	})
}

func setCleared(tx *kernel.Tx, accountID string, cleared bool, transactionIDs []string) error {
	account, err := kernel.Require(tx, kernel.Accounts, accountID)
	if err != nil {
		return err
	}
	var changed []string
	for _, id := range transactionIDs {
		t, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if t.AccountID != accountID || t.IsBalanceCheckpoint() {
			var problems kernel.Problems
			problems.Add("transaction", ProblemNotOnStatement, t.Desc)
			return problems.Err()
		}
		if t.Cleared == cleared {
			continue
		}
		if err := kernel.Put(tx, kernel.Transactions, t.MarkCleared(cleared, tx.Now())); err != nil {
			return err
		}
		changed = append(changed, id)
	}
	if len(changed) == 0 {
		return nil
	}
	return noteMatch(tx, account, func(m *match) {
		if cleared {
			m.TickedIDs = with(m.TickedIDs, changed...)
			return
		}
		m.TickedIDs = slices.DeleteFunc(m.TickedIDs, func(id string) bool { return slices.Contains(changed, id) })
	})
}

func (s service) CancelReconciliation(ctx context.Context, accountID string, tickedIDs, bookedIDs []string) (kernel.Receipt, error) {
	bookedIDs = slices.Clone(bookedIDs)
	for i, id := range bookedIDs {
		bookedIDs[i] = reconcile.AdjustmentID(id)
	}
	return s.do(ctx, "accounts.cancel-reconciliation", func(tx *kernel.Tx) error {
		if err := setCleared(tx, accountID, false, tickedIDs); err != nil {
			return err
		}
		for _, id := range bookedIDs {
			entry, err := kernel.Require(tx, kernel.Transactions, id)
			if err != nil {
				return err
			}
			if entry.AccountID != accountID {
				return kernel.ErrNotFound
			}
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
		}
		if len(bookedIDs) == 0 {
			return nil
		}
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		return noteMatch(tx, account, func(m *match) {
			m.BookedIDs = slices.DeleteFunc(m.BookedIDs, func(id string) bool { return slices.Contains(bookedIDs, id) })
		})
	})
}

func (s service) AdjustToStatement(ctx context.Context, accountID string, adjustment Adjustment) (kernel.Receipt, error) {
	entryID := reconcile.AdjustmentID(adjustment.EntryID)
	return s.do(ctx, "accounts.adjust-to-statement", func(tx *kernel.Tx) error {
		_, booked, err := kernel.Get(tx, kernel.Transactions, entryID)
		if err != nil {
			return err
		}
		account, now, err := usable(tx, accountID, adjustment.Statement)
		if err != nil {
			return err
		}
		if booked && now.Matches {
			return nil
		}
		if now.Difference != adjustment.Difference {
			return kernel.ErrConflict
		}
		if now.Matches {
			return nil
		}
		convention := reconcile.ConventionFor(account)
		amount, err := reconcile.Correction(reconcile.Stored(now.Cleared.Amount, convention), now.Statement.Balance.Amount, convention)
		if err != nil {
			return unusableBalance()
		}
		description := adjustment.Description
		if description == "" {
			description = provisional.FallbackDesc
		}
		entry := domain.Transaction{
			ID: entryID, AccountID: account.ID, Date: now.Statement.Day, Desc: description,
			Amount: money.New(amount, account.Currency), Reviewed: true, Source: domain.TxnSourceManual,
		}
		if err := kernel.Create(tx, kernel.Transactions, entry.MarkCleared(true, tx.Now())); err != nil {
			return err
		}
		return noteMatch(tx, account, func(m *match) { m.BookedIDs = with(m.BookedIDs, entry.ID) })
	})
}

func (s service) FinishReconciliation(ctx context.Context, accountID string, finish Finish) (Finished, error) {
	var out Finished
	receipt, err := s.do(ctx, "accounts.finish-reconciliation", func(tx *kernel.Tx) error {
		out = Finished{}
		account, now, err := usable(tx, accountID, finish.Statement)
		if err != nil {
			return err
		}
		out.Day = now.Statement.Day
		event := domain.Reconciliation{
			At: tx.Now(), StatementDate: now.Statement.Day, StatementBalance: *now.Statement.Balance,
			DifferenceMinor: now.Difference.Amount, Forced: !now.Matches,
		}
		if finish.Accepted == nil && !now.Matches {
			var problems kernel.Problems
			problems.Add("balance", ProblemDifference, now.Difference)
			return problems.Err()
		}
		if finish.Accepted != nil && *finish.Accepted != now.Difference {
			return kernel.ErrConflict
		}
		_, started, err := unfinished(tx, account)
		if err != nil {
			return err
		}
		if started {
			if err := nextForm(tx, &account); err != nil {
				return err
			}
		}
		transactions, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		for _, id := range provisional.SupersededBy(account.ID, transactions, now.Statement.Day) {
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
			out.Replaced++
		}
		account.SaidBalances = provisional.After(account.SaidBalances, now.Statement.Day)
		if !recorded(account.Reconciliations, event) {
			account.Reconciliations = reconcile.Record(account.Reconciliations, event)
		} else if out.Replaced == 0 && !started {
			return nil
		}
		if err := confirm(tx, &account, event); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Accounts, account)
	})
	if err != nil {
		return Finished{}, err
	}
	out.Receipt = receipt
	return out, nil
}

// confirm says that the balance was right on the last day of a statement it matches. What was confirmed for a
// later day stays, and a difference that nobody could explain confirms nothing.
func confirm(tx *kernel.Tx, account *domain.Account, event domain.Reconciliation) (err error) {
	if !event.Forced {
		*account, err = confirmedOn(tx, *account, event.StatementDate, tx.Now())
	}
	return err
}

// recorded reports whether the history already ends its day with the same result, which is what a
// second submit of the same form asks for.
func recorded(history []domain.Reconciliation, event domain.Reconciliation) bool {
	for _, past := range history {
		if past.StatementDate.Equal(event.StatementDate) && past.StatementBalance == event.StatementBalance &&
			past.DifferenceMinor == event.DifferenceMinor && past.Forced == event.Forced {
			return true
		}
	}
	return false
}

func (s service) ReopenReconciliation(ctx context.Context, accountID string, day time.Time) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.reopen-reconciliation", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		history, last, ok := reconcile.Undo(account.Reconciliations)
		if !ok || !last.Through().Equal(dateutil.CalendarDayUTC(day)) {
			return kernel.ErrConflict
		}
		account.Reconciliations = history
		if len(history) == 0 {
			account.Reconciliations = nil
		}
		if err := nextForm(tx, &account); err != nil {
			return err
		}
		if err := keepUnfinished(tx, account, match{Statement: Statement{Balance: &last.StatementBalance, Day: last.Through()}}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Accounts, account)
	})
}

// usable compares an account that can still be changed with a complete statement.
func usable(tx *kernel.Tx, accountID string, statement Statement) (domain.Account, Reconciliation, error) {
	account, err := kernel.Require(tx, kernel.Accounts, accountID)
	if err != nil {
		return domain.Account{}, Reconciliation{}, err
	}
	var problems kernel.Problems
	if account.Archived {
		problems.Add("account", ProblemArchived, account.Name)
	}
	if statement.Balance == nil {
		problems.Add("balance", ProblemMissing)
	}
	if err := problems.Err(); err != nil {
		return domain.Account{}, Reconciliation{}, err
	}
	now, err := compare(tx, accountID, &statement, tx.Today())
	return account, now, err
}
