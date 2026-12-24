// SPDX-License-Identifier: MIT

// Package worksheet shows an account's period as the arithmetic it actually is
// (C690):
//
//	opening + money in − money out + transfers + checkpoints = closing
//
// # Why a worksheet rather than another balance
//
// The app is full of figures that are each individually right and never shown
// beside the thing they should add up to. An account card gives a balance;
// reports give income and spending; the reconcile dialog gives a difference. When
// they disagree — and after a statement import they will — there is nowhere to
// look that says WHICH term is wrong. A worksheet is the one artefact that puts
// every term on one line and lets the reader find the odd one themselves.
//
// # The terms, and why each is separate
//
// Transfers are their own column because they are not income or spending, and
// folding them into either is the mistake that started this whole line of work.
// Checkpoints are their own column because they are a stand-in for movement
// rather than movement — reports leave them out, so a worksheet that silently
// folded them in would not reconcile against anything else in the app.
package worksheet

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Line is one account's arithmetic for the period.
//
// Every amount is in the account's own currency and in the STATED convention —
// positive is money you have, negative is money you owe — so a debt's line reads
// the way the account card and the reconcile dialog read it, rather than in
// whichever sign the account happens to store (C683).
type Line struct {
	// Account is the account this line is about.
	Account domain.Account
	// Opening is the balance the account carried into the period.
	Opening int64
	// In and Out are money that arrived and left during the period, excluding
	// transfers and checkpoints. Out is a magnitude.
	In, Out int64
	// Transfers is the net of movement between the household's own accounts —
	// not income, not spending, and the term most often folded into one of them
	// by mistake.
	Transfers int64
	// Checkpoints is the net of provisional balance adjustments in the period.
	// Real for the balance, absent from every report, and therefore the usual
	// answer to "why does my balance not match my spending".
	Checkpoints int64
	// Computed is opening + in − out + transfers + checkpoints: what the ledger
	// says the account closed at.
	Computed int64
}

// Report is the worksheet for one period.
type Report struct {
	// Start and End bound the period, half-open as everywhere else in the app.
	Start, End time.Time
	// Lines is one per account, in the order the accounts were given.
	Lines []Line
}

// Build computes the worksheet for every account over [start, end).
func Build(accounts []domain.Account, txns []domain.Transaction, start, end time.Time) Report {
	byAccount := map[string][]domain.Transaction{}
	for _, t := range txns {
		byAccount[t.AccountID] = append(byAccount[t.AccountID], t)
	}

	r := Report{Start: start, End: end}
	for _, acc := range accounts {
		r.Lines = append(r.Lines, buildLine(acc, byAccount[acc.ID], start, end))
	}
	return r
}

func buildLine(acc domain.Account, rows []domain.Transaction, start, end time.Time) Line {
	conv := reconcile.ConventionFor(acc)
	l := Line{Account: acc, Opening: reconcile.Stated(acc.OpeningBalance.Amount, conv)}

	for _, t := range rows {
		amt := reconcile.Stated(t.Amount.Amount, conv)
		switch {
		case t.Date.Before(start):
			// Everything before the period is opening balance, whatever it was.
			l.Opening += amt
		case !t.Date.Before(end):
			// After the period: not this worksheet's business.
			continue
		case t.IsBalanceCheckpoint():
			l.Checkpoints += amt
		case t.IsTransfer():
			l.Transfers += amt
		case amt > 0:
			l.In += amt
		default:
			l.Out += -amt
		}
	}
	l.Computed = l.Opening + l.In - l.Out + l.Transfers + l.Checkpoints
	return l
}
