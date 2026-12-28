// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// A payment that was there can become the other side of a transfer with a line. A transfer has no
// category and is no purchase, so it loses those and its links with other payments, a due date or a debt.
// What it lost is kept with the line, and comes back when the import is taken back.

// noteLinks writes down which links the command that added an import took from the payments it joined or took out,
// and which it gave them. It runs last, because other areas decide about their links.
func (in *imported) noteLinks(tx *kernel.Tx) (changed bool, err error) {
	for _, l := range in.lines {
		for _, t := range l.Done.tied() {
			noted, err := t.note(tx)
			if err != nil {
				return false, err
			}
			changed = changed || noted
		}
	}
	return changed, nil
}

// tied returns the ties of the payments that a line joined or took out.
func (done *outcome) tied() []*ties {
	var out []*ties
	if done != nil && done.Joined != nil {
		out = append(out, &done.Joined.ties)
	}
	if done != nil && done.TakenOut != nil {
		for i := range done.TakenOut.Rows {
			out = append(out, &done.TakenOut.Rows[i].ties)
		}
	}
	return out
}

func (was *ties) note(tx *kernel.Tx) (changed bool, err error) {
	links, err := kernel.Deltas(tx, kernel.TxnLinks)
	if err != nil {
		return false, err
	}
	for _, d := range links {
		before, after := d.Before != nil && d.Before.HasTxn(was.ID), d.After != nil && d.After.HasTxn(was.ID)
		switch {
		case before && !after:
			was.Links, changed = append(was.Links, *d.Before), true
		case after && !before:
			was.Gained, changed = append(was.Gained, d.ID), true
		}
	}
	payments, err := kernel.Deltas(tx, kernel.DebtPayments)
	if err != nil {
		return false, err
	}
	for _, d := range payments {
		if d.Before != nil && slices.Contains(d.Before.TransactionIDs, was.ID) && (d.After == nil || !slices.Contains(d.After.TransactionIDs, was.ID)) {
			was.DebtPayments, changed = append(was.DebtPayments, *d.Before), true
		}
	}
	costs, err := kernel.Deltas(tx, kernel.SharedExpenses)
	if err != nil {
		return false, err
	}
	for _, d := range costs {
		if d.Before != nil && d.Before.TransactionID == was.ID && d.After != nil && d.After.TransactionID == "" {
			was.Costs, changed = append(was.Costs, d.ID), true
		}
	}
	return changed, nil
}

// unjoin gives a transaction back what it was before it became one side of a transfer. What a person
// changed about it since stays.
func unjoin(tx *kernel.Tx, was *joined) error {
	if was == nil {
		return nil
	}
	t, ok, err := kernel.Get(tx, kernel.Transactions, was.ID)
	if err != nil || !ok || t.TransferAccountID != was.BecameOtherID || t.TransferGroupID != was.BecameGroupID {
		return err
	}
	t.TransferAccountID, t.TransferGroupID = was.OtherID, was.GroupID
	if !t.IsTransfer() {
		if t.CategoryID == "" && !t.HasSplits() {
			if len(was.Splits) > 0 {
				t.SetSplits(slices.Clone(was.Splits))
				if t, err = txnlinks.WithAmount(t, t.Amount); err != nil { // the amount may have changed since
					return err
				}
			} else {
				t.SetCategory(was.CategoryID)
			}
		}
		if was.MoneyBack && t.Amount.IsPositive() && !t.IsBalanceCheckpoint() {
			t.MoneyBack = true
		}
		if t.BillAccountID == "" {
			t.BillAccountID = was.BillAccountID
		}
		if t.SubscriptionName == "" {
			t.SubscriptionName = was.SubscriptionName
		}
		if len(was.Aside) > 0 && t.MoneyBack {
			if err := kernel.SetValue(tx, kernel.Values, moneyback.Key(t.ID), string(was.Aside)); err != nil {
				return err
			}
		}
	}
	return kernel.Put(tx, kernel.Transactions, t)
}

