// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// canPair reports whether a transaction can become a side of a transfer.
func (b *books) canPair(t domain.Transaction) (bool, error) {
	_, paired, err := b.otherSideID(t.ID)
	if err != nil {
		return false, err
	}
	return !paired && !t.IsBalanceCheckpoint() && !t.OnlyCorrects() && !t.HasSplits() && !t.MoneyBack && !t.Amount.IsZero() && !b.hasRefundLink(t.ID), nil
}

// hasOtherTransferAccount reports whether another active account can take the other side of a transfer.
func (b *books) hasOtherTransferAccount(t domain.Transaction) bool {
	for _, a := range b.account {
		if a.ID != t.AccountID && transfer.CanReceive(a) {
			return true
		}
	}
	return false
}

func (s service) Counterparts(ctx context.Context, transactionID string) (Counterparts, error) {
	return query(ctx, s, func(b *books) (Counterparts, error) {
		t, err := b.one(transactionID)
		if err != nil {
			return Counterparts{}, err
		}
		out := Counterparts{CanEdit: s.canEdit(), ComesIn: b.arrives(t)}
		if out.Row, err = b.rowOf(t); err != nil {
			return out, err
		}
		pairable, err := b.canPair(t)
		if err != nil || !pairable {
			return out, err
		}
		out.Accounts = b.accountChoices(func(a domain.Account) bool { return a.ID != t.AccountID && transfer.CanReceive(a) })
		out.Likely, err = b.likely(t)
		return out, err
	})
}

// likely returns what may be the other side of a transaction, the best first.
func (b *books) likely(t domain.Transaction) ([]Likely, error) {
	type found struct {
		domain.Transaction
		days        int
		named, same bool
	}
	var all []found
	if err := b.eachTxn(func(row *domain.Transaction) error {
		other := *row
		if other.AccountID == t.AccountID || b.arrives(other) == b.arrives(t) {
			return nil
		}
		if other.OnlyCorrects() || other.IsBalanceCheckpoint() || other.HasSplits() || other.MoneyBack || b.hasRefundLink(other.ID) {
			return nil
		}
		pairable, err := b.canPair(other)
		if err != nil {
			return err
		}
		if !pairable {
			return nil
		}
		if other.IsTransfer() && other.TransferAccountID != t.AccountID {
			return nil // it is the side of a transfer to somewhere else
		}
		apart := daysBetween(t.Date, other.Date)
		same, near, err := transferpair.Near(t.Amount, other.Amount, b.rates)
		if err != nil {
			return err
		}
		if apart > int(transferpair.Window/(24*time.Hour)) || !near {
			return nil
		}
		all = append(all, found{other, apart, b.mentions(t, other) || b.mentions(other, t) || t.TransferAccountID == other.AccountID, same})
		return nil
	}); err != nil {
		return nil, err
	}
	slices.SortStableFunc(all, func(x, y found) int {
		if x.named != y.named {
			if x.named {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(x.days, y.days), newestFirst(x.Transaction, y.Transaction))
	})
	var out []Likely
	for _, f := range all {
		row, err := b.rowOf(f.Transaction)
		if err != nil {
			return nil, err
		}
		out = append(out, Likely{Row: row, Days: f.days, SameAmount: f.same})
	}
	return out, nil
}

// mentions reports whether what the bank wrote about one transaction has the name of the account of the
// other in it.
func (b *books) mentions(t, other domain.Transaction) bool {
	name := strings.ToLower(strings.TrimSpace(b.account[other.AccountID].Name))
	return name != "" && strings.Contains(strings.ToLower(t.Payee+" "+t.Desc), name)
}

func daysBetween(x, y time.Time) int {
	apart := int(dateutil.CalendarDayUTC(x).Sub(dateutil.CalendarDayUTC(y)) / (24 * time.Hour))
	return max(apart, -apart)
}

func (s service) MakeTransfer(ctx context.Context, pairing Pairing) (kernel.Receipt, error) {
	return s.change(ctx, "makeTransfer", func(tx *kernel.Tx, b *books) error {
		t, err := kernel.RequireStamp(tx, kernel.Transactions, pairing.Transaction.ID, pairing.Transaction.Stamp)
		if err != nil {
			return err
		}
		pairable, err := b.canPair(t)
		if err != nil {
			return err
		}
		if !pairable {
			return problem("transaction", ProblemPairTaken)
		}
		var other domain.Transaction
		if pairing.Other != nil {
			other, err = b.found(tx, t, *pairing.Other)
		} else {
			other, err = b.created(t, pairing)
		}
		if err != nil {
			return err
		}
		group := "transfer-group-" + t.ID + "-" + other.ID
		asides, err := readAsides(tx)
		if err != nil {
			return err
		}
		for _, side := range []struct{ t, other domain.Transaction }{{t, other}, {other, t}} {
			row := lookedAt(side.t)
			row.JoinTransfer(side.other.AccountID, group)
			if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
				return err
			}
			asides.Reopen(row.ID)
		}
		return saveAsides(tx, asides)
	})
}

