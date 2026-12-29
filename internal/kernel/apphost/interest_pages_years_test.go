// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/store"
)

// 33 months of a loan and a card that charge interest every month, with pauses of up to 20 months in which nobody pays. Then all that was
// missed is paid at once, and purchases on the card are paid months after they were made. In every month a usual month costs, on Goals, Planning, Health and
// Net worth, what a ledger by hand has of the three months before. Reports counts what was charged and bought once, and no payment. The debts owe
// what was charged and bought, less what was paid.
func TestEveryPageHasLateInterestOnce(t *testing.T) {
	const months = 33
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 4713))
			y := &yearOf{r: r, debts: []*yearDebt{{id: "loan"}, {id: "card", card: true}}}
			set := store.Dataset{Accounts: []domain.Account{checkingOf()}, Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
				Budgets: []domain.Budget{{ID: "b", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(2_000_00)}}}
			for i, d := range y.debts {
				asks, kind := []int64{400_00, 200_00}[i], []domain.AccountType{domain.TypeLoan, domain.TypeCreditCard}[i]
				d.asksFor(true, 5, asks)
				d.lent = map[string]*[36]int64{"loan": {}, "card": {}}
				if d.card {
					d.forBills = new([36]int64)
				}
				set.Accounts = append(set.Accounts, domain.Account{ID: d.id, Name: d.id, OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: kind, Currency: "USD", OpeningBalance: dollars(-90_000_00), DueDayOfMonth: 5, MinPayment: dollars(asks)})
				bill := monthlyBill("bill of "+d.id, asks, onDay(2026, 1, 5))
				bill.PaysAccountID, bill.CategoryID = d.id, "debt"
				set.Recurring = append(set.Recurring, bill)
			}
			for m := time.Month(1); m <= months; m++ {
				set.Transactions = append(set.Transactions,
					domain.Transaction{ID: fmt.Sprint("in", m), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"},
					domain.Transaction{ID: fmt.Sprint("out", m), AccountID: "chk", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-2_000_00), Payee: "Shop"})
			}
			y.c = newDebtHome(t, onDay(2026, 1, 1), set)
			enter := func(d *yearDebt, m, day int, category, name string, amount int64) {
				y.c.on(onDay(2026, time.Month(m+1), day))
				y.c.must(y.c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint(name, d.id, m), AccountID: d.id, CategoryID: category, Payee: name, Desc: name, Date: y.c.now, Amount: dollars(-amount)}))
				y.log = append(y.log, fmt.Sprintf("%d/%d %s of %d on %s", m+1, day, name, amount, d.id))
			}
			var pause [2]int
			var missed, bought [2]int64
			spent := int64(months * 2_000_00)
			owed := map[string]int64{"loan": 90_000_00, "card": 90_000_00}
			for m := range months {
				if m >= 3 {
					left, took := y.usual(m)
					y.c.on(onDay(2026, time.Month(m+1), 1)).usual(left/3, took/3)
				}
				for i, d := range y.debts {
					charge := 1_00 + r.Int64N(d.asks[0].amount-1_00)
					enter(d, m, 3, "debt", "Interest", charge)
					d.charged[m], spent = charge, spent+charge
					if d.card && r.IntN(3) == 0 {
						d.bought[m] = 1_00 + r.Int64N(300_00)
						enter(d, m, 4, "shop", "Shop", d.bought[m])
						bought[i], spent = bought[i]+d.bought[m], spent+d.bought[m]
					}
					missed[i] += d.asks[0].amount
					if pause[i]--; pause[i] < 0 && r.IntN(5) == 0 {
						pause[i] = 1 + r.IntN(20)
					}
					if pause[i] < 0 {
						if d.card {
							d.forBills[m] = missed[i]
						}
						d.sent[m], missed[i] = missed[i], 0
						if r.IntN(2) == 0 {
							d.sent[m], bought[i] = d.sent[m]+bought[i], 0
						}
						y.c.moves("chk", d.id, time.Month(m+1), 5+i, dollars(d.sent[m]))
						y.log = append(y.log, fmt.Sprintf("%d/%d %d to %s", m+1, 5+i, d.sent[m], d.id))
					}
					owed[d.id] += d.charged[m] + d.bought[m] - d.sent[m]
				}
			}
			y.c.on(onDay(2026, months, 28))
			for id, want := range owed {
				if got := y.c.debt(id).Owed.Amount; got != want {
					t.Errorf("%s owes %d, want %d", id, got, want)
				}
			}
			var out int64
			for _, first := range []int{2026, 2027, 2028} {
				page, err := y.c.h.Reports.Page(t.Context(), reports.View{Time: reports.Time{Kind: reports.Year, From: onDay(first, 1, 1)}})
				y.c.must(err)
				out += page.Out.Amount.Amount
			}
			if out != spent {
				t.Errorf("Reports has %d spent, want %d", out, spent)
			}
			y.tell()
		})
	}
}