// relink gives payments that are there again, or are no side of a transfer any more, the links back that they had. What
// something else has taken since stays with that, and the person is told.
func relink(tx *kernel.Tx, parted []ties) error {
	lost := map[string]bool{}
	for _, was := range parted {
		for _, id := range was.Gained {
			link, ok, err := kernel.Get(tx, kernel.TxnLinks, id)
			if err != nil {
				return err
			}
			if ok && len(link.TxnIDs) == 1 && link.HasTxn(was.ID) {
				if _, err := kernel.Delete(tx, kernel.TxnLinks, id); err != nil {
					return err
				}
			}
		}
	}
	for _, was := range parted {
		if _, there, err := kernel.Get(tx, kernel.Transactions, was.ID); err != nil {
			return err
		} else if !there {
			continue // Nobody misses the links of a payment that was deleted since.
		}
		for _, link := range was.Links {
			back, err := putLink(tx, was.ID, link)
			if err != nil {
				return err
			}
			lost[link.ID] = lost[link.ID] || !back
		}
		for _, p := range was.DebtPayments {
			back, err := putDebtPayment(tx, p)
			if err != nil {
				return err
			}
			lost[p.ID] = lost[p.ID] || !back
		}
		for _, id := range was.Costs {
			back, err := putCost(tx, was.ID, id)
			if err != nil {
				return err
			}
			lost[id] = lost[id] || !back
		}
	}
	n := 0
	for _, is := range lost {
		if is {
			n++
		}
	}
	if n > 0 {
		tx.Notify(NoticeUnlinked, n)
	}
	return nil
}

// linkable returns the transactions that can have a link again, of those that had it. Only an event can have a transfer.
func linkable(tx *kernel.Tx, link domain.TxnLink) ([]domain.Transaction, error) {
	var out []domain.Transaction
	for _, id := range link.TxnIDs {
		t, ok, err := kernel.Get(tx, kernel.Transactions, id)
		if err != nil {
			return nil, err
		}
		if ok && (link.Kind == domain.TxnLinkEventTxn || !t.IsTransfer()) && !t.IsBalanceCheckpoint() {
			out = append(out, t)
		}
	}
	return out, nil
}

// putLink stores a link again as it was when a payment left it, as long as it still holds.
func putLink(tx *kernel.Tx, transactionID string, link domain.TxnLink) (bool, error) {
	all, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(all, func(l domain.TxnLink) bool { return l.ID == link.ID && l.HasTxn(transactionID) }) {
		return true, nil // It came back with another payment.
	}
	rows, err := linkable(tx, link)
	if err != nil || !slices.ContainsFunc(rows, func(t domain.Transaction) bool { return t.ID == transactionID }) {
		return false, err
	}
	if link.Kind == domain.TxnLinkOrderGroup {
		return putGroup(tx, transactionID, link, rows, all)
	}
	if slices.ContainsFunc(all, func(l domain.TxnLink) bool { return l.ID == link.ID }) {
		return false, nil // The other payment has been linked with something else.
	}
	switch link.Kind {
	case domain.TxnLinkRefundPair:
		if len(link.TxnIDs) != 2 || len(rows) != 2 || !txnlinks.RefundHolds(rows[0], rows[1]) || slices.ContainsFunc(all, func(l domain.TxnLink) bool {
			return l.Kind == link.Kind && len(l.TxnIDs) == 2 && l.TxnIDs[1] == rows[1].ID
		}) {
			return false, nil
		}
		// Other money back for the same purchase may have come since.
		everything, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return false, err
		}
		_, left := txnlinks.RemainingRefundable(rows[0], everything, all)
		if left <= 0 {
			return false, nil
		}
		if net := txnlinks.RefundNet(link, rows[0], rows[1]); max(net.Amount, -net.Amount) > left {
			link.Amount = money.New(left, rows[0].Amount.Currency)
		}
	case domain.TxnLinkBillMatch:
		items, err := kernelread.Recurring(tx)
		if err != nil || !slices.ContainsFunc(items, func(item domain.Recurring) bool { return item.ID == link.RecurringID }) || slices.ContainsFunc(all, link.Rivals) {
			return false, err
		}
		if _, booked, err := kernel.Value(tx, kernel.Values, bills.BookedKey(link.RecurringID, link.OccurrenceDate)); err != nil || booked {
			return false, err
		}
	}
	return true, kernel.Put(tx, kernel.TxnLinks, link)
}

