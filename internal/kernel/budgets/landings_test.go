// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestLandingsAndNextOpenDue(t *testing.T) {
	setup := func(t *testing.T, bill domain.Recurring, paidAmt int64, payDay time.Time) (*kerneltest.Fixture, budgets.API) {
		t.Helper()
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed})
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared})
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(70000)})
		kerneltest.Seed(t, f, kernel.Recurring, bill)
		if paidAmt > 0 {
			tx := domain.Transaction{
				ID: "pay-ins", Date: payDay, Payee: bill.Label, CategoryID: "home", AccountID: "checking", Amount: usd(-paidAmt),
			}
			kerneltest.Seed(t, f, kernel.Transactions, tx)
			kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink(bill.ID, bill.NextDue, tx.ID, payDay))
		}
		return f, budgets.New(f.Kernel)
	}

	t.Run("bill paid today for less explains freed amount and advances due date", func(t *testing.T) {
		due := date(time.March, 18) // kerneltest.Now
		bill := domain.Recurring{
			ID: "ins", Label: "Insurance", CategoryID: "home", AccountID: "checking",
			Amount: usd(-60000), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
			NextDue: due,
		}
		f, api := setup(t, bill, 30000, due)
		// Advance NextDue as Pay does when March 18 is settled.
		do(t, f, func(tx *kernel.Tx) error {
			b, err := kernel.Require(tx, kernel.Recurring, "ins")
			if err != nil {
				return err
			}
			b.NextDue = due.AddDate(1, 0, 0)
			return kernel.Put(tx, kernel.Recurring, b)
		})
		p := page(t, api, budgets.View{})
		home := line(t, p, "home")
		if home.Spent != usd(-30000) {
			t.Fatalf("Spent = %v, want -$300.00", home.Spent)
		}
		if len(home.Landings) != 1 {
			t.Fatalf("Landings = %+v, want 1 item", home.Landings)
		}
		got := home.Landings[0]
		if got.Freed || !got.HasPaid || got.SetAside != usd(60000) || got.Paid != usd(30000) || got.Name != "Insurance" {
			t.Errorf("Landing = %+v, want Insurance set aside $600 paid $300", got)
		}
		for _, b := range home.Bills {
			if b.RecurringID == "ins" && b.Due.Equal(due) {
				t.Errorf("paid set-aside bill still has Due = %s (today), want next year", b.Due.Format(time.DateOnly))
			}
		}
		why, err := api.Why(t.Context(), "home", due)
		if err != nil {
			t.Fatal(err)
		}
		if len(why.Line.Landings) != 1 || why.Line.Landings[0] != got {
			t.Errorf("Why.Line.Landings = %+v, want %+v", why.Line.Landings, home.Landings)
		}
	})

	t.Run("bill paid for exact amount records exact paid", func(t *testing.T) {
		due := date(time.March, 18)
		bill := domain.Recurring{
			ID: "ins", Label: "Insurance", CategoryID: "home", AccountID: "checking",
			Amount: usd(-60000), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
			NextDue: due,
		}
		_, api := setup(t, bill, 60000, due)
		p := page(t, api, budgets.View{})
		home := line(t, p, "home")
		if len(home.Landings) != 1 || !home.Landings[0].HasPaid || home.Landings[0].SetAside != usd(60000) || home.Landings[0].Paid != usd(60000) {
			t.Fatalf("Landings = %+v, want $600 set aside and $600 paid", home.Landings)
		}
	})

	t.Run("bill paid for more records extra spent", func(t *testing.T) {
		due := date(time.March, 18)
		bill := domain.Recurring{
			ID: "ins", Label: "Insurance", CategoryID: "home", AccountID: "checking",
			Amount: usd(-60000), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
			NextDue: due,
		}
		_, api := setup(t, bill, 64000, due)
		p := page(t, api, budgets.View{})
		home := line(t, p, "home")
		if len(home.Landings) != 1 || !home.Landings[0].HasPaid || home.Landings[0].SetAside != usd(60000) || home.Landings[0].Paid != usd(64000) {
			t.Fatalf("Landings = %+v, want $600 set aside and $640 paid", home.Landings)
		}
	})

	t.Run("paused set-aside bill reports stop reason paused", func(t *testing.T) {
		bill := domain.Recurring{
			ID: "ins", Label: "Insurance", CategoryID: "home", AccountID: "checking",
			Amount: usd(-60000), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
			FirstDue:  date(time.January, 15).AddDate(1, 0, 0),
			NextDue:   date(time.January, 15).AddDate(1, 0, 0),
			CreatedAt: date(time.January, 1),
			Paused:    true,
			History: []domain.BillVersion{
				{
					Until:      date(time.March, 10),
					Amount:     usd(-60000),
					Cadence:    domain.CadenceYearly,
					CategoryID: "home",
					AccountID:  "checking",
					Spread:     true,
					First:      date(time.January, 15).AddDate(1, 0, 0),
				},
			},
		}
		_, api := setup(t, bill, 0, time.Time{})
		p := page(t, api, budgets.View{})
		home := line(t, p, "home")
		if len(home.Landings) != 1 {
			t.Fatalf("Landings = %+v, want 1 freed item (Spent=%v)", home.Landings, home.Spent)
		}
		got := home.Landings[0]
		if !got.Freed || got.Stop != "paused" || !got.SetAside.IsPositive() {
			t.Errorf("Landing = %+v, want Freed=true Stop=paused SetAside>0", got)
		}
	})
}
