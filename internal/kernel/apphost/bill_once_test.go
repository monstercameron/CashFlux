// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/store"
)

// goneDue is what a period of a budget counts, in cents: what is gone, and what is still to pay.
type goneDue struct{ gone, due int64 }

// period returns what a budget counts in its period of a day, and the first day of the next one.
func (c *debtHome) period(budgetID string, day time.Time) (goneDue, time.Time) {
	c.t.Helper()
	view, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) (budgeting.ViewBudget, error) {
		var none budgeting.ViewBudget
		in, err := kernelread.Budgets(r, c.now)
		if err != nil {
			return none, err
		}
		budget, _, err := kernel.Get(r, kernel.Budgets, budgetID)
		if err != nil {
			return none, err
		}
		due := kernelread.ReadBillsDue(r, c.now, in.Accounts, in.Transactions, in.Recurring)
		in.StillDue, in.Asks, in.Period.Anchor = due.StillDue, due.Asks, day
		view := budgeting.EvaluateViewBudget(budget, in)
		if view.Error != nil {
			return none, view.Error
		}
		return view, nil
	})
	c.must(err)
	return goneDue{view.Status.Spent.Amount + view.Committed.PaidByTransfer.Amount, view.Committed.Required.Amount}, view.End
}

// periods returns what a budget counts in each of its periods from that of a day to that of now.
func (c *debtHome) periods(budgetID string, day time.Time) (out []goneDue) {
	c.t.Helper()
	for !day.After(c.now) {
		got, next := c.period(budgetID, day)
		out, day = append(out, got), next
	}
	return out
}

// page returns what Budgets says of the only budget in the days of a view, and of all budgets together, which it says for
// days that are not over: for any others it is the same.
func (c *debtHome) page(from, to time.Time) (line, whole goneDue) {
	c.t.Helper()
	page, err := c.h.Budgets.Page(c.t.Context(), budgets.View{From: from, To: to})
	c.must(err)
	one, all := page.Budgets[0], page.Whole
	line = goneDue{one.Spent.Amount + one.PaidByTransfer.Amount, one.BillsDue.Amount.Amount}
	if all == nil {
		return line, line
	}
	return line, goneDue{all.Spent.Amount.Amount + all.PaidByTransfer.Amount, all.Bills.Amount.Amount}
}

// cardCase is a card with a bill of $400.00 on the 5th of each month, which only transfers pay.
type cardCase struct {
	card   func(card *domain.Account)
	budget func(b *domain.Budget)
	// does is what somebody does from January on, and now the day on which the budget is read.
	does func(c *debtHome)
	now  time.Time
	want []goneDue // of each period from January
	// late is what is still open of the bills of months that are over. Only a view that has those months counts it.
	late int64
}

func (has cardCase) home(t *testing.T) *debtHome {
	card := domain.Account{ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: dollars(-9_000_00), DueDayOfMonth: 5, MinPayment: dollars(400_00)}
	bill := monthlyBill("bill", 400_00, onDay(2026, 1, 5))
	bill.PaysAccountID, bill.CategoryID = "card", "debt"
	budget := domain.Budget{ID: "b", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(1_000_00)}
	if has.card != nil {
		has.card(&card)
	}
	if has.budget != nil {
		has.budget(&budget)
	}
	c := newDebtHome(t, onDay(2026, 1, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), card}, Recurring: []domain.Recurring{bill}, Budgets: []domain.Budget{budget},
		Categories: []domain.Category{{ID: "debt", Name: "Debt", Kind: domain.KindExpense}}})
	has.does(c)
	return c.on(has.now)
}

// pays sends money to the card on a day of 2026.
func (c *debtHome) pays(m time.Month, day int, amount int64) {
	c.on(onDay(2026, m, day)).send("chk", "card", dollars(amount), onDay(2026, m, day))
}