// putGroup makes a payment part of its order again: of what is left of the order, or of a new one from the
// payments that are still free.
func putGroup(tx *kernel.Tx, transactionID string, link domain.TxnLink, rows []domain.Transaction, all []domain.TxnLink) (bool, error) {
	if _, taken := txnlinks.GroupOf(transactionID, all); taken {
		return false, nil
	}
	at := slices.IndexFunc(all, func(l domain.TxnLink) bool { return l.ID == link.ID })
	if at >= 0 {
		now := all[at]
		place, err := placeIn(tx, now.TxnIDs, link.TxnIDs, transactionID)
		if err != nil {
			return false, err
		}
		now.TxnIDs = slices.Insert(slices.Clone(now.TxnIDs), place, transactionID)
		return true, kernel.Put(tx, kernel.TxnLinks, now)
	}
	link.TxnIDs = nil
	for _, t := range rows {
		if _, taken := txnlinks.GroupOf(t.ID, all); !taken {
			link.TxnIDs = append(link.TxnIDs, t.ID)
		}
	}
	if len(link.TxnIDs) < 2 {
		return false, nil
	}
	return true, kernel.Put(tx, kernel.TxnLinks, link)
}

// placeIn returns where a payment belongs among those of its order: between the ones it stood between, and by
// its day among those that came back in the meantime.
func placeIn(tx *kernel.Tx, now, was []string, transactionID string) (int, error) {
	from, to, own := 0, len(now), slices.Index(was, transactionID)
	for i, id := range now {
		switch at := slices.Index(was, id); {
		case at < 0:
		case at < own:
			from = i + 1
		case to == len(now):
			to = i
		}
	}
	t, err := kernel.Require(tx, kernel.Transactions, transactionID)
	if err != nil {
		return 0, err
	}
	for i := from; i < to; i++ {
		if other, err := kernel.Require(tx, kernel.Transactions, now[i]); err != nil {
			return 0, err
		} else if other.Date.After(t.Date) {
			return i, nil
		}
	}
	return max(from, to), nil
}

// putDebtPayment stores what a payment paid of a debt, as long as its account and payments are there and no
// other division has one of them.
func putDebtPayment(tx *kernel.Tx, p domain.DebtPaymentLink) (bool, error) {
	_, there, err := kernel.Get(tx, kernel.Accounts, p.DebtAccountID)
	if err != nil || !there {
		return false, err
	}
	for _, id := range p.TransactionIDs {
		if _, there, err := kernel.Get(tx, kernel.Transactions, id); err != nil || !there {
			return false, err
		}
	}
	all, err := kernel.List(tx, kernel.DebtPayments)
	if err != nil || slices.ContainsFunc(all, func(other domain.DebtPaymentLink) bool {
		return other.ID != p.ID && slices.ContainsFunc(p.TransactionIDs, func(id string) bool { return slices.Contains(other.TransactionIDs, id) })
	}) {
		return false, err
	}
	return true, kernel.Put(tx, kernel.DebtPayments, p)
}

// putCost says again which payment a shared cost was, as long as it is there and nobody chose another one.
func putCost(tx *kernel.Tx, transactionID, costID string) (bool, error) {
	cost, there, err := kernel.Get(tx, kernel.SharedExpenses, costID)
	if err != nil || !there || cost.TransactionID != "" {
		return false, err
	}
	cost.TransactionID = transactionID
	return true, kernel.Put(tx, kernel.SharedExpenses, cost)
}
