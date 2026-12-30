// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// twoCards is a household with a card that has a bill of $400.00 on the 5th, and a second one with a bill of 200.00 on the 20th
// when that is planned.
func twoCards(t *testing.T, change func(first, second *domain.Account), planned ...string) *debtHome {
	card := func(id string, day int, least int64) domain.Account {
		return domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
			OpeningBalance: dollars(-5_000_00), DueDayOfMonth: day, MinPayment: dollars(least)}
	}
	first, second := card("first", 5, 400_00), card("second", 20, 200_00)
	if change != nil {
		change(&first, &second)
	}
	set := store.Dataset{Accounts: []domain.Account{checkingOf(), first, second}, Categories: []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
		Budgets: []domain.Budget{{ID: "b", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(2_000_00)}}}
	set.Settings.BaseCurrency, set.Settings.FXRates = "USD", map[string]money.Rate{"EUR": rateOfText(t, "1.25")}
	for _, account := range []domain.Account{first, second} {
		if slices.Contains(planned, account.ID) {
			set.Recurring = append(set.Recurring, domain.Recurring{ID: "bill of " + account.ID, Label: account.ID, Amount: money.New(-account.MinPayment.Amount, account.Currency), Cadence: domain.CadenceMonthly,
				NextDue: onDay(2026, 1, account.DueDayOfMonth), AccountID: "chk", PaysAccountID: account.ID, CategoryID: "debt", CreatedAt: onDay(2026, 1, 1)})
		}
	}
	return newDebtHome(t, onDay(2026, 1, 1), set)
}

// moves sends money between any two accounts on a day of 2026.
func (c *debtHome) moves(from, to string, m time.Month, day int, amount money.Money) {
	c.on(onDay(2026, m, day)).send(from, to, amount, onDay(2026, m, day))
}

// The bill of $400.00 of the first card is paid with the second one, so no money leaves the household on that day. When a bill
// is planned for the second card, the $400.00 count once that card gets them beside its own bills. Without one, money that goes to
// it is only moved, and they count at once. All amounts are worked out by hand.
func TestACardBillThatAnotherCardPaysCountsOnce(t *testing.T) {
	inJanuary := func(c *debtHome) { c.moves("second", "first", 1, 5, dollars(400_00)) }
	charged := func(c *debtHome, name string, amount int64) {
		c.must(c.app.PutTransaction(domain.Transaction{ID: name, AccountID: "second", CategoryID: "debt", Payee: name, Desc: name, Date: onDay(2026, 1, 5), Amount: dollars(-amount)}))
	}
	both := []string{"first", "second"}
	for name, has := range map[string]struct {
		change  func(first, second *domain.Account)
		planned []string
		does    func(c *debtHome)
		want    []goneDue // of January to March, on March 25
	}{
		"both are planned, and February pays it back": {nil, both, func(c *debtHome) {
			inJanuary(c)
			c.moves("chk", "second", 1, 20, dollars(200_00))
			c.moves("chk", "first", 2, 5, dollars(400_00))
			c.moves("chk", "second", 2, 20, dollars(600_00))
			c.moves("chk", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(200_00))
		}, []goneDue{{200_00, 0}, {1_000_00, 0}, {600_00, 0}}},
		"it is paid back on the same day": {nil, both, func(c *debtHome) {
			c.moves("second", "first", 1, 20, dollars(400_00))
			c.moves("chk", "second", 1, 20, dollars(600_00))
			c.moves("chk", "second", 2, 20, dollars(600_00)) // entered before the bill that the card pays on that day
			c.moves("second", "first", 2, 20, dollars(400_00))
			c.moves("chk", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(200_00))
		}, []goneDue{{600_00, 0}, {600_00, 0}, {600_00, 0}}},
		"it is paid back in parts": {nil, both, func(c *debtHome) {
			inJanuary(c)
			c.moves("chk", "second", 1, 20, dollars(300_00))
			c.moves("chk", "first", 2, 5, dollars(400_00))
			c.moves("chk", "second", 2, 20, dollars(350_00))
			c.moves("chk", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(900_00)) // $550.00 of it are for something else
		}, []goneDue{{300_00, 0}, {750_00, 0}, {750_00, 0}}},
		"it stays on the second card": {nil, both, func(c *debtHome) {
			inJanuary(c)
			c.moves("chk", "second", 1, 20, dollars(200_00))
			c.moves("second", "first", 2, 5, dollars(400_00))
			c.moves("chk", "second", 2, 20, dollars(200_00))
			c.moves("second", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(200_00))
		}, []goneDue{{200_00, 0}, {200_00, 0}, {200_00, 0}}},
		"half of it comes from the bank account": {nil, both, func(c *debtHome) {
			c.moves("second", "first", 1, 4, dollars(150_00))
			c.moves("chk", "first", 1, 5, dollars(250_00))
			c.moves("chk", "second", 1, 20, dollars(350_00))
			c.moves("chk", "first", 2, 5, dollars(400_00))
			c.moves("chk", "second", 2, 20, dollars(200_00))
			c.moves("chk", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(200_00))
		}, []goneDue{{600_00, 0}, {600_00, 0}, {600_00, 0}}},
		// The fee is spending in January, and the bill of January covers it.
		"with a fee for the transfer": {nil, both, func(c *debtHome) {
			inJanuary(c)
			charged(c, "Balance transfer fee", 12_00)
			c.moves("chk", "second", 1, 20, dollars(200_00))
			c.moves("chk", "first", 2, 5, dollars(400_00))
			c.moves("chk", "second", 2, 20, dollars(600_00))
			c.moves("chk", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(200_00))
		}, []goneDue{{200_00, 0}, {1_000_00, 0}, {600_00, 0}}},
		// 320 euros are $400.00, and 200 euros $250.00.
		"the second card is in euros": {func(_, second *domain.Account) {
			second.Currency, second.OpeningBalance, second.MinPayment = "EUR", money.New(-5_000_00, "EUR"), money.New(200_00, "EUR")
		}, both, func(c *debtHome) {
			c.moves("second", "first", 1, 5, money.New(320_00, "EUR"))
			c.moves("chk", "second", 1, 20, dollars(250_00))
			c.moves("chk", "first", 2, 5, dollars(400_00))
			c.moves("chk", "second", 2, 20, dollars(650_00))
			c.moves("chk", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(250_00))
		}, []goneDue{{250_00, 0}, {1_050_00, 0}, {650_00, 0}}},
		"the first debt is a loan": {func(first, _ *domain.Account) { first.Type = domain.TypeLoan }, both, func(c *debtHome) {
			inJanuary(c)
			c.moves("chk", "second", 1, 20, dollars(200_00))
			c.moves("chk", "first", 2, 5, dollars(400_00))
			c.moves("chk", "second", 2, 20, dollars(600_00))
			c.moves("chk", "first", 3, 5, dollars(400_00))
			c.moves("chk", "second", 3, 20, dollars(200_00))
		}, []goneDue{{200_00, 0}, {1_000_00, 0}, {600_00, 0}}},
		"nothing is planned for the second card": {nil, []string{"first"}, func(c *debtHome) {
			inJanuary(c)
			c.moves("chk", "second", 1, 20, dollars(400_00))
			c.moves("chk", "first", 2, 5, dollars(400_00))
			c.moves("second", "first", 3, 5, dollars(400_00))
		}, []goneDue{{400_00, 0}, {400_00, 0}, {400_00, 0}}},
		"nothing is planned for either": {nil, nil, func(c *debtHome) {
			inJanuary(c)
			c.moves("chk", "second", 1, 20, dollars(400_00))
		}, []goneDue{{}, {}, {}}},
	} {
		t.Run(name, func(t *testing.T) {
			c := twoCards(t, has.change, has.planned...)
			has.does(c)
			c.on(onDay(2026, 3, 25))
			if got := c.periods("b", onDay(2026, 1, 1)); !slices.Equal(got, has.want) {
				t.Fatalf("the months count %v, want %v", got, has.want)
			}
			for i, want := range has.want {
				first := onDay(2026, time.Month(i+1), 1)
				if line, whole := c.page(first, first.AddDate(0, 1, -1)); line != want || whole != want {
					t.Errorf("%s: Budgets counts %v and all together %v, want %v", first.Month(), line, whole, want)
				}
			}
		})
	}
}

