// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
)

// One device files money back under a category while the other one, not yet in step, makes that category one
// for income. After the sync both have the same households, the payment has no category, and it gets the
// category again when that is for spending again.
func TestSyncPutsNoMoneyBackUnderIncome(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		devs := reviewCluster(t, ctx, "start", seedReviewHouseholdWithSpare(t))
		a, b := devs[0], devs[1]
		_, err := a.host.Categories.Add(ctx, categories.Draft{ID: "extra", Name: "Extra", Kind: categories.Spending})
		a.must("add a category", err)
		a.sync(ctx)
		b.sync(ctx)
		reviewSettleAll(ctx, a, b)

		_, err = a.host.Kernel.Do(ctx, kernel.Command{Name: "transactions.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			accounts, err := kernel.List(tx, kernel.Accounts)
			if err != nil {
				return err
			}
			return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "back", AccountID: accounts[0].ID, Date: reviewDay(0),
				Payee: "Store", Desc: "Store", Amount: money.New(35_00, accounts[0].Currency), CategoryID: "extra", MoneyBack: true})
		}})
		a.must("add money back", err)
		turn := func(dev *reviewDevice, kind categories.Kind) {
			form, err := dev.host.Categories.Form(ctx, "extra", "")
			dev.must("open the category", err)
			form.Draft.Kind = kind
			_, err = dev.host.Categories.Edit(ctx, form.Draft)
			dev.must("change what the category is for", err)
		}
		turn(b, categories.Income)
		a.sync(ctx)
		b.sync(ctx)
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)
		check := func(want string) {
			t.Helper()
			for name, dev := range map[string]*reviewDevice{"a": a, "b": b} {
				type found struct {
					payment domain.Transaction
					aside   string
				}
				got, err := kernel.Query(ctx, dev.host.Kernel, func(r kernel.Reader) (out found, err error) {
					if out.payment, err = kernel.Require(r, kernel.Transactions, "back"); err != nil {
						return out, err
					}
					out.aside, _, err = kernel.Value(r, kernel.Values, moneyback.Key("back"))
					return out, err
				})
				dev.must("read the payment", err)
				if got.payment.CategoryID != want || (got.aside == "") != (want != "") {
					t.Errorf("device %s: it is under %q with %q remembered, want %q", name, got.payment.CategoryID, got.aside, want)
				}
			}
		}
		check("")
		turn(a, categories.Spending)
		a.sync(ctx)
		b.sync(ctx)
		reviewSettleAll(ctx, a, b)
		assertReviewSame(t, a, b)
		check("extra")
	})
}
