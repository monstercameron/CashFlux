// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestNewestSortsPlacesOnly checks the order that forms read the ledger in against a sort of the records,
// and that opening the form to add a payment copies the ledger once. It used to copy it twice and then
// moved every record many times, which was three quarters of the wait after the tap.
func TestNewestSortsPlacesOnly(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	today := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	random := rand.New(rand.NewPCG(3, 5))
	zones := []*time.Location{time.UTC, time.FixedZone("", -6*3600), time.FixedZone("", 8*3600)}
	rows := make([]domain.Transaction, 3000)
	for i, id := range random.Perm(len(rows)) {
		on := today.AddDate(0, 0, 5-random.IntN(900))
		rows[i] = domain.Transaction{ID: fmt.Sprintf("t%04d", id), AccountID: "chk", Payee: fmt.Sprintf("%c%c Bakery", 'A'+random.IntN(9), 'a'+random.IntN(9)),
			Date: time.Date(on.Year(), on.Month(), on.Day(), random.IntN(24), 0, 0, 0, zones[random.IntN(3)]), Amount: money.New(-500, "USD")}
	}
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
	want, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		b, err := readBooks(r, f.Clock.Now())
		if err != nil {
			return nil, err
		}
		all, err := kernel.List(r, kernel.Transactions)
		if err != nil {
			return nil, err
		}
		slices.SortStableFunc(all, newestFirst)
		if got := slices.Collect(b.newest()); !reflect.DeepEqual(got, all) {
			t.Error("the newest are not first, or not in the order of their ids on one day")
		}
		return all, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	api := New(f.Kernel)
	taken := func(do func() error) uint64 {
		t.Helper()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if err := do(); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	copied := taken(func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
		return err
	})
	var form Form
	opened := taken(func() (err error) { form, err = api.Form(t.Context(), "", Seed{}); return err })
	if len(form.Payees) != payeeLimit || form.Payees[0].Name != want[0].Payee {
		t.Errorf("%d payees, the first is %v, want %d from %s", len(form.Payees), form.Payees[:min(1, len(form.Payees))], payeeLimit, want[0].Payee)
	}
	if times := float64(opened) / float64(copied); times > 1.5 {
		t.Errorf("opening the form took as much memory as %.1f copies of the ledger, want one", times)
	}
}
