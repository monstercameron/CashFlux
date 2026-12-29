// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// DebtReading is how a person wants the entries in question to be read.
type DebtReading = debtsign.Reading

// The readings. DebtUndecided converts only what is certain.
const (
	DebtUndecided DebtReading = debtsign.Undecided
	// DebtAsShown lets the entries in question go on counting in the balance as they do now. The
	// balance can still change: entries that are certainly charges and had lowered the debt raise it
	// with either reading. DebtRepairRow.Shown is what it leads to.
	DebtAsShown DebtReading = debtsign.AsShown
	// DebtAsTyped takes the entries in question for what they say: money in or money out.
	DebtAsTyped DebtReading = debtsign.AsTyped
)

// DebtRepair is how to convert a debt.
type DebtRepair struct {
	// Copy names the full copy of the household that was stored before. There is no conversion
	// without one.
	Copy    string
	Reading DebtReading
	// Expected is the balance of DebtRepairRow.Full for the choice that the person made. The command is
	// refused when the account would have another one by now. Nil skips the check.
	Expected *money.Money
	// Unsynced is DebtQuery.Unsynced as it was for the row that is converted.
	Unsynced bool
}

// DebtQuery chooses which debts to look at, and how much this device knows about them.
type DebtQuery struct {
	Scope DebtScope
	// Unsynced is set while sync is on and has not brought what other devices sent since the app was
	// opened. A debt with an expense that would be read as a purchase then waits: the money may have
	// left an account on another device, which would make it a payment.
	Unsynced bool
}

// DebtScope chooses which debts to look at.
type DebtScope string

// The scopes.
const (
	AllDebts DebtScope = "all"
	// OpenDebts leaves out the ones that are done, and their report. That is quick enough to ask
	// after every change.
	OpenDebts DebtScope = "open"
)

// DebtState says where a debt stands.
type DebtState string

// The states.
const (
	DebtReady DebtState = "ready" // RepairDebt can convert it without a question
	DebtAsks  DebtState = "asks"  // a person has to choose a reading
	// DebtWaits is a debt that waits for other devices. A person can decide without them: Typed is what
	// it leads to when all of DebtRepairRow.Alone are purchases.
	DebtWaits DebtState = "waits"
	DebtDone  DebtState = "done"
	// DebtLeft could be converted like DebtReady, but somebody has undone that. It stays as it is until a
	// person converts it: the app does not do again by itself what was taken back.
	DebtLeft DebtState = "left"
)

// Waiting are the debts that need a person (#530), those with a question first. The others are corrected without one.
func (d DebtRepairs) Waiting() []DebtRepairRow {
	var out []DebtRepairRow
	for _, state := range []DebtState{DebtAsks, DebtWaits, DebtLeft} {
		for _, row := range d.Rows {
			if row.State == state {
				out = append(out, row)
			}
		}
	}
	return out
}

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
	// Before is the balance at the end of today as it was, as the account shows it, and After the one that
	// the entries lead to. While the debt asks, both are the balance it shows now. On a debt that is done
	// they are those of its report, of all entries there were. When it gets an entry from a device that had
	// not converted yet, they are about that entry until it is converted too.
	Before money.Money
	After  money.Money
	// Full has what After, Shown and Typed are with the entries that are dated ahead, for
	// DebtRepair.Expected. No page shows it.
	Full DebtFull
	// Question says why a person has to choose. Open are the entries that do not show how they were
	// booked, and Shown and Typed the balance each reading leads to. One of them is nil when it would
	// change a balance that was checked. Both are nil when no reading helps and the question says what
	// has to be put right first. Statement is the day in ProblemDebtStatement.
	Question  string
	Statement time.Time
	Open      []StatementRow
	// Alone are expenses that count as purchases with either answer, but would not if another device
	// has the other side of a payment. There are none unless DebtQuery.Unsynced is set.
	Alone []StatementRow
	Shown *money.Money
	Typed *money.Money
	// On is when it was converted, and Copy the copy of the household from before.
	On   time.Time
	Copy string
	// Entries is how many transactions changed, or will. Months are the months whose spending or
	// income does.
	Entries int
	Months  []DebtRepairMonth
	// Chosen is how many entries were read the way a person chose. The others showed how they were
	// booked.
	Chosen int
}

// DebtFull are balances of all entries of a debt, also of those dated ahead: what it leads to without a
// question, and with each answer. An answer that is not possible is nil.
type DebtFull struct {
	After        money.Money
	Shown, Typed *money.Money
}

