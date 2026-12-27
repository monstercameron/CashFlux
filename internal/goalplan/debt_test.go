// SPDX-License-Identifier: MIT

package goalplan

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// debt-goal.tsv is what formal/lean/generate/DebtGoal.lean wrote from the definitions that "a goal never
// lacks more than is owed", "one payment does for all goals of a debt", full-principal monthly debt
// interest, non-amortization, and exact monthly debt ask are proved about.
func TestPayingOffMatchesTheProvedModel(t *testing.T) {
	for _, line := range lines(t, "debt-goal.tsv") {
		n := numbers(t, line...)
		if got := paidOff(n[0], n[1], n[2]); got != n[3] {
			t.Fatalf("%v: %d is paid off", line, got)
		}
		if got := StillAsks(n[4], n[5]); got != n[6] {
			t.Fatalf("%v: %d is still asked for", line, got)
		}
		apr := float64(n[7]) / 100
		rate, err := DebtMonthlyRate(apr)
		if err != nil {
			t.Fatal(err)
		}
		gotAsk, err := LeastDebt(n[2], n[4], n[8], rate)
		if err != nil || gotAsk != n[9] {
			t.Fatalf("%v: LeastDebt = %d, %v; want %d", line, gotAsk, err, n[9])
		}
		balances, reached, err := Path(Saver{
			Have:        n[0] - n[4],
			Target:      n[0],
			DebtBalance: n[2],
			First:       n[10],
			Monthly:     n[10],
			DebtAPR:     apr,
		})
		if err != nil {
			t.Fatalf("%v: Path err = %v", line, err)
		}
		if n[11] < 0 {
			if reached {
				t.Fatalf("%v: Path reached in %d months, model says never", line, len(balances))
			}
		} else if !reached || int64(len(balances)) != n[11] {
			t.Fatalf("%v: Path reached=%v len=%d, model says %d", line, reached, len(balances), n[11])
		}
	}
}

// debt-goal-later.tsv has a debt whose rate changes twice: what a goal asks for each month (debtAskBy_least)
// and the month in which it is reached (debtMonthsBy_some).
func TestLaterRatesOfADebtMatchTheProvedModel(t *testing.T) {
	for _, line := range lines(t, "debt-goal-later.tsv") {
		n := numbers(t, line...)
		apr, later := float64(n[2])/100, []DebtRate{{Month: int(n[3]), APR: float64(n[4]) / 100}, {Month: int(n[5]), APR: float64(n[6]) / 100}}
		rate, err := DebtMonthlyRate(apr)
		if err != nil {
			t.Fatal(err)
		}
		if ask, err := LeastDebt(n[0], n[1], n[7], rate, later...); err != nil || ask != n[8] {
			t.Fatalf("%v: it asks for %d, %v", line, ask, err)
		}
		balances, reached, err := Path(Saver{Target: n[1], DebtBalance: n[0], First: n[9], Monthly: n[9], DebtAPR: apr, DebtLater: later})
		if err != nil || reached != (n[10] > 0) || reached && int64(len(balances)) != n[10] {
			t.Fatalf("%v: reached %v after %d months, %v", line, reached, len(balances), err)
		}
	}
}

func owing(amount money.Money) domain.Account {
	return domain.Account{ID: "car", Name: "Marcus's car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: amount.Currency,
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(-amount.Amount, amount.Currency)}
}

func pay(id string, day time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "car", Date: day, Amount: amount}
}

func payingOff(target money.Money, created time.Time) domain.Goal {
	return domain.Goal{ID: "goal", Name: "Pay off Marcus's car loan", AccountID: "car", TargetAmount: target, CurrentAmount: usd(777), CreatedAt: created}
}

func withDebt(t *testing.T, goal domain.Goal, debt domain.Account, paid ...domain.Transaction) domain.Goal {
	t.Helper()
	before := goal
	got, err := WithDebts([]domain.Goal{goal}, []domain.Account{debt}, nil, paid, rates, date(2026, time.March, 18))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(goal, before) {
		t.Errorf("the goal that was handed over changed to %+v", goal)
	}
	return got[0]
}

