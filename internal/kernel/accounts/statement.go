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
	"github.com/monstercameron/CashFlux/internal/provisional"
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

	// Today is the account's balance as of today before finishing, After is what it will be after
	// FinishReconciliation runs, and AfterAdjust is what it would be after AdjustToStatement and
	// FinishReconciliation. KeepingCorrections is set when the statement agrees with the balance of
	// its day from provisional corrections, so those corrections stay as cleared statement adjustments.
	// ReplacingCorrections is set when finishing removes one or more earlier provisional balance corrections.
	// AdjustInterestMonths is how many later booked loan months change interest if AdjustToStatement runs.
	Today                money.Money
	After                money.Money
	AfterAdjust          money.Money
	KeepingCorrections   bool
	ReplacingCorrections bool
	AdjustInterestMonths int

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
		out, err := compare(r, accountID, statement, s.k.Now(), s.k.Today())
		out.CanEdit = s.k.Allows(kernel.EditRecords)
		return out, err
	})
}

// compare builds the comparison with a statement, or with the unfinished one when there is none.
// Balance corrections are left out: they stand in for what the statement now says.
func compare(r kernel.Reader, accountID string, statement *Statement, now, today time.Time) (Reconciliation, error) {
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
	if err := checkOpening(account, "balance"); err != nil {
		return Reconciliation{}, err
	}

	own, err := readOwnEntries(r, account.ID)
	if err != nil {
		return Reconciliation{}, err
	}
	// What is in another currency is no part of the balance, and its amount would read as one of the account.
	rows := slices.DeleteFunc(own, func(t domain.Transaction) bool { return !ledger.Countable(account, t.Amount) })
	if err := out.fillRows(r, account, rows, kept, now, today); err != nil {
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

// fillRows populates the cleared, open, ticked and projected balances for a statement comparison.
func (r *Reconciliation) fillRows(rd kernel.Reader, account domain.Account, rows []domain.Transaction, kept match, now, today time.Time) error {
	convention := reconcile.ConventionFor(account)
	stated := func(minor int64) money.Money { return money.New(reconcile.Stated(minor, convention), account.Currency) }
	shown := func(t domain.Transaction) StatementRow {
		return StatementRow{ID: t.ID, Day: t.Date, Description: t.Desc, Payee: t.Payee, Amount: stated(t.Amount.Amount)}
	}
	for _, t := range rows {
		switch {
		case slices.Contains(kept.BookedIDs, t.ID) && t.ID == reconcile.AdjustmentID(t.ID): // never an entry of a person
			r.BookedIDs = append(r.BookedIDs, t.ID)
		case t.Cleared && slices.Contains(kept.TickedIDs, t.ID):
			r.Ticked = append(r.Ticked, shown(t))
		}
	}
	slices.SortStableFunc(r.Ticked, func(a, b StatementRow) int { return a.Day.Compare(b.Day) })

	todayBooked, err := ledger.BalanceThrough(account, rows, today)
	if err != nil {
		return err
	}
	r.Today = stated(todayBooked.Amount)
	r.After, r.AfterAdjust = r.Today, r.Today

	plain := slices.DeleteFunc(slices.Clone(rows), domain.Transaction.IsBalanceCheckpoint)
	cleared, err := ledger.ClearedBalanceThrough(account, plain, r.Statement.Day)
	if err != nil {
		return err
	}
	keeping, checkSum, _, err := statementChecks(account, rows, r.Statement, r.BookedIDs)
	if err != nil {
		return unusableBalance()
	}
	r.KeepingCorrections = keeping
	clearedStored := cleared.Amount
	if keeping {
		if clearedStored, err = money.Add(clearedStored, checkSum); err != nil {
			return unusableBalance()
		}
	}
	r.Cleared = stated(clearedStored)
	open, later := reconcile.UnclearedThrough(account.ID, plain, r.Statement.Day)
	slices.SortStableFunc(open, func(a, b domain.Transaction) int { return a.Date.Compare(b.Date) })
	r.Later = len(later)
	r.Outstanding = money.Zero(account.Currency)
	for _, t := range open {
		row := shown(t)
		r.Open = append(r.Open, row)
		if r.Outstanding, err = r.Outstanding.Add(row.Amount); err != nil {
			return err
		}
	}
	if err := r.measure(); err != nil {
		return err
	}
	return r.projectToday(rd, account, rows, now, today)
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

// statementChecks reports whether the statement agrees with what the person had said for its day,
// or with what the page shows for that day because of provisional balance corrections. When it
// does, storedSum is the stored sum of those corrections and skipIDs are any same-day manual
// entries entered on top of a said balance that are not part of the statement.
func statementChecks(account domain.Account, rows []domain.Transaction, statement Statement, bookedIDs []string) (keeping bool, storedSum int64, skipIDs []string, err error) {
	if statement.Balance == nil {
		return false, 0, nil, nil
	}
	checks := provisional.Through(account, rows, statement.Day)
	if len(checks) == 0 {
		return false, 0, nil, nil
	}
	amounts := make([]int64, len(checks))
	for i, c := range checks {
		amounts[i] = c.Amount.Amount
	}
	if storedSum, err = money.SumMinor(amounts...); err != nil || storedSum == 0 {
		return false, 0, nil, err
	}
	withoutBooked := rows
	if len(bookedIDs) > 0 {
		withoutBooked = slices.DeleteFunc(slices.Clone(rows), func(t domain.Transaction) bool {
			return slices.Contains(bookedIDs, t.ID)
		})
	}
	booked, err := ledger.BalanceThrough(account, withoutBooked, statement.Day)
	if err != nil {
		return false, 0, nil, err
	}
	convention := reconcile.ConventionFor(account)
	if reconcile.Stated(booked.Amount, convention) == statement.Balance.Amount {
		return true, storedSum, nil, nil
	}
	saidOnDay, hasSaid := provisional.On(account.SaidBalances, statement.Day)
	if !hasSaid || saidOnDay.Minor != statement.Balance.Amount {
		return false, 0, nil, nil
	}
	onTopRows, known := provisional.OnTop(account, withoutBooked, saidOnDay)
	if !known {
		return false, 0, nil, nil
	}
	for _, r := range onTopRows {
		skipIDs = append(skipIDs, r.ID)
	}
	return true, storedSum, skipIDs, nil
}

// projectToday computes Today's balance after FinishReconciliation, and after AdjustToStatement
// followed by FinishReconciliation.
func (r *Reconciliation) projectToday(rd kernel.Reader, account domain.Account, rows []domain.Transaction, now, today time.Time) error {
	if !r.Compared {
		return nil
	}
	r.ReplacingCorrections = !r.KeepingCorrections && len(provisional.SupersededBy(account, rows, r.Statement.Day)) > 0
	after, _, err := afterFinish(rd, account, rows, r.Statement.Day, now, today, r.KeepingCorrections, nil)
	if err != nil {
		return unusableBalance()
	}
	r.After, r.AfterAdjust = after, after
	if r.Matches {
		return nil
	}
	convention := reconcile.ConventionFor(account)
	adjMinor, err := reconcile.Correction(reconcile.Stored(r.Cleared.Amount, convention), r.Statement.Balance.Amount, convention)
	if err != nil {
		return nil
	}
	extra := domain.Transaction{
		ID: reconcile.AdjustmentID("preview"), AccountID: account.ID, Date: r.Statement.Day,
		Amount: money.New(adjMinor, account.Currency), Cleared: true, Source: domain.TxnSourceManual,
	}
	if adjusted, months, err := afterFinish(rd, account, rows, r.Statement.Day, now, today, r.KeepingCorrections, &extra); err == nil {
		r.AfterAdjust, r.AdjustInterestMonths = adjusted, months
	}
	return nil
}

// afterFinish simulates the account's balance on today after FinishReconciliation (including loan
// interest recalculation and holdSaid for any later said balances) runs, optionally with an extra
// statement adjustment entry, and returns how many later booked loan months change interest.
func afterFinish(rd kernel.Reader, account domain.Account, rows []domain.Transaction, day, now, today time.Time, keeping bool, extra *domain.Transaction) (money.Money, int, error) {
	sim := slices.Clone(rows)
	if extra != nil {
		sim = append(sim, *extra)
	}
	removed := false
	if keeping {
		for i := range sim {
			if sim[i].AccountID == account.ID && sim[i].IsBalanceCheckpoint() && !dateutil.CalendarDayUTC(sim[i].Date).After(day) {
				sim[i].BalanceCheckpointAt = time.Time{}
				sim[i].Cleared = true
			}
		}
	} else {
		superseded := provisional.SupersededBy(account, sim, day)
		removed = len(superseded) > 0
		sim = slices.DeleteFunc(sim, func(t domain.Transaction) bool { return slices.Contains(superseded, t.ID) })
	}
	afterAcc := account
	afterAcc.SaidBalances = provisional.After(account.SaidBalances, day)
	saidAfter, err := saidAfterDay(account, rows, day)
	if err != nil {
		return money.Money{}, 0, err
	}
	if len(saidAfter) > 0 {
		changes, err := provisional.Hold(afterAcc, saidAfter, sim)
		if err != nil {
			return money.Money{}, 0, err
		}
		sim = provisional.Kept(sim, changes)
	}
	var interestMonths int
	if removed || extra != nil {
		var owedDelta int64
		sim, interestMonths, owedDelta, err = followLoanInterest(rd, account, afterAcc, rows, sim, saidAfter, now)
		if err != nil {
			return money.Money{}, 0, err
		}
		if owedDelta == 0 {
			interestMonths = 0
		}
	}
	booked, err := ledger.BalanceThrough(afterAcc, sim, today)
	if err != nil {
		return money.Money{}, 0, err
	}
	return money.New(reconcile.Stated(booked.Amount, reconcile.ConventionFor(account)), account.Currency), interestMonths, nil
}

// saidAfterDay returns the said balances strictly after day, including any older-version
// checkpoints without a SaidBalances entry, matching holdSaid.
func saidAfterDay(account domain.Account, rows []domain.Transaction, day time.Time) ([]domain.SaidBalance, error) {
	out := provisional.After(account.SaidBalances, day)
	for _, row := range provisional.Of(account, rows) {
		if !dateutil.CalendarDayUTC(row.Date).After(day) {
			continue
		}
		if _, named := provisional.On(out, row.Date); named {
			continue
		}
		said, err := provisional.OfCorrection(account, rows, row.Date)
		if err != nil {
			return nil, err
		}
		out = provisional.With(out, said)
	}
	return out, nil
}

// check refuses a statement that cannot be about this account.
func (s *Statement) check(account domain.Account, today time.Time) error {
	var problems kernel.Problems
	if s.Balance != nil {
		switch {
		case s.Balance.Currency != "" && s.Balance.Currency != account.Currency:
			problems.Add("balance", ProblemUnusable)
		case s.Balance.ExceedsMax():
			problems.Add("balance", ProblemTooLarge)
		case s.Owed && s.Balance.IsNegative():
			problems.Add("balance", ProblemNegative)
		default:
			balance := money.New(s.Balance.Amount, account.Currency)
			if s.Owed {
				negated, err := balance.NegChecked()
				if err != nil {
					problems.Add("balance", ProblemTooLarge)
				} else {
					balance = negated
				}
				s.Owed = false
			}
			s.Balance = &balance
		}
	}
	if problems.CheckDay("day", s.Day); !dateutil.Mistyped(s.Day) && s.Day.After(dateutil.CalendarDayUTC(today)) {
		problems.Add("day", ProblemFutureBalance)
	}
	return problems.Err()
}

// period adds up everything recorded since the last reconciliation strictly before day,
// so matching a day again never starts the period after day.
func period(account domain.Account, rows []domain.Transaction, day time.Time) StatementPeriod {
	var first time.Time
	if through, ok := reconcile.ThroughOnOrBefore(account.Reconciliations, day.AddDate(0, 0, -1)); ok {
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
