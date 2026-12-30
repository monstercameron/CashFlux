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

// Two bills of $300.00 and $200.00 pay one card. What a budget has in what was spent of its interest already is not in the
// bills again, whichever of them is paid, and what was bought with the card stays beside them.
func TestBillsForADebtCountLessTheInterestThatIsSpent(t *testing.T) {
	on := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	known := Known{Accounts: []domain.Account{{ID: "chk", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
		{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"}},
		Categories: []domain.Category{{ID: "debt", Name: "Debt"}, {ID: "costs", Name: "Interest and fees"}}}
	bill := func(id string, amount int64, day int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, CategoryID: "debt", PaysAccountID: "card", AccountID: "chk", Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: on(day)}
	}
	bills := []domain.Recurring{bill("small", 200_00, 9), bill("large", 300_00, 5)}
	row := func(category, payee string, amount int64) domain.Transaction {
		return domain.Transaction{ID: payee, AccountID: "card", CategoryID: category, Date: on(3), Payee: payee, Amount: usd(amount)}
	}
	paid := func(amount int64) domain.Transaction {
		return domain.Transaction{ID: "paid", AccountID: "chk", TransferAccountID: "card", Date: on(5), Amount: usd(-amount)}
	}
	back := row("debt", "Interest refund", 50_00)
	back.MoneyBack = true
	debts, costs := domain.Budget{ID: "debts", CategoryID: "debt"}, domain.Budget{ID: "costs", CategoryID: "costs"}
	for name, c := range map[string]struct {
		budgets        []domain.Budget
		posted         []domain.Transaction
		transfer, open int64
	}{
		"nothing is charged":                  {[]domain.Budget{debts}, nil, 0, 500_00},
		"it is charged":                       {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00)}, 0, 380_00},
		"a part was given back":               {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), back}, 0, 430_00},
		"the bank calls it a finance charge":  {[]domain.Budget{debts}, []domain.Transaction{row("debt", "FINANCE CHARGE", -120_00)}, 0, 380_00},
		"something was bought":                {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Shop", -120_00)}, 0, 500_00},
		"one bill is paid":                    {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), paid(300_00)}, 180_00, 200_00},
		"a part of one is paid":               {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), paid(100_00)}, 0, 380_00},
		"both are paid":                       {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -120_00), paid(300_00), paid(200_00)}, 380_00, 0},
		"more than the bills is charged":      {[]domain.Budget{debts}, []domain.Transaction{row("debt", "Interest", -600_00)}, 0, 0},
		"another budget has it":               {[]domain.Budget{debts}, []domain.Transaction{row("costs", "Bank", -120_00)}, 0, 500_00},
		"both budgets together, by category":  {[]domain.Budget{debts, costs}, []domain.Transaction{row("costs", "Bank", -120_00), paid(300_00)}, 180_00, 200_00},
		"two budgets that count it both once": {[]domain.Budget{debts, debts}, []domain.Transaction{row("debt", "Interest", -120_00)}, 0, 380_00},
	} {
		got, err := CommittedTogether(c.budgets, bills, c.posted, known, usd(1_000_00), on(1), on(32), currency.Rates{Base: "USD"}, nil)
		if err != nil || got.PaidByTransfer.Amount != c.transfer || got.Required.Amount != c.open {
			t.Errorf("%s: %v by transfer and %v open, want %d and %d: %v", name, got.PaidByTransfer, got.Required, c.transfer, c.open, err)
		}
		if len(c.budgets) > 1 {
			continue
		}
		one, err := CommittedWithAccounts(c.budgets[0], bills, c.posted, known, usd(1_000_00), on(1), on(32), currency.Rates{Base: "USD"}, nil)
		if err != nil || one.PaidByTransfer != got.PaidByTransfer || one.Required != got.Required {
			t.Errorf("%s: alone it has %v by transfer and %v open: %v", name, one.PaidByTransfer, one.Required, err)
		}
		if gone, err := AlsoGone(c.budgets[0], bills, c.posted, known, on(1), on(32), on(20), "USD", currency.Rates{Base: "USD"}); err != nil || gone.Amount != c.transfer {
			t.Errorf("%s: %v is gone besides what was spent: %v", name, gone, err)
		}
	}
}

