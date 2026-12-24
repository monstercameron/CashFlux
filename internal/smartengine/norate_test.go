// SPDX-License-Identifier: MIT

package smartengine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
)

func eur(minor int64) money.Money { return money.New(minor, "EUR") }

func euroAccount(id, name string, opening int64) domain.Account {
	a := acct(id, name, domain.TypeChecking, opening, ref.AddDate(0, -1, 0))
	a.Currency, a.OpeningBalance = "EUR", eur(opening)
	return a
}

// An amount that cannot be converted is unknown, not zero. An insight that would have to add it up
// says nothing, and one that looks at each item by itself leaves out only that item.
func TestInsightsSayNothingAboutAmountsWithoutARate(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	bill := func(id string, amount money.Money, d int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, Amount: amount, Cadence: domain.CadenceMonthly, NextDue: day(6, d)}
	}
	charge := func(id, payee string, when time.Time, amount money.Money) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Date: when, Amount: amount, Payee: payee, Desc: payee, CategoryID: "c"}
	}

	cashInEuros := baseInput()
	cashInEuros.Accounts = []domain.Account{euroAccount("e", "Euro checking", 800_000)}

	twoBills := baseInput()
	twoBills.Accounts = []domain.Account{acct("chk", "Checking", domain.TypeChecking, 500_000, ref)}
	twoBills.Recurring = []domain.Recurring{bill("Rent", eur(-90_000), 17), bill("Power", usd(-10_000), 18)}

	trip := goal("trip", "Trip", 500_000, 200_000, day(12, 1))
	trip.AccountID = "e"
	linked := baseInput()
	linked.Accounts = []domain.Account{euroAccount("e", "Euro savings", 500_000)}
	linked.Goals = []domain.Goal{trip}

	fund := goal("f", "Emergency fund", 0, 0, time.Time{})
	fund.TargetAmount, fund.CurrentAmount = eur(2_000_000), eur(1_500_000)
	emergency := baseInput().withBaseline(500_000, 200_000)
	emergency.Goals = []domain.Goal{fund}

	newShop := baseInput()
	newShop.Transactions = []domain.Transaction{charge("n", "Boulangerie", day(6, 10), eur(-1_250))}

	biggest := baseInput()
	biggest.Transactions = []domain.Transaction{charge("a", "Hotel", day(6, 3), eur(-90_000)), charge("b", "Lunch", day(6, 4), usd(-2_000))}

	paidTwice := baseInput()
	paidTwice.Transactions = []domain.Transaction{charge("a", "Stream", day(5, 10), eur(-1_000)), charge("b", "Stream", day(6, 10), usd(-1_100))}

	cases := []struct {
		name, code string
		in         Input
	}{
		{"€8,000 in checking is not a low balance", "SMART-B8", cashInEuros},
		{"a bill of €900 and one of $100 are not $100 together", "SMART-BL10", twoBills},
		{"€5,000 for a goal of $2,000 so far is no loss", "SMART-G19", linked},
		{"an emergency fund of €15,000 is not empty", "SMART-G11", emergency},
		{"a hotel for €900 is more than a lunch for $20", "SMART-T11", biggest},
		{"a price in euros was no free trial", "SMART-SU3", paidTwice},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := findInsight(Run(tt.in, enable(tt.code)), tt.code); ok {
				t.Errorf("without a rate: %q: %q", got.Title, got.Detail)
			}
		})
	}

	t.Run("a new shop is shown with the price that was paid", func(t *testing.T) {
		got, ok := findInsight(Run(newShop, enable("SMART-T19")), "SMART-T19")
		if !ok || got.Amount != eur(1_250) || !strings.Contains(got.Detail, newShop.amount(eur(1_250))) {
			t.Errorf("got %+v, want the €12.50 that were paid", got)
		}
	})
	t.Run("one goal in euros does not hide the others", func(t *testing.T) {
		in := linked
		other := goal("car", "Car", 300_000, 200_000, day(12, 1))
		other.AccountID = "chk"
		in.Accounts = append([]domain.Account{acct("chk", "Checking", domain.TypeChecking, 50_000, ref)}, in.Accounts...)
		in.Goals = append([]domain.Goal{other}, in.Goals...)
		var keys []string
		for _, i := range Run(in, enable("SMART-G19")) {
			if i.Feature == "SMART-G19" {
				keys = append(keys, i.Key)
			}
		}
		if len(keys) != 1 || keys[0] != "SMART-G19:car" {
			t.Errorf("got %v, want only the car", keys)
		}
	})
	t.Run("one shop or category in euros does not hide the others", func(t *testing.T) {
		in := baseInput()
		in.Categories = []domain.Category{{ID: "c", Name: "Food", Kind: domain.KindExpense}, {ID: "d", Name: "Fuel", Kind: domain.KindExpense}}
		in.Budgets = []domain.Budget{
			{ID: "bc", Name: "Food", CategoryID: "c", Period: domain.PeriodMonthly, Limit: usd(10_000)},
			{ID: "bd", Name: "Fuel", CategoryID: "d", Period: domain.PeriodMonthly, Limit: usd(10_000)},
		}
		// The first charge of each shop is the one in euros, where there is one.
		for i, amount := range []int64{20_000, 30_000, 60_000, 25_000, 50_000} {
			when := day(time.Month(1+i), 10)
			food, fuel := charge("c"+string(rune('a'+i)), "Market", when, usd(-amount)), charge("d"+string(rune('a'+i)), "Station", when, usd(-amount))
			if i == 0 {
				food.Amount = eur(-amount)
			}
			if i == 4 {
				later := food
				later.ID, later.Amount = "later", eur(-900)
				in.Transactions = append(in.Transactions, later)
			}
			fuel.CategoryID = "d"
			in.Transactions = append(in.Transactions, food, fuel)
		}
		codes := []string{"SMART-B7", "SMART-BL1", "SMART-BL14"}
		seen := map[string]int{}
		for _, i := range Run(in, enable(codes...)) {
			if !slices.Contains(codes, i.Feature) {
				continue
			}
			seen[i.Feature]++
			if strings.Contains(i.Detail, "Market") || strings.Contains(i.Title, "Food") {
				t.Errorf("without a rate: %q: %q", i.Title, i.Detail)
			}
		}
		for _, code := range codes {
			if seen[code] != 1 {
				t.Errorf("%s says %d things, want one about the other shop", code, seen[code])
			}
		}
	})
	t.Run("a missed payment in euros is shown in euros", func(t *testing.T) {
		in := baseInput()
		loan := euroAccount("l", "Autokredit", -500_000)
		loan.Type, loan.Class, loan.DueDayOfMonth, loan.MinPayment = domain.TypeLoan, domain.ClassLiability, 5, eur(25_000)
		in.Accounts = []domain.Account{loan}
		in.Transactions = []domain.Transaction{charge("x", "Autokredit sticker", day(6, 6), usd(-50))}
		got, ok := findInsight(Run(in, enable("SMART-BL3")), "SMART-BL3")
		if !ok || got.Severity != smart.SeverityAlert || !strings.Contains(got.Detail, in.amount(eur(25_000))) {
			t.Errorf("got %+v, want an alert about €250.00", got)
		}
	})
	t.Run("with a rate the bills are added up", func(t *testing.T) {
		in := twoBills
		in.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.2})}
		got, ok := findInsight(Run(in, enable("SMART-BL10")), "SMART-BL10")
		if !ok || got.Amount != usd(118_000) {
			t.Errorf("got %+v, want $1,180.00", got)
		}
	})
}
