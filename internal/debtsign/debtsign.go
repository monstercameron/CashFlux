// SPDX-License-Identifier: MIT

// Package debtsign rewrites a debt that stores what is owed as a positive number into the one
// convention the rest of the app counts on: a charge is negative, a payment is positive, and a debt
// has a negative balance (#530).
//
// On such a debt the entries do not agree with each other. Transfers, documents that were read and
// corrections were booked the way the account stores amounts, so a charge is positive. Entries typed
// by hand and bills that were due were booked as money in or out, so a charge is negative and has
// lowered the debt. The first kind changes sign, the second keeps it.
//
// Balances that somebody checked stay to the cent. A correction makes up for the kept entries before
// it, and entries on a statement that matched were right for the balance, so they change sign.
// A conversion after which an account would no longer agree with a statement does not happen.
//
// Nothing here guesses. Where an entry does not show how it was booked and no checked balance settles
// it, the account is left alone until a person says which of the two balances is right.
//
// Every record that was dealt with has a domain.DebtMark. That makes it safe to convert again, also
// after records of a device that had not converted yet, or had done so by itself, came in.
package debtsign

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Outcome says what became of an account.
type Outcome string

// The outcomes.
const (
	// Unchanged is an account with nothing to convert.
	Unchanged Outcome = "unchanged"
	Converted Outcome = "converted"
	// Ask is an account that needs a person to choose a Reading. A debt that was not converted
	// before is not changed at all. On one that was, only the entries in question are left.
	Ask Outcome = "ask"
)

// Reason says why somebody has to be asked.
type Reason string

// The reasons.
const (
	// UnknownEntries do not show how they were booked, and no checked balance settles it.
	UnknownEntries Reason = "unknown-entries"
	// CheckedDiffers means that a balance somebody checked would not stay as it was.
	CheckedDiffers Reason = "checked-differs"
	// OutOfRange means that an amount cannot be turned around or added up.
	OutOfRange Reason = "out-of-range"
	// OtherCurrency means that an entry is not in the currency of the account, so there is no
	// balance to compare. No reading helps: the entry has to be put right first.
	OtherCurrency Reason = "other-currency"
	// Unsynced means that expenses would be read as purchases only because nothing here speaks for a
	// payment, and what does may still be on another device.
	Unsynced Reason = "unsynced"
)

// Reading is how a person wants the entries in question to be read.
type Reading string

// The readings.
const (
	Undecided Reading = ""
	// AsShown takes the entries in question the way the account stores them, so that each goes on
	// counting in the balance as it did. The balance is only the one the account shows when these are
	// all there is to correct: what is certainly a charge and had lowered the debt still raises it.
	AsShown Reading = "shown"
	// AsTyped takes the entries in question for what they say: money in or money out. Expenses that
	// only had to wait for other devices are purchases with either reading.
	AsTyped Reading = "typed"
)

// Records are an account and what belongs to it.
type Records struct {
	Account domain.Account
	// Rows are its transactions in any order. The result has them in the same order.
	Rows []domain.Transaction
	// Snapshots are the recorded starting balances of the account.
	Snapshots []domain.BalanceSnapshot
	// Payments has the ids of expenses that may have been payments, see Household.Payments.
	Payments map[string]bool
	// FlowScanned is set when scanned entries on this debt were already stored as money in or out
	// (charges negative, payments positive) rather than following the positive-owed convention.
	FlowScanned bool
	// Unsynced is set while records of other devices may not have come in yet.
	Unsynced bool
}

// Result is what a conversion leads to. Records are the ones given where nothing changed.
type Result struct {
	Outcome Outcome
	Reason  Reason
	Records
	// Changed is set when Records differ from the ones given.
	Changed bool
	// Before and After are the balance of all entries as a person reads it: money owed is negative.
	Before money.Money
	After  money.Money
	// Open are the ids of the entries that do not show how they were booked.
	Open []string
	// Alone are the ids of expenses that are purchases unless another device has what speaks for a
	// payment. There are none when Records.Unsynced is not set.
	Alone []string
	// Statement is the day of the oldest match with a statement that would no longer hold, when that is
	// why the Reason is CheckedDiffers. Without that match and the ones after it, no match is in the way.
	Statement time.Time
}

// Waiting reports whether an account still stores what is owed as a positive number.
func Waiting(account domain.Account) bool {
	return reconcile.ConventionFor(account) == reconcile.PositiveOwed
}

