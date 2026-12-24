// SPDX-License-Identifier: MIT

package dues_test

import (
	"math"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSubscriptionsAndTotal(t *testing.T) {
	f := home(t)
	subItem := func(id, label string, amount money.Money, cadence domain.RecurringCadence) domain.Recurring {
		return domain.Recurring{ID: id, Label: label, Amount: amount, Cadence: cadence, NextDue: day(4, 9), AccountID: "chk"}
	}
	paused := subItem("paused", "Music Plus", usd(-999), domain.CadenceMonthly)
	paused.Paused = true
	hulu := subItem("hulu", "Hulu", usd(-1799), domain.CadenceMonthly)
	hulu.CategoryID = "subs"
	kerneltest.Seed(t, f, kernel.Recurring,
		subItem("a", "Cloud Storage", usd(-1000), domain.CadenceYearly),
		subItem("b", "Music Plus", usd(-1000), domain.CadenceYearly),
		subItem("c", "News Pass", usd(-1000), domain.CadenceYearly),
		subItem("rent", "Rent", usd(-185000), domain.CadenceMonthly),
		subItem("pay", "Paycheck", usd(320000), domain.CadenceMonthly),
		subItem("quux", "Quux", usd(-500), domain.CadenceMonthly),
		subItem("jp", "Tokyo Cloud", money.New(-1200, "JPY"), domain.CadenceMonthly),
		paused,
		hulu,
	)
	kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "can-hulu", SubName: "Hulu", CancelledOn: day(2, 1)})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.confirm", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, dues.ConfirmedKey, `["quux"]`)
	}}); err != nil {
		t.Fatal(err)
	}

	cats := map[string]string{"subs": "Subscriptions"}
	list := with(t, f, func(b dues.Book) ([]domain.Recurring, error) { return b.Subscriptions(cats) })
	total := with(t, f, func(b dues.Book) (dues.Regular, error) { return b.SubscriptionTotal(list) })

	var ids []string
	for _, one := range list {
		ids = append(ids, one.ID)
	}
	slices.Sort(ids)
	if want := []string{"a", "b", "c", "jp", "quux"}; !slices.Equal(ids, want) {
		t.Fatalf("subscriptions = %v, want %v", ids, want)
	}
	if total.Year.Amount != usd(9000) || total.Month.Amount != usd(750) || !slices.Equal(total.Month.Missing, []string{"JPY"}) {
		t.Errorf("total = %+v, want $7.50/mo, $90.00/yr missing [JPY]", total)
	}

	// Three yearly fees of $10.00 round once at the end to $2.50 a month, not $2.49 (#573).
	three := with(t, f, func(b dues.Book) (dues.Regular, error) {
		return b.SubscriptionTotal([]domain.Recurring{
			subItem("a", "Cloud Storage", usd(-1000), domain.CadenceYearly),
			subItem("b", "Music Plus", usd(-1000), domain.CadenceYearly),
			subItem("c", "News Pass", usd(-1000), domain.CadenceYearly),
		})
	})
	if three.Month.Amount != usd(250) || three.Year.Amount != usd(3000) {
		t.Errorf("three $10/yr subscriptions = %+v, want $2.50/mo and $30.00/yr", three)
	}

	// Overflow errors are returned rather than ignored.
	with(t, f, func(b dues.Book) (struct{}, error) {
		if _, err := b.SubscriptionTotal([]domain.Recurring{subItem("big", "Cloud", usd(-math.MaxInt64/2), domain.CadenceMonthly)}); err == nil {
			t.Error("expected overflow error from Worth")
		}
		if _, err := b.SubscriptionTotal([]domain.Recurring{
			subItem("big1", "Cloud", usd(-math.MaxInt64/2), domain.CadenceYearly),
			subItem("big2", "Music", usd(-math.MaxInt64/2), domain.CadenceYearly),
			subItem("big3", "News", usd(-math.MaxInt64/2), domain.CadenceYearly),
		}); err == nil {
			t.Error("expected overflow error from Sums")
		}
		return struct{}{}, nil
	})

	// Broken confirmed list is reported rather than ignored.
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.badconfirm", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, dues.ConfirmedKey, "[")
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Recurring, error) {
		b, err := dues.Read(r, f.Now())
		if err != nil {
			return nil, err
		}
		return b.Subscriptions(nil)
	}); err == nil {
		t.Error("expected error on malformed confirmed subscriptions JSON")
	}
}
