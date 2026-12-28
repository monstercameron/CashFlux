// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

func (s service) Link(ctx context.Context, link Link) (kernel.Receipt, error) {
	return s.change(ctx, "link", func(tx *kernel.Tx, b *books) error {
		t, err := kernel.RequireStamp(tx, kernel.Transactions, link.Transaction.ID, link.Transaction.Stamp)
		if err != nil {
			return err
		}
		switch link.Kind {
		case LinkBill:
			return b.linkBill(tx, t, link.RecordID, dateutil.CalendarDayUTC(link.Due))
		case LinkRefund:
			return b.linkRefund(tx, t, link.RecordID)
		case LinkDebt:
			return b.linkDebt(tx, t, link.RecordID)
		default:
			return fmt.Errorf("%w (link %q)", kernel.ErrNotFound, link.Kind)
		}
	})
}

func (b *books) linkBill(tx *kernel.Tx, t domain.Transaction, itemID string, due time.Time) error {
	item, err := kernel.Require(tx, kernel.Recurring, itemID)
	if err != nil {
		return err
	}
	item.NextDue, due = day(item.NextDue, item.NextDue), item.ScheduledOn(due)
	if len(item.DueDates(due, due)) == 0 {
		return fmt.Errorf("%w (due date of %q)", kernel.ErrNotFound, itemID)
	}
	if !t.IsExpense() || t.IsBalanceCheckpoint() {
		return problem("transaction", ProblemLinkWay)
	}
	next := domain.BillLink(itemID, due, t.ID, tx.Now())
	for _, link := range b.links {
		if !next.Rivals(link) {
			continue
		}
		if other, on, _ := link.OccurrenceRef(); link.HasTxn(t.ID) && domain.OccurrenceKey(other, on) == domain.OccurrenceKey(itemID, due) {
			return nil
		}
		return problem("bill", ProblemLinkTaken)
	}
	if _, booked, err := kernel.Value(tx, kernel.Values, bills.BookedKey(itemID, due)); err != nil {
		return err
	} else if booked {
		return problem("bill", ProblemLinkTaken)
	}
	return kernel.Put(tx, kernel.TxnLinks, next)
}

// RuleGroup says that a payment, whose name and day it has, would be part of two purchases.
const RuleGroup = "transactions.rule.group"

// shared returns a payment that two purchases have in common, or "".
func shared(a, b domain.TxnLink) string {
	if a.Kind != domain.TxnLinkOrderGroup {
		return ""
	}
	i := slices.IndexFunc(a.TxnIDs, func(id string) bool {
		_, grouped := txnlinks.GroupOf(id, []domain.TxnLink{b})
		return grouped
	})
	if i < 0 {
		return ""
	}
	return a.TxnIDs[i]
}

var twoGroups = kernel.Twins(kernel.TxnLinks, func(a, b domain.TxnLink) bool { return shared(a, b) != "" }, func(a, b domain.TxnLink) kernel.Problem {
	return kernel.Problem{Field: "transactions", Code: RuleGroup, Args: []any{shared(a, b)}}
})

// oneGroup finds two purchases that share a payment, and names it. Money back needs no such rule: the id
// of its link is made of the payment, so there is never a second one.
func oneGroup(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	found, err := twoGroups(r, touched)
	for i := range found {
		payment, _, failed := kernel.Get(r, kernel.Transactions, found[i].Problem.Args[0].(string))
		if failed != nil {
			return nil, failed
		}
		found[i].Problem.Args = called(payment)
	}
	return found, err
}

func (b *books) linkRefund(tx *kernel.Tx, t domain.Transaction, otherID string) error {
	other, err := kernel.Require(tx, kernel.Transactions, otherID)
	if err != nil {
		return err
	}
	purchase, refund := other, t
	if t.Amount.IsNegative() {
		purchase, refund = t, other
	}
	switch {
	case !purchase.IsExpense() || !refund.IsIncome() || purchase.IsBalanceCheckpoint() || refund.IsBalanceCheckpoint():
		return problem("transaction", ProblemLinkWay)
	case purchase.Amount.Currency != refund.Amount.Currency:
		return problem("transaction", ProblemLinkCurrency)
	}
	for _, link := range b.links {
		if link.Kind == domain.TxnLinkRefundPair && len(link.TxnIDs) == 2 && link.TxnIDs[1] == refund.ID {
			if link.TxnIDs[0] == purchase.ID {
				return nil
			}
			return problem("refund", ProblemLinkTaken)
		}
	}
	link := domain.RefundLink(purchase.ID, refund.ID, tx.Now())
	all, err := b.txns()
	if err != nil {
		return err
	}
	_, left := txnlinks.RemainingRefundable(purchase, all, b.links)
	switch {
	case left == 0:
		return problem("refund", ProblemLinkTaken)
	case refund.Amount.Amount > left:
		link.Amount = money.New(left, purchase.Amount.Currency) // the rest is income
	}
	return kernel.Put(tx, kernel.TxnLinks, link)
}

