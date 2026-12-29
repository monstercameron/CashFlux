// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/worksheet"
)

// Statement is what the bank says: the balance at the end of a day. Money owed is negative.
type Statement struct {
	// Balance is nil until it is typed in.
	Balance *money.Money
	// Owed says that Balance is what is owed, typed without a sign.
	Owed bool
	Day  time.Time
}

// AsTyped returns the statement as a person types it for a debt: without a sign, and Owed unless they have money there.
func (s Statement) AsTyped() (Statement, error) {
	if s.Owed || s.Balance == nil {
		return s, nil
	}
	size, err := s.Balance.AbsChecked()
	return Statement{Balance: &size, Owed: !s.Balance.IsPositive(), Day: s.Day}, err
}

// Reconciliation compares an account with a statement.
type Reconciliation struct {
	AccountID string
	Account   string
	Currency  string
	// Debt is set when the account is money owed, so that the statement says what is owed.
	Debt      bool
	Statement Statement
	// Resumed is set when the statement is the one of an unfinished reconciliation.
	Resumed bool

	// Cleared is what the transactions add up to that are ticked as being on a statement.
	Cleared money.Money
	// Difference is what the statement has more than Cleared. It means something only when
	// Compared is set. Matches is set when there is none.
	Difference money.Money
	Compared   bool
	Matches    bool

	// Open are the transactions up to the day that are not ticked yet, oldest first, Outstanding
	// is what they add up to, and Later is how many come after the day. DifferenceIfAll is what
	// would remain with all of Open ticked, and AllFit is set when that is nothing and there are several to tick.
	Open            []StatementRow
	Outstanding     money.Money
	Later           int
	DifferenceIfAll money.Money
	AllFit          bool
	// Ticked and BookedIDs are the transactions that were ticked and the adjustments that were
	// booked since the statement was kept, whoever did it. CancelReconciliation takes them back.
	Ticked    []StatementRow
	BookedIDs []string

	Period  StatementPeriod
	History []Reconciled
	CanEdit bool
}

// StatementRow is one transaction to look for on the statement.
type StatementRow struct {
	ID          string
	Day         time.Time
	Description string
	Payee       string
	// Amount is what it does to the balance as a person reads it.
	Amount money.Money
}

// Name is what the transaction is known by: who was paid, or else what was written about it. It is empty without either.
func (r StatementRow) Name() string { return cmp.Or(r.Payee, r.Description) }

// TakesOut reports that the transaction lowers the balance.
func (r StatementRow) TakesOut() bool { return r.Amount.IsNegative() }

// StatementPeriod explains the balance of everything that is recorded, ticked or not, from the last
// reconciliation to the day of the statement: Opening + In - Out + Transfers + Corrections = Closing.
type StatementPeriod struct {
	// First is the first day, or zero before the first reconciliation.
	First       time.Time
	Opening     money.Money
	In          money.Money
	Out         money.Money
	Transfers   money.Money
	Corrections money.Money
	Closing     money.Money
}

// Reconciled is one finished reconciliation.
type Reconciled struct {
	Day     time.Time
	Balance money.Money
	// Difference is what was left unexplained when it was finished anyway.
	Difference money.Money
	Forced     bool
}

func (s service) Reconciliation(ctx context.Context, accountID string, statement *Statement) (Reconciliation, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Reconciliation, error) {
		out, err := compare(r, accountID, statement, s.k.Today())
		out.CanEdit = s.k.Allows(kernel.EditRecords)
		return out, err
	})
}

