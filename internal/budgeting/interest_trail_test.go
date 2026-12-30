// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// 36 months of a card, with some in which nothing is paid: what was charged or given back, what was bought, and what one payment brought
// for the bill and beyond it. What the bill counts in each month is what the proved model says: CashFlux.BillParts.countedCard.
func TestACardOverThreeYearsMatchesTheProvedModel(t *testing.T) {
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	bill := domain.Recurring{ID: "bill", Label: "Bill", CategoryID: "debt", PaysAccountID: "card", AccountID: "chk", Amount: usd(-1_000_00), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)}
	lines := leanvectors.Lines(t, "card-years.tsv")
	if len(lines) < 100 {
		t.Fatalf("only %d lines", len(lines))
	}
	for i, line := range lines {
		var v []int64
		for field := range strings.SplitSeq(line, "\t") {
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			v = append(v, n)
		}
		given, all := map[string]repay.Given{}, []domain.Transaction(nil)
		for m := range 36 {
			on := func(day int) time.Time { return time.Date(2026, time.Month(m+1), day, 0, 0, 0, 0, time.UTC) }
			charged, bought, paid, beyond := v[4*m], v[4*m+1], v[4*m+2], v[4*m+3]
			if charged != 0 {
				all = append(all, domain.Transaction{ID: fmt.Sprint("charge", m), AccountID: "card", CategoryID: "debt", Payee: "Interest", Date: on(3), Amount: usd(-charged), MoneyBack: charged < 0})
			}
			if bought > 0 {
				all = append(all, domain.Transaction{ID: fmt.Sprint("shop", m), AccountID: "card", CategoryID: "shop", Payee: "Shop", Date: on(4), Amount: usd(-bought)})
			}
			if paid+beyond > 0 {
				id := fmt.Sprint("paid", m)
				all = append(all, domain.Transaction{ID: id, AccountID: "chk", TransferAccountID: "card", Date: on(20), Amount: usd(-paid - beyond)})
				given[id] = repay.Given{Bills: map[string]int64{"bill": paid}, Came: paid + beyond}
			}
		}
		known := knownOf([]domain.Account{{ID: "chk", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"}, {ID: "card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"}},
			nil, EarlierIn(all), Grid{}, func() (map[string]repay.Given, error) { return given, nil })
		for m := range 36 {
			start := time.Date(2026, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
			end := start.AddDate(0, 1, 0)
			got, err := PaidByTransferWithAccounts(domain.Budget{ID: "debts", CategoryID: "debt", Period: domain.PeriodMonthly}, []domain.Recurring{bill}, known.Earlier(start, end, nil), known, start, end, "USD", currency.Rates{Base: "USD"})
			if want := v[4*36+m]; err != nil || got.Amount != want {
				t.Fatalf("line %d: the bill counts %v in month %d, want %d: %v", i+1, got, m+1, want, err)
			}
		}
	}
}
