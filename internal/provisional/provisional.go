// SPDX-License-Identifier: MIT

// Package provisional owns balance checkpoints: the adjustments written when
// someone updates an account's balance from a figure they read somewhere, before
// the statement that will confirm it arrives (C684).
//
// # Why they need their own handling
//
// A checkpoint is real for balances and fiction for reporting. The account really
// does hold that much — that is the whole point of entering it — but the
// difference was not earned or spent, so counting it as income or spending
// invents a payday or a shopping trip that never happened. Before this, updating
// a balance wrote an ordinary "Balance adjustment" transaction, and getting that
// right meant the user remembering to tag it and tick "exclude from reports" by
// hand, every time.
//
// # The part that was missing entirely
//
// Nothing ever took one away. When the statement finally landed and its rows were
// imported, the checkpoint stayed — so the account carried both the real
// transactions AND the adjustment that had been standing in for them, and drifted
// by exactly the adjustment. A stand-in that is never removed is worse than no
// stand-in, because the error compounds with every month someone checks their
// balance.
//
// So what a person said is kept on the account (domain.SaidBalance), and a checkpoint is only what is missing to it: Hold
// works all of them out again whenever an entry comes, changes or goes. Each day that somebody named has the balance that
// they said, whatever is said for other days. A checkpoint is superseded in two ways: another balance is said for the
// same day, or the account is reconciled through its day or a later one. The statement has then said what the balance was.
package provisional

import (
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Tag is attached to every checkpoint so it is findable from the ledger's own
// filters, without the user having to have thought of it in advance.
const Tag = domain.BalanceCheckpointTag

// FallbackDesc is used when a caller supplies no wording. A transaction must
// describe itself or the store refuses it, and a package with no strings of its
// own would otherwise hand back a row that cannot be written.
const FallbackDesc = "Balance checkpoint"

// Of returns the checkpoints on one account, oldest first. One in another currency says nothing about the balance of the
// account: somebody said it when the account was in that currency for them, and it waits to be separated.
func Of(account domain.Account, txns []domain.Transaction) []domain.Transaction {
	var out []domain.Transaction
	for _, t := range txns {
		if t.AccountID == account.ID && t.IsBalanceCheckpoint() && ledger.Countable(account, t.Amount) {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].BalanceCheckpointAt.Equal(out[j].BalanceCheckpointAt) {
			return out[i].BalanceCheckpointAt.Before(out[j].BalanceCheckpointAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// New builds the checkpoint row that moves an account from currentMinor to
// targetMinor as of a date.
//
// It reports ok=false when there is nothing to record: a target equal to the
// current balance needs no adjustment, and writing a zero-amount row would leave
// a permanent artefact saying nothing.
//
// The row is marked excluded from reports here rather than by the caller, because
// "the user has to remember to tick a box" is the failure this replaces.
//
// desc is required and comes from the caller, because the wording belongs to the
// UI layer and this package holds no strings. Passing an empty one yields a row
// the store will refuse (a transaction must describe itself), so New fills in a
// plain fallback rather than handing back something that cannot be written.
func New(id, accountID, desc string, currentMinor, targetMinor int64, currency string, asOf, postedAt time.Time) (domain.Transaction, bool) {
	delta := targetMinor - currentMinor
	if delta == 0 {
		return domain.Transaction{}, false
	}
	if asOf.IsZero() {
		asOf = postedAt
	}
	if strings.TrimSpace(desc) == "" {
		desc = FallbackDesc
	}
	return domain.Transaction{
		ID: id, AccountID: accountID, Desc: desc,
		// Posted on the as-of date, not the day it was typed: a balance read on
		// Friday and entered on Monday belongs to Friday, or every figure computed
		// over a date range puts it in the wrong one.
		Date:                asOf,
		Amount:              money.New(delta, currency),
		BalanceCheckpointAt: asOf,
		Tags:                []string{Tag},
		// Real for balances, invisible to reporting — the two halves of what a
		// checkpoint IS, and neither is the user's job to remember.
		ExcludeFromReports: true,
		Cleared:            false,
		Reviewed:           true,
		Source:             domain.TxnSourceManual,
	}, true
}

// Through returns the balance checkpoints on an account dated on or before through, oldest first.
func Through(account domain.Account, txns []domain.Transaction, through time.Time) []domain.Transaction {
	var out []domain.Transaction
	for _, t := range Of(account, txns) {
		if !t.BalanceCheckpointAt.After(dayEnd(through)) {
			out = append(out, t)
		}
	}
	return out
}

// SupersededBy returns the ids of checkpoints on an account that a
// reconciliation through the given date has retired.
//
// Reconciling says what the balance actually was, so any guess standing in for it
// up to that date has done its job. A checkpoint dated AFTER the reconciliation
// survives: it is a guess about a period the statement has not covered yet.
func SupersededBy(account domain.Account, txns []domain.Transaction, through time.Time) []string {
	rows := Through(account, txns, through)
	out := make([]string, len(rows))
	for i, t := range rows {
		out[i] = t.ID
	}
	return out
}

// dayEnd pushes a date to the last instant of its calendar day, so a checkpoint
// timestamped mid-afternoon on the statement's closing date counts as covered by
// it. Statement dates are date-only; transaction dates carry a time.
func dayEnd(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 23, 59, 59, int(time.Second-time.Nanosecond), t.Location())
}

// TotalMinor sums the checkpoints in a set — how much of a balance is standing on
// a guess rather than on transactions. Reports and cash-flow figures exclude these
// rows, so this is the number that explains why a balance and a period's activity
// do not add up.
func TotalMinor(txns []domain.Transaction) int64 {
	var sum int64
	for _, t := range txns {
		if t.IsBalanceCheckpoint() {
			sum += t.Amount.Amount
		}
	}
	return sum
}
