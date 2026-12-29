// SPDX-License-Identifier: MIT

package transactions

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// billPayments returns the IDs of transactions that Bills counts as paying a bill: matches from
// bills.MatchesOf (respecting TakeApart), booked payments, and transfers paying a debt bill.
func (b *books) billPayments(billID string) (map[string]bool, error) {
	if id, ok := bills.RecurringIDFromAccount(billID); ok {
		billID = id
	}
	out := make(map[string]bool)
	prefix := billID + "|"
	for key, txnID := range bills.MatchesOf(b.links).ByDue {
		if strings.HasPrefix(key, prefix) && txnID != "" {
			out[txnID] = true
		}
	}
	marked, err := kernel.SavedBy(b.r, kernel.Values, bills.PaidKey, bills.Paid)
	if err != nil {
		return nil, err
	}
	bookedPrefix := bills.RecurringBill(billID) + "|"
	for key := range marked {
		dayText, ok := strings.CutPrefix(key, bookedPrefix)
		if !ok {
			continue
		}
		due, err := time.Parse(time.DateOnly, dayText)
		if err != nil {
			continue
		}
		bookingID := bills.BookingID(billID, due)
		for _, side := range []string{"transaction", "out", "in"} {
			out[transfer.RowID(bookingID, side)] = true
		}
	}
	item, ok, err := kernel.Get(b.r, kernel.Recurring, billID)
	if err != nil || !ok || !item.Amount.IsNegative() {
		return out, err
	}
	if err := b.addDebtBillTransfers(item, out); err != nil {
		return nil, err
	}
	return out, nil
}

// addDebtBillTransfers adds both legs of every transfer that pays a debt's bill, using
// repay.Household.Given (or txnclassify.TransferPays for a single-bill loan without a due day
// or minimum payment), skipping pairs the person took apart.
func (b *books) addDebtBillTransfers(item domain.Recurring, out map[string]bool) error {
	debt, paysDebt := txnclassify.DebtPaidBy(item, b.accounts)
	if !paysDebt {
		return nil
	}
	refused, err := b.refusedForBill(item.ID)
	if err != nil {
		return err
	}
	addPair := func(leftID, rightID string) {
		if refused[leftID] || refused[rightID] {
			return
		}
		if leftID != "" {
			out[leftID] = true
		}
		if rightID != "" {
			out[rightID] = true
		}
	}
	items, err := kernel.List(b.r, kernel.Recurring)
	if err != nil {
		return err
	}
	if usesDueDates(debt, item.ID, items, b.accounts) {
		debts, err := kernelread.ReadDebts(b.r, b.now)
		if err != nil {
			return err
		}
		given, err := debts.Payable().Given()
		if err != nil {
			return err
		}
		for leftID, g := range given {
			if g.Bills[item.ID] > 0 {
				addPair(leftID, g.Entry)
			}
		}
		return nil
	}
	return b.eachTxn(func(t *domain.Transaction) error {
		if pays, _ := txnclassify.TransferPays(item, *t, b.account); !pays {
			return nil
		}
		other, _, err := b.otherSideID(t.ID)
		if err != nil {
			return err
		}
		addPair(t.ID, other)
		return nil
	})
}

func usesDueDates(debt domain.Account, billID string, items []domain.Recurring, accounts []domain.Account) bool {
	if debt.Type.IsRevolving() || !debt.Archived && debt.DueDayOfMonth > 0 && !debt.MinPayment.IsZero() {
		return true
	}
	others := 0
	for _, r := range items {
		if r.ID == billID || !r.Active() || !r.Amount.IsNegative() || r.Label == "" || r.NextDue.IsZero() {
			continue
		}
		if to, ok := txnclassify.DebtPaidBy(r, accounts); ok && to.ID == debt.ID {
			others++
		}
	}
	return others > 0
}

func (b *books) refusedForBill(billID string) (map[string]bool, error) {
	pairs, _, err := kernel.Saved[[]string](b.r, kernel.Values, billmatch.RefusedKey)
	if err != nil || len(pairs) == 0 {
		return nil, err
	}
	prefix := billID + "|"
	var out map[string]bool
	for _, pair := range pairs {
		rest, ok := strings.CutPrefix(pair, prefix)
		if !ok {
			continue
		}
		if _, txnID, ok := strings.Cut(rest, "|"); ok && txnID != "" {
			if out == nil {
				out = map[string]bool{}
			}
			out[txnID] = true
		}
	}
	return out, nil
}
