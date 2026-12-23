// SPDX-License-Identifier: MIT

package saving_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

func debt(id string, kind domain.AccountType, owed money.Money) domain.Account {
	a := account(id, kind, money.New(-owed.Amount, owed.Currency))
	a.Class, a.LiabilitySign = domain.ClassLiability, domain.LiabilityNegativeOwed
	return a
}

// payoff is a goal to pay off all of a debt by the end of June.
func payoff(id, name, debtID string, target money.Money) domain.Goal {
	return domain.Goal{ID: id, Name: name, AccountID: debtID, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		TargetAmount: target, CurrentAmount: money.Zero(target.Currency), CreatedAt: day(3, 1), TargetDate: day(6, 30)}
}

func TestGoalsForDebtsHaveWhatWasPaidOff(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(500000)),
		debt("car", domain.TypeLoan, usd(120000)), debt("villa", domain.TypeLoan, in("EUR", 40000)), debt("swiss", domain.TypeLoan, in("CHF", 40000)))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "a", AccountID: "car", Date: day(3, 10), Amount: usd(20000)},
		domain.Transaction{ID: "b", AccountID: "villa", Date: day(3, 10), Amount: in("EUR", 8000)})
	kerneltest.Seed(t, f, kernel.Goals, payoff("car goal", "Freedom", "car", usd(120000)),
		payoff("villa goal", "A house of our own", "villa", usd(50000)), payoff("swiss goal", "No francs", "swiss", usd(50000)))
	f.Unreadable("the household owes francs without a rate")
	b := read(t, f)
	for id, want := range map[string]struct{ has, lacks, needs int64 }{
		"car goal": {20000, 100000, 10000}, // a quarter of $1,200, less the $200 of this month
		// €400 are $500. €80 are paid, which is $100, so $400 are left. A quarter of $500 is $125, and the
		// $100 of this month are part of it.
		"villa goal": {10000, 40000, 2500},
	} {
		g, ok := b.Goal(id)
		if !ok || g.Have != usd(want.has) || g.ToGo != usd(want.lacks) || g.Needs != usd(want.needs) {
			t.Errorf("%s has %v, lacks %v and needs %v", id, g.Have, g.ToGo, g.Needs)
		}
		if d, ok := b.Debt(g.Goal); !ok || b.SavedSomewhere(g.Goal) {
			t.Errorf("%s pays off %+v, and its money is in no account", id, d)
		}
		if _, asks := b.AsksFor(g.Goal); asks {
			t.Errorf("%s asks what is known", id)
		}
	}
	if g, _ := b.Goal("swiss goal"); g.Known() || g.Needs.IsPositive() {
		t.Errorf("without a rate: %+v", g)
	}
	car, _ := b.Account("car")
	if owed, err := b.Owed(car); err != nil || owed != usd(100000) {
		t.Errorf("%v is owed: %v", owed, err)
	}
}

func TestWhichGoalsAskForTheirDebt(t *testing.T) {
	bill := debt("power", domain.TypeUtilities, usd(9000))
	old := debt("old", domain.TypeLoan, usd(9000))
	old.Archived = true
	f := home(t, account("chk", domain.TypeChecking, usd(500000)), debt("car", domain.TypeLoan, usd(120000)), debt("boat", domain.TypeLoan, usd(0)), bill, old)
	named := func(id, name string) domain.Goal { return payoff(id, name, "", usd(120000)) }
	no := named("no", "Pay off the car")
	no.NotDebts = []string{"car"}
	reached := named("reached", "Pay off the car")
	reached.CurrentAmount = usd(120000)
	kerneltest.Seed(t, f, kernel.Goals, named("yes", "Pay off the car"), no, reached,
		named("boat", "Pay off the boat"), named("power", "Pay off the power"), named("old", "Pay off the old"), named("trip", "Trip"))
	b := read(t, f)
	for _, g := range b.All {
		d, asks := b.AsksFor(g)
		if asks != (g.ID == "yes") || asks && d.ID != "car" {
			t.Errorf("%s asks: %v, for %q", g.ID, asks, d.ID)
		}
	}
}

// What a goal has in no account may still be somebody's money, when the goal names where it saves.
func TestAGoalWithoutAPlace(t *testing.T) {
	b := read(t, home(t, account("chk", domain.TypeChecking, usd(500000)), debt("car", domain.TypeLoan, usd(120000))))
	for place, somewhere := range map[string]bool{"": false, "gone": false, "chk": true, "car": false} {
		if b.SavedSomewhere(domain.Goal{AccountID: place, CurrentAmount: usd(1)}) != somewhere {
			t.Errorf("a goal in %q: want %v", place, somewhere)
		}
	}
	if _, ok := b.Goal("gone"); ok {
		t.Error("a goal that is not there was found")
	}
}