// Convert rewrites a debt. The caller fills in Account.DebtRepair. Converting the result again
// changes nothing.
func Convert(in Records, reading Reading) Result {
	out := Result{Outcome: Unchanged, Records: in, Before: money.Zero(in.Account.Currency), After: money.Zero(in.Account.Currency)}
	first := Waiting(in.Account)
	if !first && in.Account.DebtRepair == nil {
		return out
	}
	late := first || unread(in)
	if !late && madeUp(in.Rows) {
		return out
	}
	foreign := otherCurrency(in)
	if foreign && late {
		out.Outcome, out.Reason = Ask, OtherCurrency
		return out
	}
	was, ok := shown(in)
	if !ok {
		out.Outcome, out.Reason = Ask, OutOfRange
		return out
	}
	out.Before, out.After = money.New(was, in.Account.Currency), money.New(was, in.Account.Currency)

	reads := read(in, reading)
	for i, r := range reads {
		if r.open {
			out.Open = append(out.Open, in.Rows[i].ID)
		}
		if r.alone {
			out.Alone = append(out.Alone, in.Rows[i].ID)
		}
	}
	undecided := len(out.Open)+len(out.Alone) > 0 && reading == Undecided
	if undecided {
		out.Outcome, out.Reason = Ask, UnknownEntries
		if len(out.Open) == 0 {
			out.Reason = Unsynced
		}
		if first {
			return out
		}
	}
	next, changed, ok := rewrite(in, reads)
	if ok && changed && !keepsChecked(in, next, first) {
		if reading == AsShown && first {
			next, changed, ok = rewrite(in, turnAll(in))
		}
		match, breaks := brokenMatch(in, next)
		if reading != AsShown || !first || ok && breaks {
			out.Outcome, out.Reason, out.Statement = Ask, CheckedDiffers, match.Through()
			return out
		}
	}
	after, fits := total(next.Account.OpeningBalance.Amount, next.Rows)
	if !ok || !fits {
		out.Outcome, out.Reason = Ask, OutOfRange
		return out
	}
	if !changed {
		return out
	}
	out.Records, out.Changed, out.After = next, true, money.New(after, in.Account.Currency)
	if !undecided {
		out.Outcome = Converted
	}
	return out
}

// Through returns the balance of a debt before and after a conversion at the end of a day, as a person reads
// it. in are the records that next was made from. Result has the balances of all entries, also of those that
// are dated ahead, which the account does not count yet. ok is false when a balance is out of range.
func (next Result) Through(in Records, day time.Time) (before, after money.Money, ok bool) {
	until := func(rows []domain.Transaction) []domain.Transaction {
		return slices.DeleteFunc(slices.Clone(rows), func(t domain.Transaction) bool {
			return dateutil.CalendarDayUTC(t.Date).After(dateutil.CalendarDayUTC(day))
		})
	}
	in.Rows = until(in.Rows)
	was, ok := shown(in)
	is := was
	if ok && next.Changed {
		is, ok = total(next.Account.OpeningBalance.Amount, until(next.Rows))
	}
	return money.New(was, in.Account.Currency), money.New(is, in.Account.Currency), ok
}

// shown is the balance an account reads now. An account that was converted has it as it is stored.
func shown(in Records) (int64, bool) {
	if !Waiting(in.Account) {
		return total(in.Account.OpeningBalance.Amount, in.Rows)
	}
	return before(in, everything)
}

// before is what the rows that count added up to while the debt was stored as positive, as a person
// read it. A row that was converted already remembers its amount from then.
func before(in Records, counts func(domain.Transaction) bool) (int64, bool) {
	sum, ok := in.Account.OpeningBalance.Amount, true
	for _, row := range in.Rows {
		if !counts(row) {
			continue
		}
		amount := row.Amount.Amount
		switch {
		case !row.DebtMark.Of(row.ID):
		case row.DebtMark.Read == domain.DebtNew:
			amount, ok = negate(amount, ok)
		default:
			amount = row.DebtMark.Was
		}
		sum, ok = add(sum, amount, ok)
	}
	return negate(sum, ok)
}