func (s service) MakeTransfers(ctx context.Context, pairings []Pairing) (kernel.Receipt, error) {
	return s.change(ctx, "makeTransfers", func(tx *kernel.Tx, b *books) error {
		if len(pairings) == 0 {
			return problem("transactions", ProblemNothingChosen)
		}
		asides, err := readAsides(tx)
		if err != nil {
			return err
		}
		used := map[string]bool{}
		for _, pairing := range pairings {
			if err := b.joinOneTransfer(tx, asides, pairing, used); err != nil {
				return err
			}
		}
		return saveAsides(tx, asides)
	})
}

func (b *books) joinOneTransfer(tx *kernel.Tx, asides reviewqueue.Resolutions, pairing Pairing, used map[string]bool) error {
	if used[pairing.Transaction.ID] {
		return problem("transaction", ProblemPairTaken)
	}
	t, err := kernel.RequireStamp(tx, kernel.Transactions, pairing.Transaction.ID, pairing.Transaction.Stamp)
	if err != nil {
		return err
	}
	pairable, err := b.canPair(t)
	if err != nil {
		return err
	}
	if !pairable {
		return problem("transaction", ProblemPairTaken)
	}
	other, err := b.resolveBatchOther(tx, t, pairing, used)
	if err != nil {
		return err
	}
	used[t.ID], used[other.ID] = true, true
	group := "transfer-group-" + t.ID + "-" + other.ID
	for _, side := range []struct{ t, other domain.Transaction }{{t, other}, {other, t}} {
		row := lookedAt(side.t)
		row.JoinTransfer(side.other.AccountID, group)
		if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
			return err
		}
		asides.Reopen(row.ID)
	}
	return nil
}

func (b *books) resolveBatchOther(tx *kernel.Tx, t domain.Transaction, pairing Pairing, used map[string]bool) (domain.Transaction, error) {
	if pairing.Other != nil {
		if used[pairing.Other.ID] {
			return domain.Transaction{}, problem("other", ProblemPairTaken)
		}
		return b.found(tx, t, *pairing.Other)
	}
	match, ambiguous, err := b.uniqueMatchOn(t, pairing.AccountID, used)
	if err != nil {
		return domain.Transaction{}, err
	}
	if ambiguous {
		return domain.Transaction{}, problem("other", ProblemPairAmbiguous)
	}
	if match != nil {
		return *match, nil
	}
	other, err := b.created(t, pairing)
	if err != nil {
		return domain.Transaction{}, err
	}
	if used[other.ID] {
		return domain.Transaction{}, kernel.ErrExists
	}
	return other, nil
}

