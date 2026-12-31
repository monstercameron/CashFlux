// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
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
	// After is the balance of today that the form showed before Finish was pressed. When set and no
	// longer equal to the resulting balance, FinishReconciliation returns kernel.ErrConflict.
	After *money.Money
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
		if account.Archived {
			return refuse("account", ProblemArchived, account.Name)
		}
		if !statement.Day.IsZero() && !dateutil.Mistyped(statement.Day) {
			statement.Day = dateutil.CalendarDayUTC(statement.Day)
		}
		if err := statement.check(account, tx.Now()); err != nil {
			return err
		}
		kept, started, err := unfinished(tx, account)
		if err != nil {
			return err
		}
		same := started && sameStatement(kept.Statement, statement)
		kept.Statement = statement
		if err := keepUnfinished(tx, account, kept); err != nil {
			return err
		}
		if same || statement.Balance == nil {
			return nil
		}
		offer, err := offeredTicks(tx, account, statement, kept.BookedIDs)
		if err != nil || len(offer) == 0 {
			return err
		}
		return setCleared(tx, accountID, true, offer)
	})
}

func sameStatement(a, b Statement) bool {
	if !dateutil.CalendarDayUTC(a.Day).Equal(dateutil.CalendarDayUTC(b.Day)) {
		return false
	}
	if a.Balance == nil || b.Balance == nil {
		return a.Balance == nil && b.Balance == nil
	}
	return *a.Balance == *b.Balance
}

// offeredTicks returns the open entries up to statement.Day that should be offered ticked when the
// statement agrees with the balance of its day from provisional corrections.
func offeredTicks(tx *kernel.Tx, account domain.Account, statement Statement, bookedIDs []string) ([]string, error) {
	statement.Day = dateutil.CalendarDayUTC(statement.Day)
	own, err := readOwnEntries(tx, account.ID)
	if err != nil {
		return nil, err
	}
	rows := slices.DeleteFunc(own, func(t domain.Transaction) bool { return !ledger.Countable(account, t.Amount) })
	var keptBooked []string
	for _, t := range rows {
		if slices.Contains(bookedIDs, t.ID) && t.ID == reconcile.AdjustmentID(t.ID) {
			keptBooked = append(keptBooked, t.ID)
		}
	}
	keeping, _, skipIDs, err := statementChecks(account, rows, statement, keptBooked)
	if err != nil || !keeping {
		return nil, err
	}
	plain := slices.DeleteFunc(slices.Clone(rows), domain.Transaction.IsBalanceCheckpoint)
	open, _ := reconcile.UnclearedThrough(account.ID, plain, statement.Day)
	var ids []string
	for _, t := range open {
		if !slices.Contains(skipIDs, t.ID) {
			ids = append(ids, t.ID)
		}
	}
	return ids, nil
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
	if account.Archived {
		return refuse("account", ProblemArchived, account.Name)
	}
	var changed []string
	for _, id := range transactionIDs {
		t, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if t.AccountID != accountID || t.IsBalanceCheckpoint() || !ledger.Countable(account, t.Amount) {
			return refuse("transaction", ProblemNotOnStatement, t.Desc)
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

func (s service) DiscardStatement(ctx context.Context, accountID string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.discard-statement", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		if account.Archived {
			return refuse("account", ProblemArchived, account.Name)
		}
		_, started, err := unfinished(tx, account)
		if err != nil || !started {
			return err
		}
		if err := nextForm(tx, &account); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Accounts, account)
	})
}

func (s service) CancelReconciliation(ctx context.Context, accountID string, tickedIDs, bookedIDs []string) (kernel.Receipt, error) {
	bookedIDs = slices.Clone(bookedIDs)
	for i, id := range bookedIDs {
		bookedIDs[i] = reconcile.AdjustmentID(id)
	}
	return s.do(ctx, "accounts.cancel-reconciliation", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		if account.Archived {
			return refuse("account", ProblemArchived, account.Name)
		}
		m, started, err := unfinished(tx, account)
		if err != nil {
			return err
		}
		if err := checkCancelTargets(tx, account, m, started, tickedIDs, bookedIDs); err != nil {
			return err
		}
		if err := setCleared(tx, accountID, false, tickedIDs); err != nil {
			return err
		}
		for _, id := range bookedIDs {
			if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
				return err
			}
		}
		if len(bookedIDs) == 0 {
			return nil
		}
		return noteMatch(tx, account, func(m *match) {
			m.BookedIDs = slices.DeleteFunc(m.BookedIDs, func(id string) bool { return slices.Contains(bookedIDs, id) })
		})
	})
}

func coveredByReconciliation(history []domain.Reconciliation, entry domain.Transaction) bool {
	return slices.ContainsFunc(history, func(rec domain.Reconciliation) bool {
		return reconcile.Covers(rec, entry) && !entry.ClearedAt.After(rec.At)
	})
}