func (b *books) linkDebt(tx *kernel.Tx, t domain.Transaction, accountID string) error {
	debt, err := kernel.Require(tx, kernel.Accounts, accountID)
	if err != nil {
		return err
	}
	if !t.IsExpense() || t.IsBalanceCheckpoint() || !debt.IsLiability() || debt.ID == t.AccountID {
		return problem("transaction", ProblemLinkWay)
	}
	t.BillAccountID = debt.ID
	return kernel.Put(tx, kernel.Transactions, t)
}

func (s service) Unlink(ctx context.Context, link Link) (kernel.Receipt, error) {
	return s.change(ctx, "unlink", func(tx *kernel.Tx, b *books) error {
		t, err := kernel.RequireStamp(tx, kernel.Transactions, link.Transaction.ID, link.Transaction.Stamp)
		if err != nil {
			return err
		}
		if link.Kind == LinkDebt {
			return unlinkDebt(tx, t, link.RecordID)
		}
		for _, known := range b.links {
			if !known.HasTxn(t.ID) || !link.is(known, t.ID) {
				continue
			}
			if link.Kind == LinkBill {
				if err := refuse(tx, known, t.ID); err != nil {
					return err
				}
			}
			if err := leave(tx, known, func(id string) bool { return id == t.ID }); err != nil {
				return err
			}
			if link.Kind == LinkEvent {
				if err := leaveOut(tx, known.EventID, t.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// is reports whether a stored link is the one that is meant.
func (l Link) is(known domain.TxnLink, transactionID string) bool {
	switch l.Kind {
	case LinkBill:
		itemID, due, ok := known.OccurrenceRef()
		return ok && itemID == l.RecordID && (l.Due.IsZero() || billmatch.Key(itemID, due) == billmatch.Key(itemID, l.Due))
	case LinkRefund:
		return known.Kind == domain.TxnLinkRefundPair && l.RecordID != transactionID && known.HasTxn(l.RecordID)
	case LinkOrder:
		return known.Kind == domain.TxnLinkOrderGroup && known.ID == l.RecordID
	case LinkEvent:
		return known.Kind == domain.TxnLinkEventTxn && known.EventID == l.RecordID
	default:
		return false
	}
}

// refuse remembers that a payment is not the one of a due date, so that it is not matched again.
func refuse(tx *kernel.Tx, link domain.TxnLink, transactionID string) error {
	saved, _, err := kernel.Value(tx, kernel.Values, billmatch.RefusedKey)
	if err != nil {
		return err
	}
	next, err := billmatch.Refuse(saved, link.RecurringID, link.OccurrenceDate, transactionID)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, billmatch.RefusedKey, next)
}

func unlinkDebt(tx *kernel.Tx, t domain.Transaction, debtID string) error {
	if t.BillAccountID == debtID {
		t.BillAccountID = ""
		if err := kernel.Put(tx, kernel.Transactions, t); err != nil {
			return err
		}
	}
	payments, err := kernel.List(tx, kernel.DebtPayments)
	if err != nil {
		return err
	}
	for _, p := range payments {
		if p.DebtAccountID == debtID && slices.Contains(p.TransactionIDs, t.ID) {
			if _, err := kernel.Delete(tx, kernel.DebtPayments, p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s service) Group(ctx context.Context, groupID string, transactions []Ref) (kernel.Receipt, error) {
	return s.change(ctx, "group", func(tx *kernel.Tx, b *books) error {
		rows, err := choose(tx, transactions)
		if err != nil {
			return err
		}
		if len(rows) < 2 {
			return problem("transactions", ProblemGroupFew)
		}
		slices.SortStableFunc(rows, func(x, y domain.Transaction) int { return newestFirst(y, x) })
		group := domain.TxnLink{ID: groupID, Kind: domain.TxnLinkOrderGroup, CreatedAt: tx.Now()}
		for _, t := range rows {
			if t.IsTransfer() || t.IsBalanceCheckpoint() {
				return problem("transactions", ProblemGroupTransfer)
			}
			if other, ok := txnlinks.GroupOf(t.ID, b.links); ok && other.ID != groupID {
				return problem("transactions", ProblemGrouped)
			}
			group.TxnIDs = append(group.TxnIDs, t.ID)
		}
		return kernel.Create(tx, kernel.TxnLinks, group, func(l *domain.TxnLink) { l.CreatedAt = time.Time{} })
	})
}