func TestAGoalHasWhatWasPaidOff(t *testing.T) {
	jan10, feb1, mar1 := date(2026, time.January, 10), date(2026, time.February, 1), date(2026, time.March, 1)
	first, second := pay("a", feb1, usd(10_000)), pay("b", mar1, usd(10_000))
	entry := func(id string, day time.Time, amount int64) domain.GoalContribution {
		return domain.GoalContribution{ID: PaidOff + id, At: day, Amount: usd(amount), Opening: id == ""}
	}
	for name, c := range map[string]struct {
		target, owes int64
		created      time.Time
		paid         []domain.Transaction
		has          int64
		entries      []domain.GoalContribution
	}{
		"two payments":               {38_000, 38_000, jan10, []domain.Transaction{second, first}, 20_000, []domain.GoalContribution{entry("a", feb1, 10_000), entry("b", mar1, 10_000)}},
		"some was paid before it":    {40_000, 40_000, jan10, []domain.Transaction{pay("old", date(2026, time.January, 5), usd(2000)), first}, 12_000, []domain.GoalContribution{entry("", jan10, 2000), entry("a", feb1, 10_000)}},
		"for a part of the debt":     {15_000, 38_000, jan10, []domain.Transaction{first, second}, 15_000, []domain.GoalContribution{entry("a", feb1, 10_000), entry("b", mar1, 5000)}},
		"a purchase takes it back":   {38_000, 38_000, jan10, []domain.Transaction{first, pay("b", mar1, usd(-4000))}, 6000, []domain.GoalContribution{entry("a", feb1, 10_000), entry("b", mar1, -4000)}},
		"a payment still to come":    {38_000, 38_000, jan10, []domain.Transaction{first, pay("b", date(2026, time.April, 1), usd(10_000))}, 10_000, []domain.GoalContribution{entry("a", feb1, 10_000)}},
		"paid off, and more":         {15_000, 15_000, jan10, []domain.Transaction{first, second}, 15_000, []domain.GoalContribution{entry("a", feb1, 10_000), entry("b", mar1, 5000)}},
		"nobody knows when":          {38_000, 38_000, time.Time{}, []domain.Transaction{first, second}, 20_000, []domain.GoalContribution{entry("a", feb1, 10_000), entry("b", mar1, 10_000)}},
		"nor when it is only a part": {15_000, 38_000, time.Time{}, []domain.Transaction{first}, 777, nil},
	} {
		got := withDebt(t, payingOff(usd(c.target), c.created), owing(usd(c.owes)), c.paid...)
		if got.CurrentAmount != usd(c.has) || !reflect.DeepEqual(got.Contributions, c.entries) {
			t.Errorf("%s: %v with %+v, want %d with %+v", name, got.CurrentAmount, got.Contributions, c.has, c.entries)
		}
	}
}

// An old amount, an old entry and a growth are no payments.
func TestOnlyPaymentsCountForADebt(t *testing.T) {
	goal := payingOff(usd(38_000), date(2026, time.January, 10))
	goal.Contributions = []domain.GoalContribution{{ID: "x", AccountID: "savings", Amount: usd(9000), At: date(2026, time.March, 2)}}
	goal.ExpectedReturnBips, goal.TargetDate = 700, date(2026, time.April, 30)
	got := withDebt(t, goal, owing(usd(38_000)), pay("a", date(2026, time.February, 1), usd(8000)))
	worked := of(t, got, date(2026, time.March, 18))
	// $300 are missing with March and April left: $150 a month.
	if worked.Have != usd(8000) || worked.ToGo != usd(30_000) || worked.Needs != usd(15_000) {
		t.Errorf("%+v", worked)
	}
}

func TestADebtInAnotherCurrency(t *testing.T) {
	jan10, feb1 := date(2026, time.January, 10), date(2026, time.February, 1)
	// 100 euros of 400 are paid at the rate of the tests.
	want, err := rates.Convert(eur(30_000), "USD")
	if err != nil {
		t.Fatal(err)
	}
	all, err := rates.Convert(eur(40_000), "USD")
	if err != nil {
		t.Fatal(err)
	}
	got := of(t, withDebt(t, payingOff(all, jan10), owing(eur(40_000)), pay("a", feb1, eur(10_000))), date(2026, time.March, 18))
	if got.ToGo != want {
		t.Errorf("%v is missing, want %v", got.ToGo, want)
	}
	yen := withDebt(t, payingOff(usd(38_000), jan10), owing(money.New(500_000, "XTS")))
	if got := of(t, yen, date(2026, time.March, 18)); !reflect.DeepEqual(got.Missing, []string{"XTS"}) || got.Needs.IsPositive() {
		t.Errorf("without a rate: %+v", got)
	}
}

func TestWhichGoalsPayOffADebt(t *testing.T) {
	debt := owing(usd(100))
	savings := domain.Account{ID: "savings", Class: domain.ClassAsset}
	accounts := []domain.Account{savings, debt}
	goal := payingOff(usd(100), time.Time{})
	if got, ok := DebtOf(goal, accounts); !ok || got.ID != "car" {
		t.Errorf("%+v, %v", got, ok)
	}
	for name, change := range map[string]func(*domain.Goal){
		"put away":             func(g *domain.Goal) { g.Archived = true },
		"no account":           func(g *domain.Goal) { g.AccountID = "" },
		"an account of money":  func(g *domain.Goal) { g.AccountID = "savings" },
		"an account long gone": func(g *domain.Goal) { g.AccountID = "gone" },
		"steps, not money":     func(g *domain.Goal) { g.Kind = domain.GoalKindMilestone },
		// Older versions allowed that. It is asked about first, because its money would be nowhere to see.
		"money is set aside for it": func(g *domain.Goal) {
			g.Allocations = []domain.GoalAllocation{{AccountID: "savings", Amount: usd(9000)}}
		},
	} {
		other := goal
		change(&other)
		if _, ok := DebtOf(other, accounts); ok {
			t.Errorf("%s: it pays off a debt", name)
		}
		if got := withDebt(t, other, debt); !reflect.DeepEqual(got, other) {
			t.Errorf("%s: it changed to %+v", name, got)
		}
	}
}