// DebtAnswer is one way to settle a debt.
type DebtAnswer struct {
	Reading DebtReading
	// Balance is what the debt comes to with it. Stays is set when it shows that already.
	Balance money.Money
	Stays   bool
	// Expected is the balance with the entries dated ahead, for DebtRepair.Expected.
	Expected money.Money
}

// Answers are the ways to settle the debt. There is none while something else has to be put right first.
func (r DebtRepairRow) Answers() []DebtAnswer {
	var out []DebtAnswer
	add := func(reading DebtReading, balance, expected *money.Money) {
		if balance != nil {
			out = append(out, DebtAnswer{Reading: reading, Balance: *balance, Stays: *balance == r.Before, Expected: *expected})
		}
	}
	if r.State == DebtLeft {
		add(DebtUndecided, &r.After, &r.Full.After)
		return out
	}
	add(DebtAsShown, r.Shown, r.Full.Shown)
	add(DebtAsTyped, r.Typed, r.Full.Typed)
	return out
}

// DebtRepairMonth is what one month of a debt counted before and counts now. A linked refund is taken off
// its purchase, in the month of the purchase, as on every page. When the purchase or the refund is in
// another account, the month has it too.
type DebtRepairMonth struct {
	Month        time.Time
	SpentBefore  money.Money
	SpentAfter   money.Money
	EarnedBefore money.Money
	EarnedAfter  money.Money
}

func (s service) DebtRepairs(ctx context.Context, query DebtQuery) (DebtRepairs, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (DebtRepairs, error) {
		out := DebtRepairs{CanEdit: s.k.Allows(kernel.EditRecords)}
		debts, err := readDebts(r, query.Unsynced)
		if err != nil {
			return out, err
		}
		back, err := readRefunds(r, s.k.Now(), len(debts) > 0)
		if err != nil {
			return out, err
		}
		var left map[string]bool // read when a debt is ready, which is rare
		for _, records := range debts {
			next := debtsign.Convert(records, debtsign.Undecided)
			if query.Scope == OpenDebts && next.Outcome == debtsign.Unchanged {
				continue
			}
			row := repairRow(records, next, back, s.k.Today())
			if row.State == DebtReady {
				if left == nil {
					if left, err = takenBack(r); err != nil {
						return out, err
					}
				}
				if left[row.AccountID] {
					row.State = DebtLeft
				}
			}
			out.Rows = append(out.Rows, row)
		}
		slices.SortFunc(out.Rows, func(a, b DebtRepairRow) int {
			asks := func(row DebtRepairRow) int {
				if row.State == DebtAsks || row.State == DebtWaits {
					return 0
				}
				return 1
			}
			return cmp.Or(asks(a)-asks(b), compareNames(a.Account, b.Account), strings.Compare(a.AccountID, b.AccountID))
		})
		return out, nil
	})
}

