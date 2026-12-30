// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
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

// A payment came in under Extra, a category for income. One device marks it as money back, so the category is put aside,
// while another one makes Extra a category for spending. After the sync the payment is under Extra on both, at once and
// not only when the app is opened again.
func TestSyncGivesMoneyBackItsCategory(t *testing.T) {
	homeStory(t, "moneyback", 2, func(r *homeRun) {
		r.must(0, "add a category", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Categories.Add(ctx, categories.Draft{ID: "extra", Name: "Extra", Kind: categories.Income})
		})
		r.must(0, "a payment comes in", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Transactions.Add(ctx, transactions.Draft{ID: "pay", Amount: homeAmount(100_00, "USD"), ComesIn: true, Payee: "Shop", CategoryID: "extra", AccountID: "chk", Day: reviewDay(0)})
		})
		r.meet()
		r.mark()
		r.must(1, "mark it as money back", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			refs, err := h.Transactions.Refs(ctx, []string{"pay"})
			if err != nil {
				return kernel.Receipt{}, err
			}
			return h.Transactions.SetMoneyBack(ctx, refs[0], true)
		})
		r.must(0, "make the category one for spending", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			form, err := h.Categories.Form(ctx, "extra", "")
			if err != nil {
				return kernel.Receipt{}, err
			}
			form.Draft.Kind = categories.Spending
			return h.Categories.Edit(ctx, form.Draft)
		})
		r.meet()
		for i, dev := range r.devs {
			paid, err := kernel.Query(r.ctx, dev.host.Kernel, func(q kernel.Reader) (domain.Transaction, error) {
				return kernel.Require(q, kernel.Transactions, "pay")
			})
			if err != nil || !paid.MoneyBack || paid.CategoryID != "extra" {
				t.Errorf("device %d: money back %v under %q, %v", i, paid.MoneyBack, paid.CategoryID, err)
			}
		}
	})
}