// charges enters a row on the card in the category of the budget, or in that of the shop.
func (c *debtHome) charges(m time.Month, category, name string, amount int64) {
	c.on(onDay(2026, m, 3))
	c.must(c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint(name, m), AccountID: "card", CategoryID: category, Payee: name, Desc: name, Date: onDay(2026, m, 3), Amount: dollars(-amount)}))
}

// Every bill of a card counts once in its budget: in the period in which it is paid, or in its own when it is still to pay
// there. All the amounts are worked out by hand. $800.00 that come in at once pay two bills of $400.00.
func TestEveryBillOfACardCountsOnce(t *testing.T) {
	mar := func(day int) time.Time { return onDay(2026, 3, day) }
	late := func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(3, 5, 800_00) }
	for name, has := range map[string]cardCase{
		"the late bill of last month with that of this one": {does: late, now: mar(10), want: []goneDue{{400_00, 0}, {}, {800_00, 0}}},
		"the same, looked at once March is over":            {does: late, now: onDay(2026, 4, 2), want: []goneDue{{400_00, 0}, {}, {800_00, 0}, {0, 400_00}}},
		"February is late and March not paid yet":           {does: func(c *debtHome) { c.pays(1, 5, 400_00) }, now: mar(10), want: []goneDue{{400_00, 0}, {}, {0, 400_00}}, late: 400_00},
		"only the late one is paid":                         {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(3, 2, 400_00) }, now: mar(4), want: []goneDue{{400_00, 0}, {}, {400_00, 400_00}}},
		"one is paid ahead":                                 {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(2, 25, 800_00) }, now: mar(10), want: []goneDue{{400_00, 0}, {800_00, 0}, {}}},
		"one is paid ahead and marked as paid by hand": {does: func(c *debtHome) {
			c.pays(1, 5, 400_00)
			c.pays(2, 5, 800_00)
			_, err := c.h.Recurring.MarkPaid(c.t.Context(), "recurring:bill", mar(5))
			c.must(err)
		}, now: mar(10), want: []goneDue{{400_00, 0}, {800_00, 0}, {}}},
		// The bank asks for the bill of March again when its statement does not close before the money comes.
		"too much is paid before the next statement": {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(2, 5, 800_00) }, now: mar(10), want: []goneDue{{400_00, 0}, {400_00, 0}, {0, 400_00}}},
		"both before the second one is due":          {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(3, 2, 800_00) }, now: mar(10), want: []goneDue{{400_00, 0}, {}, {800_00, 0}}},
		"three at once, the first on time":           {does: func(c *debtHome) { c.pays(1, 5, 1_200_00) }, now: mar(10), want: []goneDue{{400_00, 0}, {}, {0, 400_00}}, late: 400_00},
		"in parts":                                   {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(3, 4, 300_00); c.pays(3, 6, 500_00) }, now: mar(10), want: []goneDue{{400_00, 0}, {}, {800_00, 0}}},
		"in parts that are not enough": {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(3, 4, 300_00); c.pays(3, 6, 200_00) }, now: mar(10),
			want: []goneDue{{400_00, 0}, {}, {500_00, 300_00}}},
		"half on time and the rest late": {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(2, 5, 150_00); c.pays(3, 5, 650_00) }, now: mar(10),
			want: []goneDue{{400_00, 0}, {150_00, 0}, {650_00, 0}}},
		"more than all bills is for purchases": {does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(3, 5, 2_000_00) }, now: mar(10), want: []goneDue{{400_00, 0}, {}, {800_00, 0}}},
		"nobody saved the day and the payment of the card": {card: func(card *domain.Account) { card.DueDayOfMonth, card.MinPayment = 0, dollars(0) },
			does: late, now: mar(10), want: []goneDue{{400_00, 0}, {}, {800_00, 0}}},
		"the statement closes on the 20th": {card: func(card *domain.Account) { card.StatementDay = 20 }, does: late, now: mar(10), want: []goneDue{{400_00, 0}, {}, {800_00, 0}}},
		"the budget begins in March":       {budget: func(b *domain.Budget) { b.EffectiveFrom = mar(1) }, does: late, now: mar(10), want: []goneDue{{}, {}, {800_00, 0}}},
		"by the year":                      {budget: func(b *domain.Budget) { b.Period = domain.PeriodYearly }, does: late, now: mar(10), want: []goneDue{{1_200_00, 3_600_00}}},
		"by the quarter":                   {budget: func(b *domain.Budget) { b.Period = domain.PeriodQuarterly }, does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(2, 5, 400_00); c.pays(4, 5, 800_00) }, now: onDay(2026, 4, 10), want: []goneDue{{800_00, 0}, {800_00, 800_00}}},
		"by the week":                      {budget: func(b *domain.Budget) { b.Period = domain.PeriodWeekly }, does: late, now: mar(10), want: []goneDue{{}, {400_00, 0}, {}, {}, {}, {}, {}, {}, {}, {800_00, 0}, {}}},
		// $120.00 of interest and $30.00 of a fee are spending. The bills that cover them count that much less, whenever they are paid.
		"with interest and a late fee": {does: func(c *debtHome) {
			for m := time.January; m <= time.March; m++ {
				c.charges(m, "debt", "Interest", 120_00)
			}
			c.charges(3, "debt", "Late fee", 30_00)
			late(c)
		}, now: mar(10), want: []goneDue{{400_00, 0}, {120_00, 0}, {680_00, 0}}},
		// What is bought is in another category, and is paid beside the bills.
		"with purchases that are entered": {does: func(c *debtHome) {
			for m := time.January; m <= time.March; m++ {
				c.charges(m, "shop", "Shop", 300_00)
			}
			c.pays(1, 5, 700_00)
			c.pays(3, 5, 1_400_00)
		}, now: mar(10), want: []goneDue{{400_00, 0}, {}, {800_00, 0}}},
	} {
		t.Run(name, func(t *testing.T) {
			c := has.home(t)
			if got := c.periods("b", onDay(2026, 1, 1)); !slices.Equal(got, has.want) {
				t.Fatalf("the periods count %v, want %v, and Bills has %s", got, has.want, c.show(c.dues(onDay(2026, 4, 30))))
			}
			if has.budget != nil {
				return
			}
			sum := goneDue{due: has.late}
			for i, want := range has.want {
				sum.gone, sum.due = sum.gone+want.gone, sum.due+want.due
				first := onDay(2026, time.Month(i+1), 1)
				if line, whole := c.page(first, first.AddDate(0, 1, -1)); line != want || whole != want {
					t.Errorf("%s: Budgets counts %v and all together %v, want %v", first.Month(), line, whole, want)
				}
			}
			if _, whole := c.page(onDay(2026, 1, 1), onDay(2026, time.Month(len(has.want))+1, 0)); whole != sum {
				t.Errorf("the months in one view count %v, want %v", whole, sum)
			}
		})
	}
}

// A budget of $1,000.00 that carries over has $600.00 left of January and all of February, whose bill is not paid. The
// $800.00 of March for both bills leave 600 + 1,000 + 1,000 - 800 = $1,800.00.
func TestALateBillComesOutOfWhatWasCarriedOver(t *testing.T) {
	c := cardCase{budget: func(b *domain.Budget) { b.Rollover, b.RolloverStart = true, onDay(2026, 1, 1) },
		does: func(c *debtHome) { c.pays(1, 5, 400_00); c.pays(3, 5, 800_00) }, now: onDay(2026, 3, 10)}.home(t)
	page, err := c.h.Budgets.Page(t.Context(), budgets.View{})
	c.must(err)
	if line := page.Budgets[0]; line.Free.Amount != 1_800_00 || line.CarriedIn.Amount != 1_600_00 {
		t.Errorf("%v came in and %v is free, want $1,600.00 and $1,800.00", line.CarriedIn, line.Free)
	}
}