// inActiveForm reports whether id belongs to the active statement form. While a draft is open it
// checks the draft's tracked list; after a form closes or is discarded (StatementSince set), only
// marks made strictly after StatementSince belong to the new empty form. Legacy draftless callers
// with no StatementSince remain allowed.
func inActiveForm(account domain.Account, tracked []string, started bool, id string, at time.Time) bool {
	if started {
		return slices.Contains(tracked, id)
	}
	if !account.StatementSince.IsZero() {
		return at.After(account.StatementSince)
	}
	return true
}

// bookedInActiveForm reports whether an adjustment belongs to the active statement form for
// deletion. While a draft is open it requires tracked booking ownership; after any form transition
// (DiscardStatement or FinishReconciliation, StatementSince set), an adjustment cannot be deleted
// without a draft even if it was later unchecked and rechecked. Legacy draftless callers with no
// StatementSince remain allowed.
func bookedInActiveForm(account domain.Account, booked []string, started bool, id string) bool {
	if started {
		return slices.Contains(booked, id)
	}
	return account.StatementSince.IsZero()
}

// checkCancelTargets refuses to undo ticks or adjustments that belong to a finished statement
// reconciliation or were already present before the active draft began.
func checkCancelTargets(tx *kernel.Tx, account domain.Account, m match, started bool, tickedIDs, bookedIDs []string) error {
	for _, id := range tickedIDs {
		t, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if t.AccountID != account.ID || t.IsBalanceCheckpoint() || !ledger.Countable(account, t.Amount) {
			return refuse("transaction", ProblemNotOnStatement, t.Desc)
		}
		if !t.Cleared {
			continue
		}
		if coveredByReconciliation(account.Reconciliations, t) || !inActiveForm(account, m.TickedIDs, started, id, t.ClearedAt) {
			return kernel.ErrConflict
		}
	}
	for _, id := range bookedIDs {
		entry, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		if entry.AccountID != account.ID {
			return kernel.ErrNotFound
		}
		if entry.IsBalanceCheckpoint() || (!entry.OnlyCorrects() && !strings.HasPrefix(entry.ID, domain.AdjustmentPrefix)) {
			return kernel.ErrInvalid
		}
		if coveredByReconciliation(account.Reconciliations, entry) || !bookedInActiveForm(account, m.BookedIDs, started, id) {
			return kernel.ErrConflict
		}
	}
	return nil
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
			return refuse("balance", ProblemDifference, now.Difference)
		}
		if finish.Accepted != nil && *finish.Accepted != now.Difference {
			return kernel.ErrConflict
		}
		if finish.After != nil && *finish.After != now.After {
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
		if now.KeepingCorrections {
			if err := keepCheckpoints(tx, account, transactions, now.Statement.Day); err != nil {
				return err
			}
		} else {
			for _, id := range provisional.SupersededBy(account, transactions, now.Statement.Day) {
				if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
					return err
				}
				out.Replaced++
			}
		}
		account.SaidBalances = provisional.After(account.SaidBalances, now.Statement.Day)
		if !recorded(account.Reconciliations, event) {
			account.Reconciliations = reconcile.Record(account.Reconciliations, event)
		} else if out.Replaced == 0 && !now.KeepingCorrections && !started {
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

// keepCheckpoints turns the provisional balance corrections up to day into cleared statement
// adjustments so they stay on the account and belong to the statement like one from
// AdjustToStatement.
func keepCheckpoints(tx *kernel.Tx, account domain.Account, transactions []domain.Transaction, day time.Time) error {
	prevThrough, hasPrev := reconcile.ThroughOnOrBefore(account.Reconciliations, day.AddDate(0, 0, -1))
	for _, cp := range provisional.Through(account, transactions, day) {
		if _, err := kernel.Delete(tx, kernel.Transactions, cp.ID); err != nil {
			return err
		}
		entryID, err := uniqueAdjustmentID(tx, cp.ID)
		if err != nil {
			return err
		}
		adj := cp
		adj.ID = entryID
		if hasPrev && !dateutil.CalendarDayUTC(adj.Date).After(dateutil.CalendarDayUTC(prevThrough)) {
			adj.Date = day
		}
		adj.BalanceCheckpointAt = time.Time{}
		adj.ExcludeFromReports = false
		adj.CategoryID, adj.Splits, adj.MoneyBack = "", nil, false
		adj.Reviewed = true
		adj.Tags = slices.DeleteFunc(slices.Clone(cp.Tags), func(tag string) bool { return tag == provisional.Tag })
		if len(adj.Tags) == 0 {
			adj.Tags = nil
		}
		if adj.Desc == "" {
			adj.Desc = provisional.FallbackDesc
		}
		if err := kernel.Create(tx, kernel.Transactions, adj.MarkCleared(true, tx.Now())); err != nil {
			return err
		}
	}
	return nil
}

func uniqueAdjustmentID(tx *kernel.Tx, baseID string) (string, error) {
	base := reconcile.AdjustmentID(baseID)
	for n := 1; ; n++ {
		id := base
		if n > 1 {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		_, exists, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return "", err
		}
		if !exists {
			return id, nil
		}
	}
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
		if account.Archived {
			return refuse("account", ProblemArchived, account.Name)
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
	now, err := compare(tx, accountID, &statement, tx.Now(), tx.Today())
	return account, now, err
}