// Whatever is paid and charged, the entries add up to what the goal has, and it never lacks more than
// is owed.
func TestDebtsOfRandomHouseholds(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 34))
	today, part := date(2026, time.March, 18), 0
	for range 3000 {
		debt := owing(usd(random.Int64N(50_000)))
		goal := payingOff(usd(random.Int64N(60_000)+1), time.Time{})
		if random.IntN(4) > 0 {
			goal.CreatedAt = date(2025, time.June, 1).AddDate(0, 0, random.IntN(300))
		}
		var all []domain.Transaction
		owed := -debt.OpeningBalance.Amount
		for i := range random.IntN(12) {
			amount := random.Int64N(9000) - 2000
			all = append(all, pay(fmt.Sprint(i), date(2025, time.June, 1).AddDate(0, 0, random.IntN(400)), usd(amount)))
			if !all[i].Date.After(today) {
				owed -= amount
			}
		}
		got := withDebt(t, goal, debt, all...)
		lacks := goal.TargetAmount.Amount - got.CurrentAmount.Amount
		if goal.CreatedAt.IsZero() && goal.TargetAmount.Amount < owed {
			if got.CurrentAmount != usd(777) {
				t.Fatalf("nobody knows what was paid, and it has %v", got.CurrentAmount)
			}
			continue
		}
		var sum int64
		for _, c := range got.Contributions {
			sum += c.Amount.Amount
		}
		if sum != got.CurrentAmount.Amount || sum < 0 || lacks < 0 || lacks > max(owed, 0) {
			t.Fatalf("has %v, entries %d, lacks %d of %d owed: %+v", got.CurrentAmount, sum, lacks, owed, goal)
		}
		if lacks > 0 && lacks < owed {
			part++
		}
	}
	if part < 100 {
		t.Errorf("only %d goals were for a part", part)
	}
}

func TestSeemsToPay(t *testing.T) {
	debts := []domain.Account{{ID: "visa", Name: "Visa", Class: domain.ClassLiability}, owing(usd(100))}
	if got, ok := SeemsToPay(domain.Goal{Name: "Visa", AccountID: "car"}, debts); !ok || got.ID != "car" {
		t.Errorf("the account counts more than the name: %+v", got)
	}
	if got, ok := SeemsToPay(domain.Goal{Name: "Visa", AccountID: "savings"}, debts); !ok || got.ID != "visa" {
		t.Errorf("by its name: %+v", got)
	}
}

func TestLooksLike(t *testing.T) {
	called := func(id, name string) domain.Account { return domain.Account{ID: id, Name: name} }
	debts := []domain.Account{called("student", "Priya's student loan"), called("car", "Marcus's car loan"), called("visa", "Visa"), called("home", "Home mortgage")}
	for name, want := range map[string]string{
		"Pay off Marcus's car loan":     "car",
		"PAY OFF PRIYA'S STUDENT LOAN!": "student",
		"Payoff car":                    "car",
		"Be debt free: the mortgage":    "home",
		"Visa":                          "visa",
		"Our Visa, gone by June":        "visa",
		"Marcus's car loan":             "car",
		// These say nothing about paying off, or nothing about which one.
		"A car for Marcus":   "",
		"Pay off everything": "",
		"Trip to Lisbon":     "",
		"":                   "",
	} {
		got, ok := LooksLike(name, debts)
		if got.ID != want || ok != (want != "") {
			t.Errorf("%q looks like %q, %v; want %q", name, got.ID, ok, want)
		}
	}
	if _, ok := LooksLike("Pay off the loan", []domain.Account{called("x", "The")}); ok {
		t.Error("a word that says nothing was enough")
	}
}

// $1,000 are owed after this month's $100. A bill pays $200 a month and the goal finds $50, so there are four
// months of that. A goal without bills finds all of it, and one with no part of its own finds nothing.
func TestWhatAGoalFindsItself(t *testing.T) {
	m := func(n int64) money.Money { return money.New(n, "USD") }
	part := m(25000)
	for name, c := range map[string]struct {
		part               *money.Money
		bills, others, due int64
		want               int64
	}{
		"no bills":                    {&part, 0, 0, 0, 100000},
		"a bill":                      {&part, 20000, 0, 0, 20000},
		"a bill still comes in March": {&part, 20000, 0, 30000, 15000},
		"the bill pays all of it":     {&part, 25000, 0, 0, 0},
		"only bills, no part":         {nil, 20000, 0, 0, 0},
		"only others, no part":        {nil, 0, 20000, 0, 0},
	} {
		g := Goal{Part: c.part, ToGo: m(110000), Needs: m(10000), Bills: m(c.bills), Others: m(c.others), Due: m(c.due)}
		if rest, err := g.Rest(); err != nil || rest != m(c.want) {
			t.Errorf("%s: %v, %v; want %d", name, rest, err, c.want)
		}
	}
}