// compare builds the comparison with a statement, or with the unfinished one when there is none.
// Balance corrections are left out: they stand in for what the statement now says.
func compare(r kernel.Reader, accountID string, statement *Statement, today time.Time) (Reconciliation, error) {
	account, err := kernel.Require(r, kernel.Accounts, accountID)
	if err != nil {
		return Reconciliation{}, err
	}
	out := Reconciliation{AccountID: account.ID, Account: account.Name, Currency: account.Currency, Debt: account.IsLiability()}
	kept, started, err := unfinished(r, account)
	if err != nil {
		return Reconciliation{}, err
	}
	if statement != nil {
		out.Statement = *statement
	} else {
		out.Statement, out.Resumed = kept.Statement, started
	}
	if out.Statement.Day.IsZero() {
		out.Statement.Day = today
	}
	out.Statement.Day = dateutil.CalendarDayUTC(out.Statement.Day)
	// What is kept opens even when it cannot be finished as it is, as with a day that is tomorrow on this device:
	// only in the form can it be put right.
	if !out.Resumed {
		if err := out.Statement.check(account, today); err != nil {
			return Reconciliation{}, err
		}
	}

	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return Reconciliation{}, err
	}
	// What is in another currency is no part of the balance, and its amount would read as one of the account.
	rows := slices.DeleteFunc(ownEntries(account.ID, all), func(t domain.Transaction) bool { return !ledger.Countable(account, t.Amount) })
	convention := reconcile.ConventionFor(account)
	stated := func(minor int64) money.Money { return money.New(reconcile.Stated(minor, convention), account.Currency) }
	plain := slices.DeleteFunc(slices.Clone(rows), domain.Transaction.IsBalanceCheckpoint)
	cleared, err := ledger.ClearedBalanceThrough(account, plain, out.Statement.Day)
	if err != nil {
		return Reconciliation{}, err
	}
	out.Cleared = stated(cleared.Amount)
	open, later := reconcile.UnclearedThrough(account.ID, plain, out.Statement.Day)
	slices.SortStableFunc(open, func(a, b domain.Transaction) int { return a.Date.Compare(b.Date) })
	out.Later = len(later)
	out.Outstanding = money.Zero(account.Currency)
	shown := func(t domain.Transaction) StatementRow {
		return StatementRow{ID: t.ID, Day: t.Date, Description: t.Desc, Payee: t.Payee, Amount: stated(t.Amount.Amount)}
	}
	for _, t := range open {
		row := shown(t)
		out.Open = append(out.Open, row)
		if out.Outstanding, err = out.Outstanding.Add(row.Amount); err != nil {
			return Reconciliation{}, err
		}
	}
	for _, t := range rows {
		switch {
		case slices.Contains(kept.BookedIDs, t.ID) && t.ID == reconcile.AdjustmentID(t.ID): // never an entry of a person
			out.BookedIDs = append(out.BookedIDs, t.ID)
		case t.Cleared && slices.Contains(kept.TickedIDs, t.ID):
			out.Ticked = append(out.Ticked, shown(t))
		}
	}
	slices.SortStableFunc(out.Ticked, func(a, b StatementRow) int { return a.Day.Compare(b.Day) })
	if err := out.measure(); err != nil {
		return Reconciliation{}, err
	}
	out.Period = period(account, rows, out.Statement.Day)
	for _, past := range slices.Backward(account.Reconciliations) {
		out.History = append(out.History, Reconciled{
			Day: past.Through(), Balance: past.StatementBalance, Forced: past.Forced,
			Difference: money.New(past.DifferenceMinor, account.Currency),
		})
	}
	return out, nil
}

// measure works out what the statement has more than the ticked transactions, and than all of them.
func (r *Reconciliation) measure() error {
	r.Difference, r.DifferenceIfAll = money.Zero(r.Currency), money.Zero(r.Currency)
	if r.Statement.Balance == nil {
		return nil
	}
	difference, err := r.Statement.Balance.Sub(r.Cleared)
	if err != nil {
		return unusableBalance()
	}
	rest, err := difference.Sub(r.Outstanding)
	if err != nil {
		return unusableBalance()
	}
	r.Difference, r.DifferenceIfAll = difference, rest
	r.Compared, r.Matches = true, difference.IsZero()
	r.AllFit = !r.Matches && len(r.Open) > 1 && rest.IsZero()
	return nil
}

func unusableBalance() error {
	return refuse("balance", ProblemUnusable)
}

// check refuses a statement that cannot be about this account.
func (s *Statement) check(account domain.Account, today time.Time) error {
	var problems kernel.Problems
	if s.Balance != nil && s.Owed {
		balance, err := s.Balance.NegChecked()
		if err != nil {
			problems.Add("balance", ProblemTooLarge)
			return problems.Err()
		}
		s.Balance, s.Owed = &balance, false
	}
	if s.Balance != nil {
		if s.Balance.Currency != "" && s.Balance.Currency != account.Currency {
			problems.Add("balance", ProblemUnusable)
		}
		balance := money.New(s.Balance.Amount, account.Currency)
		s.Balance = &balance
		if balance.ExceedsMax() {
			problems.Add("balance", ProblemTooLarge)
		}
	}
	if problems.CheckDay("day", s.Day); !dateutil.Mistyped(s.Day) && s.Day.After(dateutil.CalendarDayUTC(today)) {
		problems.Add("day", ProblemFutureBalance)
	}
	return problems.Err()
}

