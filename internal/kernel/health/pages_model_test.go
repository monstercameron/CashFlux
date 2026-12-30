// SPDX-License-Identifier: MIT

package health_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func modelNumbers(t *testing.T, cell string) []int64 {
	t.Helper()
	var out []int64
	for _, part := range strings.Split(cell, ":") {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// TestHealthPagesMatchTheProvedModel compares what the page counts as cash, debts and cards, and what it
// says is missing, with formal/lean/CashFlux/HealthPages.lean.
func TestHealthPagesMatchTheProvedModel(t *testing.T) {
	lines, reasons := leanvectors.Lines(t, "health-pages.tsv"), map[health.Reason]int{}
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		if len(cells) != 6 {
			t.Fatalf("line %d has %d columns", i+1, len(cells))
		}
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) { checkHealthLine(t, cells, reasons) })
	}
	for _, reason := range []health.Reason{"", health.NoRate, health.NoSpending, health.NoPayments, health.NoCards, health.NoLimits} {
		if reasons[reason] < 2 {
			t.Errorf("only %d of %d lines are about %q", reasons[reason], len(lines), reason)
		}
	}
}

func checkHealthLine(t *testing.T, cells []string, reasons map[health.Reason]int) {
	income, cost := modelNumbers(t, cells[0])[0], modelNumbers(t, cells[1])[0]
	var accounts []domain.Account
	for i, spec := range strings.Split(cells[2], ",") {
		v := modelNumbers(t, spec)
		id, code := "checking", "USD"
		if i > 0 {
			id = fmt.Sprint("account", i)
		}
		if v[2] == 0 {
			code = "JPY"
		}
		kind := []domain.AccountType{domain.TypeChecking, domain.TypeSavings, domain.TypeInvestment, domain.TypeCreditCard, domain.TypeLoan}[v[0]]
		account := holds(id, kind, money.New(v[1], code))
		if i == 0 { // three months pass through it
			account.OpeningBalance.Amount -= 3 * (income - cost)
		}
		if v[0] == 1 {
			account.LockUntil = on(9, 1)
		}
		if v[0] >= 3 {
			account.Class, account.LiabilitySign = domain.ClassLiability, domain.LiabilityNegativeOwed
			account.MinPayment, account.CreditLimit = money.New(v[3], code), money.New(v[4], code)
		}
		account.ExcludeFromNetWorth = v[5] == 0
		accounts = append(accounts, account)
	}
	var transactions []domain.Transaction
	for month := time.Month(0); month <= 2; month++ {
		if income > 0 {
			transactions = append(transactions, paid(fmt.Sprint("in", int(month)), on(month, 1), money.New(income, "USD"), ""))
		}
		if cost > 0 {
			transactions = append(transactions, paid(fmt.Sprint("out", int(month)), on(month, 1), money.New(-cost, "USD"), "food"))
		}
	}
	page := household(t, accounts, transactions...).page(t)

	why := map[health.FactorKind]health.Reason{}
	for _, other := range page.NotCounted {
		why[other.Kind] = other.Reason
	}
	names := []health.Reason{"", health.NoRate, health.NoSpending, health.NoPayments, health.NoCards, health.NoLimits}
	same := func(what string, got, want int64) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %d, want %d", what, got, want)
		}
	}
	missing := func(m *money.Money) int64 {
		if m == nil {
			return 0
		}
		return m.Amount
	}
	counted := func(kind health.FactorKind, reason int64) bool {
		t.Helper()
		reasons[names[reason]]++
		if why[kind] != names[reason] {
			t.Errorf("%s does not count because %q, want %q", kind, why[kind], names[reason])
			return false
		}
		return reason == 0
	}

	if v := modelNumbers(t, cells[3]); counted(health.ReserveFactor, v[0]) {
		same("cash", page.Reserve.Cash.Amount, v[1])
		same("a month", page.Reserve.Month.Amount, cost)
		same("tenths of a month", page.Reserve.Tenths, v[2])
		same("cash that is missing", missing(page.Reserve.Short), v[3])
	}
	if v := modelNumbers(t, cells[4]); counted(health.PaymentsFactor, v[0]) {
		same("payments a month", page.Payments.Month.Amount, v[1])
		same("percent of the income", int64(page.Payments.Percent), v[2]*100)
		same("payments too much", missing(page.Payments.Short), v[3])
		same("debts", int64(len(page.Payments.Debts)), v[4])
	}
	if v := modelNumbers(t, cells[5]); counted(health.CardsFactor, v[0]) {
		same("owed on cards", page.Cards.Owed.Amount, v[1])
		same("limits", page.Cards.Limits.Amount, v[2])
		same("percent of the limits", int64(page.Cards.Percent), v[3]*100)
		same("owed too much", missing(page.Cards.Short), v[4])
	}
}
