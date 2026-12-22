// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// DebtReading is how a person wants the entries in question to be read.
type DebtReading = debtsign.Reading

// The readings. DebtUndecided converts only what is certain.
const (
	DebtUndecided DebtReading = debtsign.Undecided
	// DebtAsShown keeps the balance the account shows now.
	DebtAsShown DebtReading = debtsign.AsShown
	// DebtAsTyped takes the entries for what they say: money in or money out.
	DebtAsTyped DebtReading = debtsign.AsTyped
)

// DebtRepair is how to convert a debt.
type DebtRepair struct {
	// Copy names the full copy of the household that was stored before. There is no conversion
	// without one.
	Copy    string
	Reading DebtReading
	// Expected is the balance the person was shown for their choice. The command is refused when the
	// account would have another one by now. Nil skips the check.
	Expected *money.Money
}

// DebtState says where a debt stands.
type DebtState string

// The states.
const (
	DebtReady DebtState = "ready" // RepairDebt can convert it without a question
	DebtAsks  DebtState = "asks"  // a person has to choose a reading
	DebtDone  DebtState = "done"
)

// DebtRepairs are the debts that stored, or still store, what is owed as a positive number.
type DebtRepairs struct {
	// Rows are in the order of names, those with a question first.
	Rows    []DebtRepairRow
	CanEdit bool
}

// DebtRepairRow is one debt. Amounts are as a person reads them: money owed is negative.
type DebtRepairRow struct {
	AccountID string
	Account   string
	State     DebtState
	// Before is the balance of all entries as it was, After the one they lead to. While the debt asks,
	// both are the balance it shows now.
	Before money.Money
	After  money.Money
	// Question says why a person has to choose. Open are the entries that do not show how they were
	// booked, and Shown and Typed the balance each reading leads to. Typed is nil when it would change
	// a balance that was checked.
	Question string
	Open     []StatementRow
	Shown    *money.Money
	Typed    *money.Money
	// On is when it was converted, and Copy the copy of the household from before.
	On   time.Time
	Copy string
	// Entries is how many transactions changed. Months are the months whose spending or income did.
	Entries int
	Months  []DebtRepairMonth
}

// DebtRepairMonth is what one month of a debt counted before and counts now.
type DebtRepairMonth struct {
	Month        time.Time
	SpentBefore  money.Money
	SpentAfter   money.Money
	EarnedBefore money.Money
	EarnedAfter  money.Money
}

func (s service) DebtRepairs(ctx context.Context) (DebtRepairs, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (DebtRepairs, error) {
		out := DebtRepairs{CanEdit: s.k.Allows(kernel.EditRecords)}
		accounts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return out, err
		}
		for _, account := range accounts {
			if !account.IsLiability() || !debtsign.Waiting(account) && account.DebtRepair == nil {
				continue
			}
			records, err := debtRecords(r, account)
			if err != nil {
				return out, err
			}
			row, err := repairRow(records)
			if err != nil {
				return out, err
			}
			out.Rows = append(out.Rows, row)
		}
		slices.SortFunc(out.Rows, func(a, b DebtRepairRow) int {
			asks := func(row DebtRepairRow) int {
				if row.State == DebtAsks {
					return 0
				}
				return 1
			}
			return cmp.Or(asks(a)-asks(b), strings.Compare(a.Account, b.Account), strings.Compare(a.AccountID, b.AccountID))
		})
		return out, nil
	})
}

// debtRecords reads an account with its transactions and recorded balances.
func debtRecords(r kernel.Reader, account domain.Account) (debtsign.Records, error) {
	records := debtsign.Records{Account: account}
	rows, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return records, err
	}
	snapshots, err := kernel.List(r, kernel.BalanceSnapshots)
	if err != nil {
		return records, err
	}
	for _, row := range rows {
		if row.AccountID == account.ID {
			records.Rows = append(records.Rows, row)
		}
	}
	for _, snapshot := range snapshots {
		if snapshot.AccountID == account.ID {
			records.Snapshots = append(records.Snapshots, snapshot)
		}
	}
	return records, nil
}

func repairRow(in debtsign.Records) (DebtRepairRow, error) {
	account := in.Account
	row := DebtRepairRow{AccountID: account.ID, Account: account.Name, State: DebtDone}
	next := debtsign.Convert(in, debtsign.Undecided)
	row.Before, row.After = next.Before, next.After
	if done := account.DebtRepair; done != nil {
		row.On, row.Copy = done.At, done.Copy
		row.Before = money.New(done.Before, account.Currency)
		if !next.Changed {
			row.After = money.New(done.After, account.Currency)
		}
	}
	switch {
	case next.Changed:
		row.State = DebtReady
	case next.Outcome == debtsign.Ask:
		row.State, row.Question = DebtAsks, debtQuestion(next.Reason)
		for _, t := range in.Rows {
			if slices.Contains(next.Open, t.ID) {
				row.Open = append(row.Open, StatementRow{ID: t.ID, Day: t.Date, Description: t.Desc, Payee: t.Payee, Amount: t.Amount})
			}
		}
		for reading, to := range map[debtsign.Reading]**money.Money{debtsign.AsShown: &row.Shown, debtsign.AsTyped: &row.Typed} {
			if choice := debtsign.Convert(in, reading); choice.Outcome == debtsign.Converted {
				*to = &choice.After
			}
		}
	}
	var err error
	row.Entries, row.Months, err = changedMonths(next.Rows, account.Currency)
	return row, err
}