func TestFreeForGoals(t *testing.T) {
	b := read(t, household(t))
	// Home says $3,818.00. The trip still asks for $100 of what it is worked out from.
	free, spendable, err := b.FreeForGoals()
	if err != nil || free.Amount != usd(391800) || spendable.Amount != usd(381800) || !free.Complete() {
		t.Errorf("%+v, %+v, %v", free, spendable, err)
	}
	poor, err := b.With([]domain.Goal{goal("all", usd(500000)), dated("trip", "ann", 10000)})
	if err != nil {
		t.Fatal(err)
	}
	if free, spendable, err := poor.FreeForGoals(); err != nil || !free.Amount.IsZero() || !spendable.Amount.IsZero() {
		t.Errorf("everything is set aside: %+v, %+v, %v", free, spendable, err)
	}
}

// $1,000 now, $600 rent on March 22nd and pay on the 28th, in ten days: $400 are left for ten days.
func TestDaily(t *testing.T) {
	household := func(t *testing.T, rent int64, goals ...domain.Goal) saving.Book {
		f := home(t, account("chk", domain.TypeChecking, usd(100000)))
		kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-rent), day(3, 22)), bill("pay", usd(200000), day(3, 28)))
		kerneltest.Seed(t, f, kernel.Goals, goals...)
		return read(t, f)
	}
	for name, c := range map[string]struct {
		rent, keep, aside int64
		want              saving.Daily
	}{
		"nothing is wanted":       {60000, 0, 0, saving.Daily{State: saving.DailyFree, Amount: usd(4000), Day: day(3, 27), Goals: usd(0)}},
		"some is for a goal":      {60000, 0, 30000, saving.Daily{State: saving.DailyFree, Amount: usd(1000), Day: day(3, 27), Goals: usd(30000)}},
		"all of it is for a goal": {60000, 0, 40000, saving.Daily{State: saving.DailyGoals, Amount: usd(0), Day: day(3, 22), Goals: usd(40000)}},
		"some is to stay":         {60000, 10000, 0, saving.Daily{State: saving.DailyFree, Amount: usd(3000), Day: day(3, 27), Goals: usd(0)}},
		"all of it is to stay":    {60000, 40000, 0, saving.Daily{State: saving.DailyNone, Amount: usd(0), Day: day(3, 22), Goals: usd(0)}},
		"less than is to stay":    {60000, 45000, 0, saving.Daily{State: saving.DailyShort, Amount: usd(0), Day: day(3, 22), Short: &money.Money{Amount: 5000, Currency: "USD"}, Goals: usd(0)}},
		"the rent is too much":    {110000, 5000, 0, saving.Daily{State: saving.DailyShort, Amount: usd(0), Day: day(3, 22), Short: &money.Money{Amount: 15000, Currency: "USD"}, Goals: usd(0)}},
	} {
		b := household(t, c.rent, goal("car", usd(c.aside)))
		b.Keep = usd(c.keep)
		f, err := b.Forecast(day(3, 31))
		if err != nil {
			t.Fatal(err)
		}
		got, err := b.Daily(f)
		if err != nil || got == nil {
			t.Fatalf("%s: %v, %v", name, got, err)
		}
		short := got.Short == nil && c.want.Short == nil || got.Short != nil && c.want.Short != nil && *got.Short == *c.want.Short
		if got.State != c.want.State || got.Amount != c.want.Amount || !got.Day.Equal(c.want.Day) || got.Goals != c.want.Goals || !short || got.Tight {
			t.Errorf("%s: %+v (%v)", name, got, got.Short)
		}
	}
	b := household(t, 60000)
	if f, err := b.Forecast(day(3, 27)); err != nil {
		t.Fatal(err)
	} else if got, err := b.Daily(f); err != nil || got != nil {
		t.Errorf("without an income in reach: %+v, %v", got, err)
	}
}

// $1,500 a month are $49.31 a day, and only $40 a day are there.
func TestDailyIsTightWhenTheUsualIsTooMuch(t *testing.T) {
	for spent, tight := range map[int64]bool{150000: true, 100000: false} {
		f := home(t, account("chk", domain.TypeChecking, usd(100000-3*(300000-spent))))
		usual(t, f, 300000, spent)
		kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-60000), day(3, 22)), bill("pay", usd(200000), day(3, 28)))
		b := read(t, f)
		ahead, err := b.Forecast(day(3, 31))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := b.Daily(ahead); err != nil || got == nil || got.Amount != usd(4000) || got.Tight != tight {
			t.Errorf("with %d spent a month: %+v, %v", spent, got, err)
		}
	}
}