// period adds up everything recorded since the last reconciliation.
func period(account domain.Account, rows []domain.Transaction, day time.Time) StatementPeriod {
	var first time.Time
	if through, ok := reconcile.Through(account.Reconciliations); ok {
		first = dateutil.CalendarDayUTC(through).AddDate(0, 0, 1)
	}
	line := worksheet.Build([]domain.Account{account}, rows, first, day.AddDate(0, 0, 1)).Lines[0]
	amount := func(minor int64) money.Money { return money.New(minor, account.Currency) }
	return StatementPeriod{
		First: first, Opening: amount(line.Opening), In: amount(line.In), Out: amount(line.Out),
		Transfers: amount(line.Transfers), Corrections: amount(line.Checkpoints), Closing: amount(line.Computed),
	}
}

// match is a reconciliation somebody left half done: the statement, and what was ticked and booked
// since it was kept.
type match struct {
	Statement Statement `json:"-"`
	TickedIDs []string  `json:"ticked,omitempty"`
	BookedIDs []string  `json:"booked,omitempty"`
}

// unfinished reads the match somebody left half done. It is saved as the balance, the day and the
// rest, in that order. Older ones have no rest, and hold what was typed, which may not be an amount;
// then the balance is missing. A rest that nobody can read is left out. It only says what giving up
// the match would take back; the ticks themselves are on the transactions.
func unfinished(r kernel.Reader, account domain.Account) (match, bool, error) {
	raw, err := kernelread.StatementForm(r, account)
	if err != nil || raw == "" {
		return match{}, false, err
	}
	units, err := kernelread.Units(r)
	if err != nil {
		return match{}, false, err
	}
	parts := append(strings.SplitN(raw, "|", 3), "", "")
	var out match
	if minor, err := money.ParseMinor(strings.TrimSpace(parts[0]), units.Decimals(account.Currency)); err == nil {
		if amount := money.New(minor, account.Currency); !amount.ExceedsMax() {
			out.Statement.Balance = &amount
		}
	}
	if day, err := dateutil.ParseDate(strings.TrimSpace(parts[1])); err == nil {
		out.Statement.Day = day
	}
	if parts[2] != "" {
		var rest match
		if json.Unmarshal([]byte(parts[2]), &rest) == nil {
			out.TickedIDs, out.BookedIDs = rest.TickedIDs, rest.BookedIDs
		}
	}
	return out, true, nil
}

// keepUnfinished stores a half done match.
func keepUnfinished(tx *kernel.Tx, account domain.Account, m match) error {
	balance, day := "", ""
	if m.Statement.Balance != nil {
		units, err := kernelread.Units(tx)
		if err != nil {
			return err
		}
		balance = money.FormatMinor(m.Statement.Balance.Amount, units.Decimals(account.Currency))
	}
	if !m.Statement.Day.IsZero() {
		day = dateutil.FormatDate(m.Statement.Day)
	}
	saved := balance + "|" + day
	if len(m.TickedIDs)+len(m.BookedIDs) > 0 {
		rest, err := json.Marshal(m)
		if err != nil {
			return fmt.Errorf("accounts: write the unfinished match of %q: %w", account.ID, err)
		}
		saved += "|" + string(rest)
	}
	key := reconcile.DraftKey(account.ID)
	others, _, err := kernel.Value(tx, kernel.Values, key)
	if err != nil {
		return err
	}
	all, err := reconcile.WithDraft(others, account.StatementSince, saved)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, key, all)
}

// nextForm leaves the present form of an account behind, for an Undo to come back to, and begins an empty
// one. The caller saves the account.
func nextForm(tx *kernel.Tx, account *domain.Account) error {
	raw, _, err := kernel.Value(tx, kernel.Values, reconcile.DraftKey(account.ID))
	if err != nil {
		return err
	}
	account.StatementSince = reconcile.NextForm(raw, account.StatementSince, tx.Now())
	return nil
}

// noteMatch changes what is remembered about the unfinished match of an account, if there is one.
func noteMatch(tx *kernel.Tx, account domain.Account, change func(*match)) error {
	m, started, err := unfinished(tx, account)
	if err != nil || !started {
		return err
	}
	change(&m)
	return keepUnfinished(tx, account, m)
}

// with returns ids with some more at the end, each once.
func with(ids []string, more ...string) []string {
	out := slices.Clone(ids)
	for _, id := range more {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