func debtQuestion(reason debtsign.Reason) string {
	switch reason {
	case debtsign.CheckedDiffers:
		return ProblemDebtChecked
	case debtsign.OutOfRange:
		return ProblemDebtRange
	default:
		return ProblemDebtUnclear
	}
}

// changedMonths counts the rows a conversion changed, and compares the months they are in.
func changedMonths(rows []domain.Transaction, base string) (entries int, months []DebtRepairMonth, err error) {
	was := slices.Clone(rows)
	touched := map[time.Time]bool{}
	for i, row := range rows {
		mark := row.DebtMark
		if !mark.Of(row.ID) || mark.Read != domain.DebtTurned || mark.Was == row.Amount.Amount {
			continue
		}
		entries++
		was[i].Amount.Amount = mark.Was
		touched[dateutil.MonthStart(row.Date)] = true
	}
	rates := currency.Rates{Base: base}
	for month := range touched {
		m := DebtRepairMonth{Month: month}
		next := month.AddDate(0, 1, 0)
		if m.EarnedBefore, m.SpentBefore, err = ledger.PeriodTotals(was, month, next, rates); err != nil {
			return 0, nil, err
		}
		if m.EarnedAfter, m.SpentAfter, err = ledger.PeriodTotals(rows, month, next, rates); err != nil {
			return 0, nil, err
		}
		if m.EarnedBefore != m.EarnedAfter || m.SpentBefore != m.SpentAfter {
			months = append(months, m)
		}
	}
	slices.SortFunc(months, func(a, b DebtRepairMonth) int { return a.Month.Compare(b.Month) })
	return entries, months, nil
}

func (s service) RepairDebt(ctx context.Context, accountID string, repair DebtRepair) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.repair-debt", func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		in, err := debtRecords(tx, account)
		if err != nil {
			return err
		}
		next := debtsign.Convert(in, repair.Reading)
		if next.Outcome == debtsign.Unchanged {
			return nil
		}
		var problems kernel.Problems
		if next.Outcome == debtsign.Ask && !next.Changed {
			problems.Add("reading", debtQuestion(next.Reason))
		}
		if strings.TrimSpace(repair.Copy) == "" {
			problems.Add("copy", ProblemNoCopy)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		if repair.Expected != nil && *repair.Expected != next.After {
			return kernel.ErrConflict
		}
		if account.DebtRepair == nil {
			next.Account.DebtRepair = &domain.DebtRepair{At: tx.Now(), Copy: repair.Copy, Before: next.Before.Amount, After: next.After.Amount}
		}
		return putConverted(tx, in, next.Records)
	})
}

// putConverted saves what a conversion changed.
func putConverted(tx *kernel.Tx, in, next debtsign.Records) error {
	if err := kernel.Put(tx, kernel.Accounts, next.Account); err != nil {
		return err
	}
	for i, row := range next.Rows {
		if reflect.DeepEqual(row, in.Rows[i]) {
			continue
		}
		if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
			return err
		}
	}
	for i, snapshot := range next.Snapshots {
		if snapshot.DebtMark == in.Snapshots[i].DebtMark {
			continue
		}
		if err := kernel.Put(tx, kernel.BalanceSnapshots, snapshot); err != nil {
			return err
		}
	}
	return nil
}

// markEntries notes on what a command writes to a converted debt that it has its one sign, so that a
// later conversion leaves it alone.
func markEntries(tx *kernel.Tx) error {
	rows, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, d := range rows {
		if d.After == nil {
			continue
		}
		account, found, err := kernel.Get(tx, kernel.Accounts, d.After.AccountID)
		if err != nil {
			return err
		}
		if row := debtsign.Mark(*d.After, d.Before, account); found && row.DebtMark != d.After.DebtMark {
			if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
	}
	snapshots, err := kernel.Deltas(tx, kernel.BalanceSnapshots)
	if err != nil {
		return err
	}
	for _, d := range snapshots {
		if d.After == nil {
			continue
		}
		account, found, err := kernel.Get(tx, kernel.Accounts, d.After.AccountID)
		if err != nil {
			return err
		}
		if snapshot := debtsign.MarkSnapshot(*d.After, account); found && snapshot.DebtMark != d.After.DebtMark {
			if err := kernel.Put(tx, kernel.BalanceSnapshots, snapshot); err != nil {
				return err
			}
		}
	}
	return nil
}