// readDebts returns the debts that store, or stored, what is owed as positive, with their records.
// A household without any costs no more than reading its accounts.
func readDebts(r kernel.Reader, unsynced bool) ([]debtsign.Records, error) {
	var home debtsign.Household
	var err error
	if home.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return nil, err
	}
	var out []debtsign.Records
	at := map[string]int{}
	size := map[string]int{}
	for _, account := range home.Accounts {
		if account.IsLiability() && (debtsign.Waiting(account) || account.DebtRepair != nil) {
			at[account.ID] = len(out)
			out = append(out, debtsign.Records{Account: account, Unsynced: unsynced})
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	if home.Rows, err = kernel.List(r, kernel.Transactions); err != nil {
		return nil, err
	}
	snapshots, err := kernel.List(r, kernel.BalanceSnapshots)
	if err != nil {
		return nil, err
	}
	if home.Links, err = kernel.List(r, kernel.DebtPayments); err != nil {
		return nil, err
	}
	if home.Rules, err = kernel.List(r, kernel.DebtPayeeRules); err != nil {
		return nil, err
	}
	if home.Categories, err = kernel.List(r, kernel.Categories); err != nil {
		return nil, err
	}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	home.Rates = settings.RatesIn(settings.BaseCurrency)
	payments := home.Payments()
	for i := range out {
		out[i].Payments = payments
	}
	for i := range home.Rows {
		size[home.Rows[i].AccountID]++
	}
	for i, in := range out {
		out[i].Rows = make([]domain.Transaction, 0, size[in.Account.ID])
	}
	for _, row := range home.Rows {
		if i, ok := at[row.AccountID]; ok {
			out[i].Rows = append(out[i].Rows, row)
		}
	}
	for _, snapshot := range snapshots {
		if i, ok := at[snapshot.AccountID]; ok {
			out[i].Snapshots = append(out[i].Snapshots, snapshot)
		}
	}
	return out, nil
}

func repairRow(in debtsign.Records, next debtsign.Result, back refunds, today time.Time) DebtRepairRow {
	account := in.Account
	row := DebtRepairRow{AccountID: account.ID, Account: account.Name, State: DebtDone}
	row.Before, row.After, row.Full.After = next.Before, next.After, next.After
	if before, after, ok := next.Through(in, today); ok {
		row.Before, row.After = before, after
	}
	was := in.Rows
	if done := account.DebtRepair; done != nil {
		row.On, row.Copy = done.At, done.Copy
		if !next.Changed && next.Outcome != debtsign.Ask {
			row.Before, row.After, row.Full = money.New(done.Before, account.Currency), money.New(done.After, account.Currency), DebtFull{}
			was = beforeConversion(in.Rows)
		}
	}
	switch {
	case next.Changed:
		row.State = DebtReady
	case next.Outcome == debtsign.Ask:
		q := questionOf(in, next)
		row.State, row.Question, row.Statement = DebtAsks, q.code, q.statement
		row.Shown, row.Full.Shown = balancesOf(in, q.shown, today)
		row.Typed, row.Full.Typed = balancesOf(in, q.typed, today)
		if q.code == ProblemDebtUnsynced {
			row.State = DebtWaits
		}
		row.Open, row.Alone = entriesOf(in.Rows, next.Open), entriesOf(in.Rows, next.Alone)
	}
	for _, t := range next.Rows {
		if t.DebtMark.Of(t.ID) && t.DebtMark.Chosen {
			row.Chosen++
		}
	}
	row.Entries, row.Months = back.changedMonths(was, next.Rows, account.Currency)
	return row
}

// balancesOf returns what an answer leads to at the end of today, and with the entries dated ahead.
func balancesOf(in debtsign.Records, answer *debtsign.Result, today time.Time) (now, whole *money.Money) {
	if answer == nil {
		return nil, nil
	}
	if _, after, ok := answer.Through(in, today); ok {
		return &after, &answer.After
	}
	return &answer.After, &answer.After
}

// entriesOf returns the rows with these ids, which are in the order of the rows.
func entriesOf(rows []domain.Transaction, ids []string) []StatementRow {
	var out []StatementRow
	for _, t := range rows {
		if len(ids) > 0 && ids[0] == t.ID {
			ids = ids[1:]
			out = append(out, StatementRow{ID: t.ID, Day: t.Date, Description: t.Desc, Payee: t.Payee, Amount: t.Amount})
		}
	}
	return out
}

// question is what a person has to decide or to do before a debt can be converted, with what each answer
// leads to. An answer that is not possible is nil.
type question struct {
	code         string
	statement    time.Time
	shown, typed *debtsign.Result
}

func (q question) add(problems *kernel.Problems, account domain.Account) {
	if q.code == ProblemDebtStatement {
		problems.Add("reading", q.code, account.Name, q.statement)
		return
	}
	problems.Add("reading", q.code)
}

// questionOf says what a conversion that asks is about. When neither answer is possible it is what
// has to be put right first, so that there is always a way on.
func questionOf(in debtsign.Records, asked debtsign.Result) question {
	if asked.Reason == debtsign.OtherCurrency {
		return question{code: ProblemDebtCurrency}
	}
	shown, typed := debtsign.Convert(in, debtsign.AsShown), debtsign.Convert(in, debtsign.AsTyped)
	q := question{code: ProblemDebtUnclear}
	switch asked.Reason {
	case debtsign.CheckedDiffers:
		q.code = ProblemDebtChecked
	case debtsign.Unsynced:
		q.code = ProblemDebtUnsynced
	}
	if shown.Outcome == debtsign.Converted {
		q.shown = &shown
	}
	if typed.Outcome == debtsign.Converted {
		q.typed = &typed
	}
	switch {
	case asked.Reason != debtsign.Unsynced:
	case q.typed != nil:
		q.shown = nil // no entry is in question, so it would be the same answer
	case q.shown != nil:
		q.code = ProblemDebtChecked
	}
	switch {
	case asked.Reason == debtsign.OutOfRange:
		q.code = ProblemDebtRange
	case q.shown != nil || q.typed != nil:
	case shown.Reason == debtsign.OutOfRange:
		q.code = ProblemDebtRange
	default:
		q.code, q.statement = ProblemDebtStatement, shown.Statement
	}
	return q
}

// beforeConversion returns converted rows with the amounts they had.
func beforeConversion(rows []domain.Transaction) []domain.Transaction {
	was := slices.Clone(rows)
	for i, row := range was {
		if row.DebtMark.Of(row.ID) && row.DebtMark.Read == domain.DebtTurned {
			was[i].Amount.Amount, was[i].MoneyBack = row.DebtMark.Was, row.MoneyBack || row.DebtMark.WasBack
		}
	}
	return was
}

// repairDebt is the name of the command in the history.
const repairDebt = "accounts.repair-debt"

func (s service) RepairDebt(ctx context.Context, accountID string, repair DebtRepair) (kernel.Receipt, error) {
	plan := func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, accountID)
		if err != nil {
			return err
		}
		debts, err := readDebts(tx, repair.Unsynced)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(debts, func(in debtsign.Records) bool { return in.Account.ID == accountID })
		if at < 0 {
			return nil // it has always had the one sign
		}
		in := debts[at]
		next := debtsign.Convert(in, repair.Reading)
		if next.Outcome == debtsign.Unchanged {
			return nil
		}
		var problems kernel.Problems
		if next.Outcome == debtsign.Ask && !next.Changed {
			questionOf(in, next).add(&problems, account)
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
		} else if next.Account.DebtRepair, err = correctedReport(*account.DebtRepair, in.Rows, next.Rows); err != nil {
			return err
		}
		if err := unfile(tx, in.Rows, next.Rows); err != nil {
			return err
		}
		return putConverted(tx, in, next.Records)
	}
	return s.k.Do(ctx, kernel.Command{Name: repairDebt, Needs: kernel.EditRecords, Plan: plan})
}