// The debt moves from one card to the other with a payment of $400.00 between them, so every page takes it off the one, puts it on the
// other, with the fee of $12.00, and has the same net worth but for the fee. A goal on either card says what its card does.
func TestDebtThatMovesBetweenCardsMovesEverywhere(t *testing.T) {
	c := twoCards(t, nil, "first", "second")
	for _, id := range []string{"first", "second"} {
		target, monthly := dollars(5_000_00), dollars(600_00)
		_, err := c.h.Goals.Add(t.Context(), goals.Draft{ID: "no " + id, Name: "No " + id, Measure: goals.Money, Currency: "USD", Target: &target, AccountID: id, OwnerID: goals.Shared, Monthly: &monthly})
		c.must(err)
	}
	says := func(when string, first, second, haveFirst, haveSecond int64) {
		t.Helper()
		net, err := c.h.NetWorth.Page(t.Context(), networth.View{})
		c.must(err)
		cash := c.home().Spendable.Cash.Amount.Amount
		if net.Net.Amount.Amount != cash-first-second {
			t.Errorf("%s net worth is %v with %d in cash, want %d", when, net.Net.Amount, cash, cash-first-second)
		}
		if a, b := c.debt("first").Owed.Amount, c.debt("second").Owed.Amount; a != first || b != second {
			t.Errorf("%s Debt has %d and %d, want %d and %d", when, a, b, first, second)
		}
		for id, want := range map[string]int64{"no first": haveFirst, "no second": haveSecond} {
			goal, err := c.h.Goals.Goal(t.Context(), id)
			c.must(err)
			if got := goal.Have; got == nil || got.Amount != want {
				t.Errorf("%s the goal %q has %v, want %d", when, id, got, want)
			}
		}
	}
	says("before", 5_000_00, 5_000_00, 0, 0)
	c.moves("second", "first", 1, 5, dollars(400_00))
	says("once it is moved", 4_600_00, 5_400_00, 400_00, 0)
	c.must(c.app.PutTransaction(domain.Transaction{ID: "fee", AccountID: "second", CategoryID: "debt", Payee: "Bank", Desc: "Balance transfer fee", Date: onDay(2026, 1, 5), Amount: dollars(-12_00)}))
	says("with the fee", 4_600_00, 5_412_00, 400_00, 0)
	c.moves("chk", "second", 1, 20, dollars(612_00))
	says("once it is paid back", 4_600_00, 4_800_00, 400_00, 200_00)
}
