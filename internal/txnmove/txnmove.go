// SPDX-License-Identifier: MIT

// Package txnmove reposts a transaction to a different account — the correction
// for a row that arrived on the wrong one.
//
// # Why this exists
//
// An import can put a row on the wrong account: two statements loaded in the
// wrong order, a credit union that exports its sub-accounts into one file, a
// manual entry made before the right account existed. Every other fact about such
// a row is correctable from the editor — payee, amount, date, category, whether
// it is a transfer — and the account it is posted to was not. The only way out
// was to delete the row and retype it, which throws away its links, its splits,
// its history and its id.
//
// # What moving actually touches
//
// AccountID changes, along with the booking signs of the amount and splits
// when the destination uses a different convention. The economic direction,
// magnitude, date, category and payee are preserved.
//
// Two things DO have to follow the move, and they are the reason this is a
// package rather than a one-line setter:
//
//   - A transfer leg's partner names this row's account as ITS counterparty. Move
//     one leg and the other still points at the account the money is no longer on,
//     so the pair stops describing a real movement. The partner comes along.
//   - Currency is not cosmetic. A mismatched row is excluded from the balance
//     fold with an error. Refuse the move rather than hiding the row from the
//     destination's balance or rewriting what the bank actually recorded.
package txnmove

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Reason is why a move would be refused, as a value the UI can turn into its own
// sentence. Err carries the same fact for programmatic callers and for logs, but
// a UI must never render it: "txnmove: this row is in USD and …" tells a person
// the name of a Go package, which is a detail of how the app is built and none of
// their business.
type Reason string

const (
	// ReasonNone means the move is allowed.
	ReasonNone Reason = ""
	// ReasonUnknownAccount means the target account does not exist.
	ReasonUnknownAccount Reason = "unknown-account"
	// ReasonSelfTransfer means the row is a transfer leg and the target is its own
	// counterparty, which would put one account on both sides of a move.
	ReasonSelfTransfer Reason = "self-transfer"
	// ReasonCurrency means the row's currency is not the target account's, which
	// would leave a row outside the destination account's currency.
	ReasonCurrency Reason = "currency"
	// ReasonDebtWaits means that the row is on a debt that still waits for its conversion (#530).
	// Until then nobody can say whether its amount means a charge or a payment.
	ReasonDebtWaits Reason = "debt-waits"
)

// Plan is what moving a transaction would do, computed before anything is
// written so the consequence can be shown and confirmed.
type Plan struct {
	// Err is why the move would be refused, if it would be. For callers and logs;
	// see Reason for the value a UI should render copy from.
	Err error
	// Reason is Err as a switchable value, so the surface can write the sentence
	// in the user's language rather than printing a Go error.
	Reason Reason
	// NoOp reports that the row is already on the requested account. Not an error:
	// re-choosing the current account is a person confirming, not a mistake.
	NoOp bool
	// FromName and ToName are the two accounts, for a sentence about the move.
	FromName, ToName string
	// Partner is the transfer counterpart that must follow this move, and
	// HasPartner whether there is one. The partner is returned so a preview can
	// say the pair moves together rather than let a user discover it after.
	Partner    domain.Transaction
	HasPartner bool
	// BreaksReconciliation reports that the row is cleared and dated at or before
	// the SOURCE account's reconciled-through date — so moving it changes a
	// balance somebody has already checked against a statement. Not a refusal: it
	// is exactly the case where a mis-import most needs correcting, and the person
	// doing it is entitled to know what it disturbs.
	BreaksReconciliation bool
}

// PlanMove computes the move of t onto toAccountID without writing anything.
func PlanMove(t domain.Transaction, toAccountID string, accounts []domain.Account,
	txns []domain.Transaction) Plan {
	var p Plan
	from, hasFrom := domain.AccountByID(accounts, t.AccountID)
	if hasFrom {
		p.FromName = from.Name
	}
	to, ok := domain.AccountByID(accounts, toAccountID)
	if !ok {
		p.Err, p.Reason = fmt.Errorf("txnmove: account %q not found", toAccountID), ReasonUnknownAccount
		return p
	}
	p.ToName = to.Name
	if toAccountID == t.AccountID {
		p.NoOp = true
		return p
	}
	if hasFrom && debtsign.Unsettled(t, from) {
		p.Err, p.Reason = fmt.Errorf("txnmove: %s has not been converted yet", from.Name), ReasonDebtWaits
		return p
	}
	// A transfer cannot have itself on both sides. Moving a leg onto its own
	// counterparty would make it exactly that, so it is refused with the reason
	// rather than silently clearing the transfer.
	if t.IsTransfer() && t.TransferAccountID == toAccountID {
		p.Err, p.Reason = fmt.Errorf("txnmove: %s is already the other side of this transfer", to.Name), ReasonSelfTransfer
		return p
	}
	// Currency: refused, not converted. See the package doc — a mismatch makes the
	// destination account's balance unavailable, and converting would rewrite what
	// the bank recorded.
	if t.Amount.Currency != "" && to.Currency != "" && !strings.EqualFold(strings.TrimSpace(t.Amount.Currency), strings.TrimSpace(to.Currency)) {
		p.Err, p.Reason = fmt.Errorf("txnmove: row is %s, account %s is %s",
			t.Amount.Currency, to.Name, to.Currency), ReasonCurrency
		return p
	}
	if hasFrom && from.InflowSign() != to.InflowSign() {
		if _, err := t.Amount.NegChecked(); err != nil {
			p.Err = fmt.Errorf("txnmove: reverse booking sign: %w", err)
			return p
		}
		for _, s := range t.Splits {
			if _, err := s.Amount.NegChecked(); err != nil {
				p.Err = fmt.Errorf("txnmove: reverse split sign: %w", err)
				return p
			}
		}
	}

	if t.IsTransfer() {
		if partner, found := findPartner(t, txns, accounts); found {
			p.Partner, p.HasPartner = partner, true
		}
	}
	if t.Cleared {
		if hasFrom {
			if through, has := reconcile.Through(from.Reconciliations); has && !t.Date.After(through) {
				p.BreaksReconciliation = true
			}
		}
		if !p.BreaksReconciliation {
			if through, has := reconcile.Through(to.Reconciliations); has && !t.Date.After(through) {
				p.BreaksReconciliation = true
			}
		}
	}
	return p
}