// correctedReport is the report of the first conversion with the entries that it had read as purchases
// and that are payments after all.
func correctedReport(report domain.DebtRepair, was, now []domain.Transaction) (*domain.DebtRepair, error) {
	for i, row := range was {
		if !row.DebtMark.Of(row.ID) || row.DebtMark.Checks != "" || row.Amount == now[i].Amount {
			continue
		}
		change, err := now[i].Amount.Sub(row.Amount)
		if err != nil {
			return nil, err
		}
		if report.After, err = money.Add(report.After, change.Amount); err != nil {
			return nil, err
		}
	}
	return &report, nil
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
// later conversion leaves it alone. An entry cannot leave a debt that still waits for its conversion:
// whether it is a charge or a payment is only settled then.
func markEntries(tx *kernel.Tx) error {
	rows, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, d := range rows {
		if d.After == nil {
			continue
		}
		if d.Before != nil && d.Before.AccountID != d.After.AccountID {
			if err := settled(tx, *d.Before); err != nil {
				return err
			}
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

// settled refuses to move an entry away from a debt that waits for its conversion.
func settled(tx *kernel.Tx, row domain.Transaction) error {
	from, found, err := kernel.Get(tx, kernel.Accounts, row.AccountID)
	if err != nil || !found || !debtsign.Unsettled(row, from) {
		return err
	}
	return refuse("accountId", ProblemDebtMove, from.Name)
}

// keepSign refuses an undo that would bring a record back to a converted debt the way it was before,
// with the old sign: one that was deleted, or moved away, before the conversion. Nothing else can do
// so, because markEntries marks what other commands write. A record that came in late and was removed
// after the conversion may come back, and is converted then.
func keepSign(tx *kernel.Tx) error {
	type arrival struct{ table, id, account string }
	var arrivals []arrival
	rows, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, d := range rows {
		if d.After != nil && !d.After.DebtMark.Of(d.ID) && (d.Before == nil || d.Before.AccountID != d.After.AccountID) {
			arrivals = append(arrivals, arrival{kernel.Transactions.Table(), d.ID, d.After.AccountID})
		}
	}
	snapshots, err := kernel.Deltas(tx, kernel.BalanceSnapshots)
	if err != nil {
		return err
	}
	for _, d := range snapshots {
		if d.After != nil && !d.After.DebtMark.Of(d.ID) && d.Before == nil {
			arrivals = append(arrivals, arrival{kernel.BalanceSnapshots.Table(), d.ID, d.After.AccountID})
		}
	}
	var history []auditlog.Entry
	for _, a := range arrivals {
		account, found, err := kernel.Get(tx, kernel.Accounts, a.account)
		if err != nil {
			return err
		}
		if !found || account.DebtRepair == nil {
			continue
		}
		if history == nil {
			if history, err = kernel.List(tx, kernel.History); err != nil {
				return err
			}
		}
		var last time.Time
		for _, e := range history {
			if e.At.After(last) && slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.Table == a.table && c.ID == a.id }) {
				last = e.At
			}
		}
		if !last.IsZero() && !last.After(account.DebtRepair.At) {
			return refuse("", ProblemDebtRestore, account.Name)
		}
	}
	return nil
}