// uniqueMatchOn returns the sole exact same-currency opposite-sign unpaired candidate on accountID
// within the transfer window when there is exactly one, or reports ambiguous when several match.
// Statement adjustments, splits, money-back entries, and refund-linked rows are skipped so bulk
// pairing never consumes them.
func (b *books) uniqueMatchOn(t domain.Transaction, accountID string, used map[string]bool) (*domain.Transaction, bool, error) {
	if accountID == "" || accountID == t.AccountID {
		return nil, false, nil
	}
	var found domain.Transaction
	count := 0
	err := b.eachTxn(func(row *domain.Transaction) error {
		other := *row
		if other.AccountID != accountID || other.ID == t.ID || used[other.ID] || b.arrives(other) == b.arrives(t) {
			return nil
		}
		if other.Amount.Currency != t.Amount.Currency || other.OnlyCorrects() || other.HasSplits() || other.MoneyBack || b.hasRefundLink(other.ID) {
			return nil
		}
		pairable, err := b.canPair(other)
		if err != nil || !pairable {
			return err
		}
		if other.IsTransfer() && other.TransferAccountID != t.AccountID {
			return nil
		}
		if daysBetween(t.Date, other.Date) > int(transferpair.Window/(24*time.Hour)) {
			return nil
		}
		same, _, err := transferpair.Near(t.Amount, other.Amount, b.rates)
		if err != nil || !same {
			return err
		}
		found = other
		count++
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if count > 1 {
		return nil, true, nil
	}
	if count == 0 {
		return nil, false, nil
	}
	return &found, false, nil
}

// found is the other side of a transfer that is booked already.
func (b *books) found(tx *kernel.Tx, t domain.Transaction, ref Ref) (domain.Transaction, error) {
	other, err := kernel.RequireStamp(tx, kernel.Transactions, ref.ID, ref.Stamp)
	if err != nil {
		return other, err
	}
	pairable, err := b.canPair(other)
	if err != nil {
		return other, err
	}
	switch {
	case other.AccountID == t.AccountID:
		return other, problem("other", ProblemPairSame)
	case !pairable:
		return other, problem("other", ProblemPairTaken)
	case b.arrives(other) == b.arrives(t):
		return other, problem("other", ProblemPairWay)
	case other.Amount.Currency != t.Amount.Currency:
		return other, nil
	}
	same, _, err := transferpair.Near(t.Amount, other.Amount, b.rates)
	if err == nil && !same {
		err = problem("other", ProblemPairAmount)
	}
	return other, err
}

// created is the other side of a transfer that nobody booked.
func (b *books) created(t domain.Transaction, pairing Pairing) (domain.Transaction, error) {
	account, ok := b.account[pairing.AccountID]
	switch {
	case !ok || !transfer.CanReceive(account):
		return domain.Transaction{}, problem("account", ProblemAccount)
	case account.ID == t.AccountID:
		return domain.Transaction{}, problem("account", ProblemPairSame)
	}
	size, err := t.Amount.AbsChecked()
	if err != nil {
		return domain.Transaction{}, err
	}
	if account.Currency != t.Amount.Currency {
		if pairing.Received == nil || !pairing.Received.IsPositive() || pairing.Received.Currency != account.Currency {
			return domain.Transaction{}, problem("received", ProblemReceived)
		}
		if pairing.Received.ExceedsMax() {
			return domain.Transaction{}, problem("received", ProblemTooLarge)
		}
		size = *pairing.Received
	}
	booked := transfer.Arriving(account, size.Amount)
	if b.arrives(t) {
		booked = transfer.Leaving(account, size.Amount)
	}
	out := domain.Transaction{ID: pairing.NewID, AccountID: account.ID, Date: t.Date, Payee: b.account[t.AccountID].Name,
		Desc: cmp.Or(t.Desc, transfer.DefaultDescription), Amount: money.New(booked, account.Currency), Note: t.Note,
		Source: domain.TxnSourceManual, ExcludeFromReports: t.ExcludeFromReports}
	out.SetOwners(t.Owners())
	if _, taken, err := b.txnByID(out.ID); err != nil {
		return domain.Transaction{}, err
	} else if taken || out.ID == "" {
		return domain.Transaction{}, kernel.ErrExists
	}
	return out, nil
}

func (s service) EndTransfer(ctx context.Context, transaction Ref) (kernel.Receipt, error) {
	return s.change(ctx, "endTransfer", func(tx *kernel.Tx, b *books) error {
		rows, err := choose(tx, []Ref{transaction})
		if err != nil {
			return err
		}
		all, err := b.withSides(rows)
		if err != nil {
			return err
		}
		for _, t := range all {
			if !t.IsTransfer() {
				continue // it is a payment already, and keeps its category
			}
			// Looked at, because somebody just said that these two do not belong together.
			t.TransferAccountID, t.TransferGroupID, t.CategoryID, t.Reviewed = "", "", "", true
			if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
				return err
			}
		}
		return nil
	})
}
