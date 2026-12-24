// SPDX-License-Identifier: MIT

package smartengine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// interestAccount is an account opened with a balance that has received the given interest on the
// first of every month up to June 2026.
func interestAccount(typ domain.AccountType, code string, opening int64, stated float64, monthly ...int64) Input {
	in := baseInput()
	a := acct("s", "Savings", typ, opening, ref.AddDate(-2, 0, 0))
	a.Currency, a.OpeningBalance, a.ExpectedReturnAPR = code, money.New(opening, code), stated
	in.Accounts = []domain.Account{a}
	in.Categories = []domain.Category{{ID: "int", Name: "Interest", Kind: domain.KindIncome}}
	for i, amount := range monthly {
		in.Transactions = append(in.Transactions, domain.Transaction{
			ID: fmt.Sprint("i", i), AccountID: "s", CategoryID: "int", Amount: money.New(amount, code),
			Date: time.Date(2026, time.June-time.Month(len(monthly)-1-i), 1, 0, 0, 0, 0, time.UTC),
		})
	}
	return in
}

func repeat(n int, amount int64) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = amount
	}
	return out
}

func TestEffectiveRateAccusesOnlyAnAccountThatPaidTooLittle(t *testing.T) {
	deposit := func(in Input, day time.Time, amount int64) Input {
		in.Transactions = append(in.Transactions, domain.Transaction{ID: "d", AccountID: "s", Date: day, Amount: money.New(amount, in.Accounts[0].Currency)})
		return in
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	excluded := interestAccount(domain.TypeSavings, "USD", 1_000_000, 4, repeat(12, 3_333)...)
	for i := range 6 {
		excluded.Transactions[2*i].ExcludeFromReports = true
	}
	noRate := interestAccount(domain.TypeSavings, "EUR", 1_000_000, 4, repeat(12, 3_333)...)
	mixed := interestAccount(domain.TypeSavings, "EUR", 1_000_000, 4, repeat(12, 3_333)...)
	mixed.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	cases := []struct {
		name string
		in   Input
		want bool
	}{
		{"4% on $1,000 and $50,000 more since yesterday", deposit(interestAccount(domain.TypeSavings, "USD", 100_000, 4, repeat(12, 333)...), day(6, 14), 5_000_000), false},
		{"0.4% on $50,000 that left yesterday", deposit(interestAccount(domain.TypeSavings, "USD", 5_000_000, 4, repeat(12, 1_667)...), day(6, 14), -4_900_000), true},
		{"every payment made and the next one not due", interestAccount(domain.TypeSavings, "USD", 1_000_000, 4, repeat(3, 3_250)...), false},
		{"a fund that pays 1.5% in dividends and should return 7%", interestAccount(domain.TypeInvestment, "USD", 1_000_000, 7, repeat(12, 1_250)...), false},
		{"half of the interest left out of the reports", excluded, false},
		{"4% in a currency without a rate", noRate, false},
		{"4% in a currency with a rate", mixed, false},
		{"1% instead of 4%", interestAccount(domain.TypeSavings, "USD", 1_000_000, 4, repeat(12, 833)...), true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name == "every payment made and the next one not due" {
				tt.in.Now = day(6, 30)
			}
			got := a13EffectiveRate(tt.in)
			if (len(got) == 1) != tt.want {
				t.Errorf("%d insights, want one: %t", len(got), tt.want)
			}
			for _, g := range got {
				t.Log(g.Detail, g.Amount)
			}
		})
	}
}

func TestEffectiveRateSpeaksTheMoneyOfTheAccount(t *testing.T) {
	in := interestAccount(domain.TypeSavings, "EUR", 1_000_000, 4, repeat(12, 833)...)
	in.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	got := a13EffectiveRate(in)
	if len(got) != 1 {
		t.Fatalf("%d insights, want one", len(got))
	}
	if !strings.Contains(got[0].Detail, "€99.96 of interest") {
		t.Errorf("the interest is not in the account's own money: %s", got[0].Detail)
	}
	// The interest stays in the account, so €99.96 was paid on €10,045.74 on average: 0.995%. The
	// other 3.005% of today's €10,099.96 is €303.50, which is $379.38.
	if want := usd(37_938); got[0].Amount != want {
		t.Errorf("a year costs %v, want %v", got[0].Amount, want)
	}
	in.Rates = currency.Rates{Base: "USD"}
	if got = a13EffectiveRate(in); len(got) != 1 || got[0].HasAmount {
		t.Errorf("without a rate: %+v, want the same message without an amount", got)
	}
}
