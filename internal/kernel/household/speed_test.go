// SPDX-License-Identifier: MIT

package household_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// full is a household that has used the app for five years: each person has two accounts, and some of
// the spending belongs to somebody else than the account does.
func full(tb testing.TB, people, transactions, costs int) (household.API, *kerneltest.Fixture) {
	tb.Helper()
	f := kerneltest.New(tb, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(tb, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	who := func(i int) string { return fmt.Sprint("p", i%people) }
	for i := range people {
		role := domain.RoleAdmin
		if i == 0 {
			role = domain.RoleOwner
		}
		kerneltest.Seed(tb, f, kernel.Members, domain.Member{ID: who(i), Name: fmt.Sprint("Person ", i), Order: i, IsDefault: i == 0, Role: role})
		for _, kind := range []string{"a", "b"} {
			kerneltest.Seed(tb, f, kernel.Accounts, domain.Account{ID: kind + who(i), Name: kind + who(i), OwnerID: who(i), Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
		}
	}
	rows := make([]domain.Transaction, transactions)
	for i := range rows {
		amount := usd(-int64(100 + i%9000))
		if i%20 == 0 {
			amount = usd(250_000)
		}
		rows[i] = domain.Transaction{ID: fmt.Sprintf("t%05d", i), AccountID: "a" + who(i), MemberID: who(i / 3), Desc: "Shop", Payee: "Shop", Amount: amount,
			Date: f.Today().AddDate(0, 0, -i%1800), Source: domain.TxnSourceManual}
	}
	kerneltest.Seed(tb, f, kernel.Transactions, rows...)
	shared := make([]domain.SharedExpense, costs)
	for i := range shared {
		shared[i] = domain.SharedExpense{ID: fmt.Sprintf("c%04d", i), Desc: "Dinner", PayerID: who(i), Date: f.Today().AddDate(0, 0, -i*3),
			Shares: []domain.SharedExpenseShare{{MemberID: who(i), Amount: usd(1500)}, {MemberID: who(i + 1), Amount: usd(1499)}}}
	}
	kerneltest.Seed(tb, f, kernel.SharedExpenses, shared...)
	return household.New(f.Kernel, &household.Memory{}, func(context.Context, string) {}), f
}

// BenchmarkHousehold measures the page, one person, and the amounts under the form of a cost, which are
// worked out again with every key, for 6 people with 10,000 transactions and 300 costs.
func BenchmarkHousehold(b *testing.B) {
	api, _ := full(b, 6, 10_000, 300)
	for name, run := range map[string]func() error{
		"page":   func() error { _, err := api.Page(b.Context(), household.View{}); return err },
		"person": func() error { _, err := api.Open(b.Context(), "p1"); return err },
		"parts": func() error {
			_, err := api.Parts(b.Context(), cost("new", usd(12_345), "p0", "p0", "p1", "p2"))
			return err
		},
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestEachTransactionIsReadOnce holds that the page and a person go through the transactions one time,
// however many people there are. Reading one takes two allocations.
func TestEachTransactionIsReadOnce(t *testing.T) {
	const few, many, most = 1_000, 3_000, 3.0
	for _, people := range []int{2, 12} {
		allocations := func(transactions int, run func(household.API) error) float64 {
			api, _ := full(t, people, transactions, 10)
			var err error
			count := testing.AllocsPerRun(3, func() { err = errors.Join(err, run(api)) })
			if err != nil {
				t.Fatal(err)
			}
			return count
		}
		for name, run := range map[string]func(household.API) error{
			"the page": func(api household.API) error { _, err := api.Page(t.Context(), household.View{}); return err },
			"a person": func(api household.API) error { _, err := api.Open(t.Context(), "p1"); return err },
		} {
			if each := (allocations(many, run) - allocations(few, run)) / (many - few); each > most {
				t.Errorf("%s with %d people: %.1f allocations for each transaction, at most %.0f", name, people, each, most)
			}
		}
	}
}

func TestHouseholdPageWarmMatchesColdAndInvalidates(t *testing.T) {
	api, f := full(t, 3, 200, 15)
	first, err := api.Page(t.Context(), household.View{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := api.Page(t.Context(), household.View{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("warm Page differs from cold Page")
	}
	// Adding a transaction must invalidate cached worths.
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
		ID: "extra", AccountID: "ap0", MemberID: "p0", Desc: "Bonus", Payee: "Job",
		Amount: usd(100_000), Date: f.Today(), Source: domain.TxnSourceManual,
	})
	after, err := api.Page(t.Context(), household.View{})
	if err != nil {
		t.Fatal(err)
	}
	if after.Worth.Amount.Amount != first.Worth.Amount.Amount+100_000 {
		t.Fatalf("after adding +100000: worth=%v, want %v", after.Worth.Amount, first.Worth.Amount.Amount+100_000)
	}
}
