// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

const (
	offerLimit = 20 // how many choices a search returns of each kind
	billReach  = 45 // how many days from a payment a due date can be found by a search
)

func (s service) LinkOffer(ctx context.Context, transactionID, search string) ([]LinkGroup, error) {
	return query(ctx, s, func(b *books) ([]LinkGroup, error) {
		t, err := b.one(transactionID)
		if err != nil || t.IsTransfer() || t.IsBalanceCheckpoint() || t.Amount.IsZero() {
			return nil, err
		}
		o := offer{b: b, t: t, text: strings.ToLower(strings.TrimSpace(search)), number: writtenNumber(search)}
		bills, err := o.bills()
		if err != nil {
			return nil, err
		}
		debts, err := o.debts()
		if err != nil {
			return nil, err
		}
		var out []LinkGroup
		for _, group := range []LinkGroup{{LinkBill, bills}, {LinkRefund, o.refunds()}, {LinkDebt, debts}} {
			if len(group.Choices) == 0 {
				continue
			}
			slices.SortStableFunc(group.Choices, func(x, y LinkChoice) int {
				if x.Likely != y.Likely {
					if x.Likely {
						return -1
					}
					return 1
				}
				return 0
			})
			group.Choices = group.Choices[:min(len(group.Choices), offerLimit)]
			out = append(out, group)
		}
		return out, nil
	})
}

// offer looks for what a transaction can belong to.
type offer struct {
	b            *books
	t            domain.Transaction
	text, number string
}

// wants reports whether a choice is to be shown: what is likely when nobody searches, and what the
// search finds otherwise.
func (o offer) wants(likely bool, name string, amount *money.Money) bool {
	if o.text == "" {
		return likely
	}
	if strings.Contains(strings.ToLower(name), o.text) {
		return true
	}
	return amount != nil && o.number != "" && o.number == writtenNumber(money.FormatMinor(amount.Abs().Amount, currency.Decimals(amount.Currency)))
}

// bills returns the due dates around the payment that are not dealt with. Each bill comes once, with
// the nearest one.
func (o offer) bills() ([]LinkChoice, error) {
	if !o.t.Amount.IsNegative() || slices.ContainsFunc(o.b.links, func(l domain.TxnLink) bool { return l.Kind == domain.TxnLinkBillMatch && l.HasTxn(o.t.ID) }) {
		return nil, nil
	}
	items, err := kernel.List(o.b.r, kernel.Recurring)
	if err != nil {
		return nil, err
	}
	settled, err := kernelread.Settled(o.b.r)
	if err != nil {
		return nil, err
	}
	paid := dateutil.CalendarDayUTC(o.t.Date)
	payment := []billmatch.Txn{{ID: o.t.ID, Date: paid, Payee: o.b.payee(o.t), CategoryID: o.t.CategoryID, AmountMinor: o.t.Amount.Amount, Currency: o.t.Amount.Currency}}
	var out []LinkChoice
	for _, item := range items {
		if !item.Amount.IsNegative() {
			continue
		}
		size, err := item.Amount.AbsChecked()
		if err != nil {
			return nil, err
		}
		var best LinkChoice
		item.NextDue = day(item.NextDue, item.NextDue)
		for _, p := range item.Payments(paid.AddDate(0, 0, -billReach), paid.AddDate(0, 0, billReach)) {
			due := p.Day
			if done, err := settled(bills.RecurringBill(item.ID), p.Scheduled); err != nil {
				return nil, err
			} else if done || best.RecordID != "" && daysBetween(due, paid) >= daysBetween(best.Day, paid) {
				continue
			}
			expected := billmatch.Occurrence{RecurringID: item.ID, DueDate: p.Scheduled, Day: due, Payee: o.b.names.Resolve(item.Label),
				CategoryID: item.CategoryID, AmountMinor: size.Amount, Currency: size.Currency}
			best = LinkChoice{RecordID: item.ID, Name: item.Label, Day: due, Amount: &size, Likely: len(billmatch.Candidates(expected, payment, nil)) > 0}
		}
		if best.RecordID != "" && o.wants(best.Likely, best.Name, best.Amount) {
			out = append(out, best)
		}
	}
	slices.SortStableFunc(out, func(x, y LinkChoice) int { return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out, nil
}

// refunds returns purchases for money back, and money back for a purchase.
func (o offer) refunds() []LinkChoice {
	if o.b.isRefund(o.t.ID) {
		return nil
	}
	var out []LinkChoice
	for _, other := range o.b.newest() {
		purchase, refund := other, o.t
		if o.t.Amount.IsNegative() {
			purchase, refund = o.t, other
		}
		if !o.b.canRefund(purchase, refund) {
			continue
		}
		apart := daysBetween(purchase.Date, refund.Date)
		likely := o.b.shop(other) == o.b.shop(o.t) && o.b.shop(o.t) != "" && apart <= txnlinks.RefundWindowDays
		amount := other.Amount
		if name := o.b.payee(other); o.wants(likely, name, &amount) {
			out = append(out, LinkChoice{RecordID: other.ID, Name: name, Day: dateutil.CalendarDayUTC(other.Date), Amount: &amount, Likely: likely})
		}
	}
	return out
}

// canRefund reports whether money can have come back for a purchase: on the same day or later, in the
// same currency, and not more than is left of the purchase.
func (b *books) canRefund(purchase, refund domain.Transaction) bool {
	if !purchase.IsExpense() || !refund.IsIncome() || purchase.IsBalanceCheckpoint() || refund.IsBalanceCheckpoint() ||
		purchase.Amount.Currency != refund.Amount.Currency || b.isRefund(refund.ID) ||
		dateutil.CalendarDayUTC(refund.Date).Before(dateutil.CalendarDayUTC(purchase.Date)) {
		return false
	}
	_, left := txnlinks.RemainingRefundable(purchase, b.all, b.links)
	return refund.Amount.Amount <= left
}

// debts returns the debts a payment may be for. Likely are those that this payee was linked to before
// or that are named like it.
func (o offer) debts() ([]LinkChoice, error) {
	if !o.t.Amount.IsNegative() || o.t.BillAccountID != "" {
		return nil, nil
	}
	rules, err := kernel.List(o.b.r, kernel.DebtPayeeRules)
	if err != nil {
		return nil, err
	}
	shop, before := o.b.shop(o.t), map[string]bool{}
	for _, rule := range rules {
		if shop != "" && strings.EqualFold(o.b.names.Resolve(rule.Payee), shop) {
			before[rule.DebtAccountID] = true
		}
	}
	for _, past := range o.b.all {
		if past.BillAccountID != "" && shop != "" && o.b.shop(past) == shop {
			before[past.BillAccountID] = true
		}
	}
	var out []LinkChoice
	for _, a := range o.b.accounts {
		if !a.IsLiability() || a.Archived || a.ID == o.t.AccountID {
			continue
		}
		likely := before[a.ID] || o.b.mentions(o.t, domain.Transaction{AccountID: a.ID})
		if o.wants(likely, a.Name, nil) {
			out = append(out, LinkChoice{RecordID: a.ID, Name: a.Name, Likely: likely})
		}
	}
	return out, nil
}