// Apply moves t onto toAccountID and returns the moved row, plus the transfer
// partner updated to name the new account when there is one.
//
// The partner is returned rather than written: this package is pure, and the
// caller writes both rows in one store mutation so a half-moved pair cannot
// survive a failure between them.
func Apply(t domain.Transaction, toAccountID string, accounts []domain.Account,
	txns []domain.Transaction) (moved domain.Transaction, partner domain.Transaction, hasPartner bool, err error) {
	p := PlanMove(t, toAccountID, accounts, txns)
	if p.Err != nil {
		return t, domain.Transaction{}, false, p.Err
	}
	if p.NoOp {
		return t, domain.Transaction{}, false, nil
	}
	moved = t
	moved.AccountID = toAccountID
	if len(t.Splits) > 0 {
		moved.Splits = append([]domain.CategorySplit(nil), t.Splits...)
	}
	if len(t.Tags) > 0 {
		moved.Tags = append([]string(nil), t.Tags...)
	}
	if len(t.MemberIDs) > 0 {
		moved.MemberIDs = append([]string(nil), t.MemberIDs...)
	}
	if len(t.Attachments) > 0 {
		moved.Attachments = append([]domain.AttachmentRef(nil), t.Attachments...)
	}
	from, hasFrom := domain.AccountByID(accounts, t.AccountID)
	to, _ := domain.AccountByID(accounts, toAccountID)
	if hasFrom && from.InflowSign() != to.InflowSign() {
		moved.Amount, err = t.Amount.NegChecked()
		if err != nil {
			return t, domain.Transaction{}, false, fmt.Errorf("txnmove: reverse booking sign: %w", err)
		}
		for i := range moved.Splits {
			moved.Splits[i].Amount, err = moved.Splits[i].Amount.NegChecked()
			if err != nil {
				return t, domain.Transaction{}, false, fmt.Errorf("txnmove: reverse split sign: %w", err)
			}
		}
	}
	if p.HasPartner {
		partner = p.Partner
		// The partner's counterparty was this row's OLD account. It has to name the
		// new one, or the pair describes a movement between accounts that no longer
		// has a row on one end.
		partner.TransferAccountID = toAccountID
		hasPartner = true
	}
	return moved, partner, hasPartner, nil
}

// findPartner locates the far side of a transfer leg. It prefers the durable
// group id (C680) and falls back to the resemblance match for legs written
// before that existed — the same order appstate uses, for the same reason: an
// edited or FX pair never satisfies the resemblance test.
func findPartner(t domain.Transaction, txns []domain.Transaction, accounts []domain.Account) (domain.Transaction, bool) {
	if t.TransferGroupID != "" {
		for _, c := range txns {
			if c.ID != t.ID && c.TransferGroupID == t.TransferGroupID {
				return c, true
			}
		}
		// Grouped but alone: do NOT fall through and adopt a look-alike. A row that
		// names a relationship whose other end is missing is a question for a
		// person, not an invitation to guess.
		return domain.Transaction{}, false
	}
	for _, c := range txns {
		if c.ID == t.ID || !c.IsTransfer() {
			continue
		}
		if c.AccountID == t.TransferAccountID && c.TransferAccountID == t.AccountID &&
			sameDay(c.Date, t.Date) {
			match, found := txnclassify.FindReciprocal(t, t.TransferAccountID, []domain.Transaction{c}, accounts...)
			if !found || !match.Exact {
				continue
			}
			return c, true
		}
	}
	return domain.Transaction{}, false
}

func sameDay(a, b time.Time) bool { return a.Equal(b) }
