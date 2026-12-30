// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Two devices without a connection each entered a part of a loan payment, or one took a part back while the other one
// added the last. After they met, the taxes and insurance were there never, or for a part of a payment.
// formal/loans/TaxesPerDue.tla has the rule.
func TestTaxesOfAPaymentInPartsOnTwoDevices(t *testing.T) {
	month := reviewDay(40)
	day := func(n int) time.Time { return time.Date(month.Year(), month.Month(), n, 0, 0, 0, 0, time.UTC) }
	pay := func(ctx context.Context, d *reviewDevice, id string, n int, amount int64) {
		_, err := d.host.Accounts.Transfer(ctx, accounts.Transfer{
			ID: id, FromAccountID: "chk", ToAccountID: "loan", Amount: money.New(amount, "USD"), Day: day(n),
		})
		d.must("pay "+id, err)
	}
	taxes := func(d *reviewDevice) (out []domain.Transaction) {
		for _, row := range d.data().Transactions {
			if row.ID == "loan-included-loan-"+day(1).Format("2006-01") {
				out = append(out, row)
			}
		}
		return out
	}
	for name, c := range map[string]struct {
		before, a, b func(ctx context.Context, d *reviewDevice)
		want         int // the day of the entry, or zero without one
	}{
		// The interest of the month is booked with the first part, before they part.
		"a part on each": {
			before: func(ctx context.Context, d *reviewDevice) { pay(ctx, d, "h0", 5, 100_00) },
			a:      func(ctx context.Context, d *reviewDevice) { pay(ctx, d, "h1", 10, 150_00) },
			b:      func(ctx context.Context, d *reviewDevice) { pay(ctx, d, "h2", 12, 150_00) }, want: 12,
		},
		"one is taken back and one is added": {
			before: func(ctx context.Context, d *reviewDevice) {
				pay(ctx, d, "h0", 5, 100_00)
				pay(ctx, d, "h1", 10, 100_00)
			},
			a: func(ctx context.Context, d *reviewDevice) {
				form, err := d.host.Transactions.Form(ctx, transfer.RowID("h1", "in"), transactions.Seed{})
				d.must("open the part", err)
				_, err = d.host.Transactions.Remove(ctx, []transactions.Ref{{ID: form.Edit.ID, Stamp: form.Edit.Stamp}})
				d.must("remove the part", err)
			},
			b: func(ctx context.Context, d *reviewDevice) { pay(ctx, d, "h2", 12, 200_00) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
				ds, err := store.Import(seedReviewHouseholdWithLoan(t))
				if err != nil {
					t.Fatal(err)
				}
				part := money.New(50_00, "USD")
				ds.Accounts[len(ds.Accounts)-1].PaymentIncludes = &part
				raw, err := store.Export(ds)
				if err != nil {
					t.Fatal(err)
				}
				devs := reviewCluster(t, ctx, "taxes-in-parts", raw)
				a, b := devs[0], devs[1]
				c.before(ctx, a)
				reviewSettleAll(ctx, a, b)
				c.a(ctx, a)
				c.b(ctx, b)
				a.sync(ctx)
				b.sync(ctx)
				reviewSettleAll(ctx, a, b)
				assertReviewSame(t, a, b)
				for _, d := range []*reviewDevice{a, b} {
					got := taxes(d)
					if c.want == 0 && len(got) != 0 || c.want > 0 && (len(got) != 1 || !got[0].Date.Equal(day(c.want))) {
						t.Errorf("taxes and insurance %v, want them on day %d", got, c.want)
					}
				}
			})
		})
	}
}
