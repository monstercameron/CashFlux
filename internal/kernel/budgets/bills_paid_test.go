// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// billsPaid links the payments in a household to the due dates of its bills. In the app Bills does that as soon as
// a payment is saved, and Budgets asks it what is still open; here nobody does.
func billsPaid(tb testing.TB, f *kerneltest.Fixture) {
	tb.Helper()
	type records struct {
		items []domain.Recurring
		rows  []domain.Transaction
		by    map[string]domain.Account
	}
	got, err := kernel.Query(tb.Context(), f.Kernel, func(r kernel.Reader) (out records, err error) {
		if out.items, err = kernel.List(r, kernel.Recurring); err == nil {
			out.rows, err = kernel.List(r, kernel.Transactions)
		}
		if err != nil {
			return out, err
		}
		out.by = map[string]domain.Account{}
		return out, kernel.Each(r, kernel.Accounts, func(a domain.Account) error {
			out.by[a.ID] = a
			return nil
		})
	})
	if err != nil {
		tb.Fatal(err)
	}
	used, paid := map[string]bool{}, map[string]bool{}
	for _, item := range got.items {
		for _, t := range got.rows {
			pays := txnclassify.HasNameOf(t, item) || t.CategoryID == item.CategoryID && t.Amount == item.Amount
			if t.IsTransfer() {
				pays, _ = txnclassify.TransferPays(item, t, got.by)
			}
			if used[t.ID] || !t.Amount.IsNegative() || !pays {
				continue
			}
			for _, p := range item.Payments(t.Date.AddDate(0, 0, -billmatch.DateWindowDays), t.Date.AddDate(0, 0, billmatch.DateWindowDays)) {
				if key := billmatch.Key(item.ID, p.Scheduled); !paid[key] && !used[t.ID] {
					used[t.ID], paid[key] = true, true
					kerneltest.Seed(tb, f, kernel.TxnLinks, domain.BillLink(item.ID, p.Scheduled, t.ID, kerneltest.Now))
				}
			}
		}
	}
}
