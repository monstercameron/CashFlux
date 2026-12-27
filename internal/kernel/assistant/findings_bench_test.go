// SPDX-License-Identifier: MIT

package assistant

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func seedLargeHousehold(tb testing.TB, n int) *home {
	tb.Helper()
	h := household(tb)
	card := account("card2", "Travel card", domain.TypeCreditCard, usd(-120000))
	card.DueDayOfMonth = 15
	card.MinPayment = usd(4500)
	loan := account("loan1", "Car loan", domain.TypeCreditCard, usd(-850000))
	loan.DueDayOfMonth = 22
	loan.MinPayment = usd(32000)
	eurAcct := account("eur1", "Euro account", domain.TypeChecking, money.New(150000, "EUR"))
	kerneltest.Seed(tb, h.Fixture, kernel.Accounts, card, loan, eurAcct)
	kerneltest.Seed(tb, h.Fixture, kernel.Recurring,
		domain.Recurring{ID: "rent-r", Label: "Landlord", Amount: usd(-100000), Cadence: domain.CadenceMonthly, NextDue: day(3, 2).AddDate(-2, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "net-r", Label: "Internet", Amount: usd(-6500), Cadence: domain.CadenceMonthly, NextDue: day(3, 10).AddDate(-1, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "gym-r", Label: "Gym", Amount: usd(-4000), Cadence: domain.CadenceWeekly, NextDue: day(3, 1).AddDate(-1, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "card2-r", Label: "Travel card payment", Amount: usd(-4500), Cadence: domain.CadenceMonthly, NextDue: day(3, 15).AddDate(-1, 0, 0), AccountID: "chk"},
		domain.Recurring{ID: "loan1-r", Label: "Car loan payment", Amount: usd(-32000), Cadence: domain.CadenceMonthly, NextDue: day(3, 22), AccountID: "chk"},
	)
	list := make([]domain.Transaction, n)
	accts := []string{"chk", "sav", "visa", "card2", "loan1"}
	cats := []string{"food", "rent", "fun", "pay", ""}
	for i := range list {
		on := day(3, 18).AddDate(0, 0, -(i*10)/9)
		acct := accts[i%len(accts)]
		amt := usd(int64(-1000 - (i*37)%6500))
		cat := cats[i%4]
		if i%17 == 0 {
			amt = usd(int64(20000 + (i*13)%50000))
			cat = "pay"
		} else if i%29 == 0 {
			acct = "eur1"
			amt = money.New(int64(-1500-(i*19)%4000), "EUR")
		} else if i%43 == 0 {
			cat = ""
		}
		if i%101 == 0 && acct != "eur1" {
			amt = usd(-55000)
		}
		list[i] = domain.Transaction{
			ID:         fmt.Sprintf("tx-%04d", i),
			AccountID:  acct,
			Date:       on,
			Payee:      fmt.Sprintf("Merchant %d", i%45),
			Desc:       fmt.Sprintf("Merchant %d purchase", i%45),
			CategoryID: cat,
			Amount:     amt,
			Reviewed:   true,
		}
	}
	kerneltest.Seed(tb, h.Fixture, kernel.Transactions, list...)
	return h
}

func BenchmarkFindingsSummary3000(b *testing.B) {
	h := seedLargeHousehold(b, 3000)
	s := service{k: h.Kernel, outside: Outside{Talker: h.service}}
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, err := kernel.Query(b.Context(), h.Kernel, func(r kernel.Reader) (found, error) {
				bk, err := readPageBooks(r, h.Kernel.Now())
				if err != nil {
					return found{}, err
				}
				return bk.computeFindings()
			})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("warm", func(b *testing.B) {
		if _, err := s.FindingsSummary(b.Context()); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.FindingsSummary(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
}