// rewrite returns the records in the one convention. Without rows that were converted before, it is
// CashFlux.DebtSign.convert in formal/lean, which has the proofs.
func rewrite(in Records, reads []entry) (next Records, changed, ok bool) {
	next, ok = in, true
	if Waiting(in.Account) {
		changed = true
		next.Account.LiabilitySign = domain.LiabilityNegativeOwed
		next.Account.OpeningBalance.Amount, ok = negate(in.Account.OpeningBalance.Amount, ok)
	}
	next.Snapshots = append([]domain.BalanceSnapshot(nil), in.Snapshots...)
	for i := range next.Snapshots {
		s := &next.Snapshots[i]
		if s.DebtMark.Of(s.ID) {
			continue
		}
		s.DebtMark = &domain.DebtMark{ID: s.ID, Read: domain.DebtTurned, Was: s.BalanceMinor}
		s.BalanceMinor, ok = negate(s.BalanceMinor, ok)
		changed = true
	}
	next.Rows = append([]domain.Transaction(nil), in.Rows...)
	for i, r := range reads {
		row := &next.Rows[i]
		if r.read == "" {
			continue
		}
		changed = true
		row.DebtMark = &domain.DebtMark{ID: row.ID, Read: r.read, Chosen: r.chosen, Was: row.Amount.Amount, Day: dayOf(*row), Stated: r.stated, Checks: r.checks}
		if r.read != domain.DebtTurned {
			continue
		}
		row.Amount.Amount, ok = negate(row.Amount.Amount, ok)
		row.Splits = append([]domain.CategorySplit(nil), row.Splits...)
		for s := range row.Splits {
			row.Splits[s].Amount.Amount, ok = negate(row.Splits[s].Amount.Amount, ok)
		}
	}
	made, fits := makeUp(next.Rows)
	return next, changed || made, ok && fits
}

// brokenMatch returns the first match with a statement that held and would no longer do so. Matches
// where somebody accepted a difference count too.
func brokenMatch(in, next Records) (domain.Reconciliation, bool) {
	for _, match := range in.Account.Reconciliations {
		if reconcile.Holds(in.Account, in.Rows, match) && !reconcile.Holds(next.Account, next.Rows, match) {
			return match, true
		}
	}
	return domain.Reconciliation{}, false
}

// keepsChecked reports whether every balance that was matched with a statement, or set to what
// somebody said it was, still is what it was. The balances themselves can only be compared the first
// time, while the debt is stored as positive.
func keepsChecked(in, next Records, first bool) bool {
	if _, breaks := brokenMatch(in, next); breaks {
		return false
	}
	if !first {
		return true
	}
	same := func(covers func(domain.Transaction) bool) bool {
		late := map[string]bool{}
		sum, ok := next.Account.OpeningBalance.Amount, true
		for _, row := range next.Rows {
			late[row.ID] = row.DebtMark.Read == domain.DebtKeptAfter
			if covers(row) && !late[row.ID] {
				sum, ok = add(sum, row.Amount.Amount, ok)
			}
		}
		was, fits := before(in, func(row domain.Transaction) bool { return covers(row) && !late[row.ID] })
		return ok && fits && sum == was
	}
	matches := matchesOf(in.Account)
	for _, match := range matches {
		if !same(func(row domain.Transaction) bool {
			stated := statedFrom(row, matches)
			return stated != "" && stated <= match.day && !row.IsBalanceCheckpoint()
		}) {
			return false
		}
	}
	for _, c := range corrections(next.Rows) {
		if c.DebtMark.Checks == domain.DebtChecksBalance && !same(func(row domain.Transaction) bool { return dayOf(row) <= c.DebtMark.Day }) {
			return false
		}
	}
	return true
}

// otherCurrency reports whether an entry cannot be added to the balance of its account.
func otherCurrency(in Records) bool {
	return slices.ContainsFunc(in.Rows, func(row domain.Transaction) bool {
		return !strings.EqualFold(row.Amount.Currency, in.Account.Currency)
	})
}

// unread reports whether a record has not been converted yet, or has to be looked at again.
func unread(in Records) bool {
	matches := matchesOf(in.Account)
	return slices.ContainsFunc(in.Rows, func(row domain.Transaction) bool { return !row.DebtMark.Of(row.ID) || in.reopens(row, matches) }) ||
		slices.ContainsFunc(in.Snapshots, func(s domain.BalanceSnapshot) bool { return !s.DebtMark.Of(s.ID) })
}

func dayOf(row domain.Transaction) string {
	return dateutil.CalendarDayUTC(row.Date).Format(day)
}

func everything(domain.Transaction) bool { return true }

// total adds the rows to a starting amount.
func total(sum int64, rows []domain.Transaction) (int64, bool) {
	ok := true
	for _, row := range rows {
		sum, ok = add(sum, row.Amount.Amount, ok)
	}
	return sum, ok
}

func add(a, b int64, ok bool) (int64, bool) {
	sum, err := money.Add(a, b)
	return sum, ok && err == nil
}

func negate(a int64, ok bool) (int64, bool) {
	negative, err := money.Neg(a)
	return negative, ok && err == nil
}
