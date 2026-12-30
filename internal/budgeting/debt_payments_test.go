// SPDX-License-Identifier: MIT

package budgeting

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Three bills pay one loan. Which of them a transfer pays, and how much each has then, is what the proved model
// says: CashFlux.BillParts in formal/lean.
func TestTransfersPayTheBillsThatTheModelSays(t *testing.T) {
	on := func(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }
	accounts := []domain.Account{{ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"}}
	budget, rates := domain.Budget{ID: "all", CategoryIDs: []string{"a", "b", "c"}}, currency.Rates{Base: "USD"}
	rows := leanvectors.Lines(t, "bill-parts.tsv")
	for i, line := range rows {
		var v []int64
		for _, field := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			v = append(v, n)
		}
		var bills []domain.Recurring
		for j, id := range []string{"a", "b", "c"} {
			bills = append(bills, domain.Recurring{ID: id, Label: id, CategoryID: id, Amount: money.New(-v[j], "USD"), Cadence: domain.CadenceMonthly, NextDue: on(12), PaysAccountID: "loan"})
		}
		var posted []domain.Transaction
		for j, paid := range v[4 : 4+v[3]] {
			posted = append(posted, domain.Transaction{ID: strconv.Itoa(j), AccountID: "checking", TransferAccountID: "loan", Date: on(1 + j), Amount: money.New(-paid, "USD")})
		}
		for j, bill := range bills {
			got, _, err := payingDebt(bill, bills, accounts, on(1), on(32), rates).paidTo(budget, bill, 0, posted, nil, on(1), on(32), "USD", rates)
			if want := v[j] - v[9+j]; err != nil || got != want {
				t.Fatalf("line %d (%v): bill %s got %d, %v, want %d", i+1, v, bill.ID, got, err, want)
			}
		}
	}
	if len(rows) < 300 {
		t.Errorf("only %d lines", len(rows))
	}
}

// Two bills in two budgets pay one loan. A payment that is neither is counted in one of the budgets.
func TestAPartOfAPaymentIsInOneBudgetOnly(t *testing.T) {
	on := func(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }
	accounts, rates := []domain.Account{{ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"}}, currency.Rates{Base: "USD"}
	bill := func(id string, amount int64, due int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, CategoryID: id, Amount: money.New(-amount, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(due), PaysAccountID: "loan"}
	}
	bills := []domain.Recurring{bill("home", 62000, 12), bill("extra", 10000, 20)}
	posted := []domain.Transaction{{ID: "t", AccountID: "checking", TransferAccountID: "loan", Date: on(10), Amount: money.New(-30000, "USD")}}
	for id, want := range map[string]int64{"home": 30000, "extra": 0} {
		got, err := PaidByTransferWithAccounts(domain.Budget{ID: id, CategoryID: id}, bills, posted, Known{Accounts: accounts}, on(1), on(32), "USD", rates)
		if err != nil || got.Amount != want {
			t.Errorf("the budget of %s has %v, %v, want %d", id, got, err, want)
		}
	}
	// In a budget for a week the payment is in the week in which it was made, also when the bill is due later.
	if got, err := PaidByTransferWithAccounts(domain.Budget{ID: "w", CategoryID: "home"}, bills, posted, Known{Accounts: accounts}, on(4), on(11), "USD", rates); err != nil || got.Amount != 30000 {
		t.Errorf("the week before the bill has %v, %v", got, err)
	}
}