// A card or loan asks for a payment itself, and up to three smaller bills come on top. That payment covers the interest first, so the
// bills count less only for what is more than it, one after the other. An amount of zero is no bill.
func TestInterestBesideAPaymentMatchesTheProvedModel(t *testing.T) {
	on := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	budget := domain.Budget{ID: "debts", CategoryID: "debt"}
	lines := leanvectors.Lines(t, "bill-interest.tsv")
	if len(lines) < 300 {
		t.Fatalf("only %d lines", len(lines))
	}
	for i, line := range lines {
		var v [8]int64
		for at, field := range strings.Split(line, "\t") {
			var err error
			if v[at], err = strconv.ParseInt(field, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		for _, kind := range []domain.AccountType{domain.TypeCreditCard, domain.TypeLoan} {
			known := Known{Accounts: []domain.Account{{ID: "chk", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
				{ID: "owed", Type: kind, Class: domain.ClassLiability, Currency: "USD", MinPayment: usd(v[1]), DueDayOfMonth: 5}}}
			var bills []domain.Recurring
			want := map[string]int64{}
			for at, amount := range v[2:5] {
				if amount > 0 {
					id := fmt.Sprint("bill", at)
					bills = append(bills, domain.Recurring{ID: id, Label: id, CategoryID: "debt", PaysAccountID: "owed", AccountID: "chk", Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: on(9 + at)})
					want[id] = v[5+at]
				}
			}
			posted := []domain.Transaction{{ID: "interest", AccountID: "owed", CategoryID: "debt", Date: on(3), Payee: "Interest", Amount: usd(-v[0])}}
			got, err := CommittedWithAccounts(budget, bills, posted, known, usd(1_000_000_00), on(1), on(32), currency.Rates{Base: "USD"}, nil)
			if err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			for _, item := range got.Items {
				if want[item.RecurringID] != item.Amount.Amount {
					t.Fatalf("line %d, %s: %s counts %v, want %d of %v", i+1, kind, item.RecurringID, item.Amount, want[item.RecurringID], v)
				}
				delete(want, item.RecurringID)
			}
			for id, left := range want {
				if left != 0 {
					t.Fatalf("line %d, %s: %s is not there, want %d of %v", i+1, kind, id, left, v)
				}
			}
		}
	}
}

// Everything that is paid on a loan counts in the budget of its bills, also what it asks for itself. So that payment gives back the interest
// that it covers. Each line has the interest, what the loan asks for itself, what was paid beyond its bills, three bills that are
// all paid, the largest first, and what each of them counts.
func TestWhatALoanGotBeyondItsBillsMatchesTheProvedModel(t *testing.T) {
	on := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	usd := func(n int64) money.Money { return money.New(n, "USD") }
	lines := leanvectors.Lines(t, "bill-loan-interest.tsv")
	if len(lines) < 300 {
		t.Fatalf("only %d lines", len(lines))
	}
	for i, line := range lines {
		var v [9]int64
		for at, field := range strings.Split(line, "\t") {
			var err error
			if v[at], err = strconv.ParseInt(field, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		paid := repay.Given{Bills: map[string]int64{"bill0": v[2]}, Beyond: map[string]int64{"bill0": v[2]}, Came: v[2]}
		var bills []domain.Recurring
		for at, amount := range v[3:6] {
			if amount > 0 {
				id := fmt.Sprint("bill", at)
				bills = append(bills, domain.Recurring{ID: id, Label: id, CategoryID: "debt", PaysAccountID: "loan", AccountID: "chk", Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: on(9 + at)})
				paid.Bills[id], paid.Came = paid.Bills[id]+amount, paid.Came+amount
			}
		}
		known := Known{Accounts: []domain.Account{{ID: "chk", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
			{ID: "loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", MinPayment: usd(v[1]), DueDayOfMonth: 5}},
			Given: func() (map[string]repay.Given, error) { return map[string]repay.Given{"paid": paid}, nil }}
		posted := []domain.Transaction{{ID: "interest", AccountID: "loan", CategoryID: "debt", Date: on(3), Payee: "Interest", Amount: usd(-v[0])},
			{ID: "paid", AccountID: "chk", TransferAccountID: "loan", Date: on(5), Amount: usd(-paid.Came)}}
		got, err := AlsoGone(domain.Budget{ID: "debts", CategoryID: "debt"}, bills, posted, known, on(1), on(32), on(20), "USD", currency.Rates{Base: "USD"})
		if want := v[6] + v[7] + v[8]; err != nil || got.Amount != want {
			t.Fatalf("line %d: %v is gone besides the interest, want %d of %v: %v", i+1, got, want, v, err)
		}
	}
}
