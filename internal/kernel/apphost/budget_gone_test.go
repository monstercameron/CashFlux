// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
)

// goneHousehold has two budgets since October. Insurance allows $100, of which every month puts all aside for the
// $1,200 that are due in May; in November $50 were spent besides, so it was $50 over. Transport allows $1,000: in
// November $700 paid the car by transfer and $250 were spent on fuel.
func goneHousehold(t *testing.T, now time.Time) *Host {
	t.Helper()
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: usd(10_000_00)},
		{ID: "car", Name: "Car Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: usd(-10_000_00), MinPayment: usd(700_00), DueDayOfMonth: 15},
	}, nil, nil)
	budget := func(id, name, category string, limit int64) domain.Budget {
		return domain.Budget{ID: id, Name: name, CategoryID: category, Period: domain.PeriodMonthly, Limit: usd(limit),
			Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 10, 1)}
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, err := range []error{
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "ins", Name: "Insurance", Kind: domain.KindExpense}),
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "trans", Name: "Transport", Kind: domain.KindExpense}),
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "sal", Name: "Salary", Kind: domain.KindIncome}),
			kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "yearly-ins", Label: "Home Insurance", Amount: usd(-1200_00),
				Cadence: domain.CadenceYearly, NextDue: utcOn(2027, 5, 1), AccountID: "chk", CategoryID: "ins", SmoothIntoBudgets: true}),
			kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "car-bill", Label: "Car payment", Amount: usd(-700_00),
				Cadence: domain.CadenceMonthly, NextDue: utcOn(2026, 12, 15), AccountID: "chk", CategoryID: "trans", PaysAccountID: "car"}),
			kernel.Put(tx, kernel.Budgets, budget("b-ins", "Insurance", "ins", 100_00)),
			kernel.Put(tx, kernel.Budgets, budget("b-trans", "Transport", "trans", 1000_00)),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "oct-inc", AccountID: "chk", CategoryID: "sal", Date: utcOn(2026, 10, 1), Amount: usd(5000_00)}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "nov-inc", AccountID: "chk", CategoryID: "sal", Date: utcOn(2026, 11, 1), Amount: usd(5000_00)}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "nov-ins", AccountID: "chk", CategoryID: "ins", Date: utcOn(2026, 11, 10), Amount: usd(-50_00)}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "nov-car-out", AccountID: "chk", TransferAccountID: "car", TransferGroupID: "g1", Date: utcOn(2026, 11, 15), Desc: "Car payment", Amount: usd(-700_00)}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "nov-car-in", AccountID: "car", TransferAccountID: "chk", TransferGroupID: "g1", Date: utcOn(2026, 11, 15), Desc: "Car payment", Amount: usd(700_00)}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "nov-fuel", AccountID: "chk", CategoryID: "trans", Date: utcOn(2026, 11, 20), Amount: usd(-250_00)}),
		} {
			if err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	return h
}

func lineOf(t *testing.T, h *Host, id string, month time.Time) budgets.Line {
	t.Helper()
	page, err := h.Budgets.Page(t.Context(), budgets.View{From: month, To: month.AddDate(0, 1, -1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range page.Budgets {
		if line.ID == id {
			return line
		}
	}
	t.Fatalf("no budget %s", id)
	return budgets.Line{}
}

// What a month put aside for later bills is gone when it is over. Budgets said that Insurance was $50 over and
// showed it as within its limit at 50%, and Health and Notifications said that all budgets were kept.
func TestWhatAMonthPutAsideIsGoneOnEveryPage(t *testing.T) {
	h := goneHousehold(t, utcOn(2026, 12, 2).Add(12*time.Hour))
	november, gone, by := utcOn(2026, 11, 1), money.New(150_00, "USD"), money.New(50_00, "USD")

	line := lineOf(t, h, "b-ins", november)
	if line.Standing != budgets.OverLimit || line.State != budgets.Over || line.Percent != 150 || line.By != by || line.Gone() != gone {
		t.Errorf("Insurance in November: %s and %s, %d%%, by %v, gone %v, want $50 over", line.Standing, line.State, line.Percent, line.By, line.Gone())
	}
	why, err := h.Budgets.Why(t.Context(), "b-ins", utcOn(2026, 11, 30))
	if err != nil {
		t.Fatal(err)
	}
	if why.Reason != budgets.SetAsideForLater || why.By != by {
		t.Errorf("why = %s by %v, want what was set aside by $50", why.Reason, why.By)
	}
	closing, err := h.Budgets.Closing(t.Context(), november, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(closing.Over) != 1 || closing.Over[0].ID != "b-ins" || closing.Over[0].Amount != by {
		t.Errorf("November closed with %+v over, want Insurance by $50", closing.Over)
	}
	health, err := h.Health.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if health.Budgets == nil || health.Budgets.Kept != 1 || health.Budgets.Count != 2 {
		t.Errorf("Health: %+v, want 1 of 2 budgets kept", health.Budgets)
	}
	wins, err := h.Notifications.Wins(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, win := range wins {
		if win.Kind == notifications.BudgetsKept && win.Count != 1 {
			t.Errorf("Notifications celebrate %d kept budgets, want only Transport", win.Count)
		}
	}
	facts, err := assistant.NewWith(h.Kernel, assistantOutside(h.Kernel, nil)).Answer(t.Context(), "How did my insurance budget do in November?")
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) == 0 || facts[0].Kind != assistant.SayBudgetWasOver || facts[0].Amount.Abs() != by {
		t.Errorf("the assistant says %+v, want $50 over", facts)
	}
}

// The month before, the list of earlier months, the year and the plan for the next month tell the same amount.
func TestTheMonthBeforeSpentTheSameEverywhere(t *testing.T) {
	h := goneHousehold(t, utcOn(2026, 12, 2).Add(12*time.Hour))
	december := utcOn(2026, 12, 1)
	year, err := h.Budgets.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := h.Budgets.Proposal(t.Context(), budgets.PlanAsk{Day: december})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]money.Money{"b-ins": money.New(150_00, "USD"), "b-trans": money.New(950_00, "USD")} {
		if got := lineOf(t, h, id, utcOn(2026, 11, 1)).Gone(); got != want {
			t.Errorf("%s: November itself says %v, want %v", id, got, want)
		}
		if line := lineOf(t, h, id, december); line.Previous == nil || line.Previous.Spent != want {
			t.Errorf("%s: December says that the month before spent %+v, want %v", id, line.Previous, want)
		}
		why, err := h.Budgets.Why(t.Context(), id, utcOn(2026, 12, 2))
		if err != nil {
			t.Fatal(err)
		}
		if len(why.Earlier) == 0 || why.Earlier[0].Spent != want {
			t.Errorf("%s: the earlier months say %+v, want %v", id, why.Earlier, want)
		}
		for _, row := range year.Budgets {
			if row.ID == id && row.Months[10].Spent != want {
				t.Errorf("%s: the year says %v for November, want %v", id, row.Months[10].Spent, want)
			}
		}
		for _, row := range proposal.Rows {
			if row.ID == id && (row.Spent == nil || *row.Spent != want) {
				t.Errorf("%s: the plan says %v for November, want %v", id, row.Spent, want)
			}
		}
	}
	// October spent nothing and put $100 aside; all budgets together have each amount once.
	if october, november := year.Months[9].Spent, year.Months[10].Spent; october != money.New(100_00, "USD") || november != money.New(1100_00, "USD") || year.Spent != money.New(1200_00, "USD") {
		t.Errorf("all budgets: %v in October, %v in November and %v in the year, want $100, $1,100 and $1,200", october, november, year.Spent)
	}
}

// In the month in which the yearly bill is paid only its part of that month is gone, in the year as on the page.
func TestThePaidYearlyBillIsGoneByMonths(t *testing.T) {
	h := goneHousehold(t, utcOn(2027, 6, 2).Add(12*time.Hour))
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "pay", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "may-ins", AccountID: "chk", CategoryID: "ins",
			Date: utcOn(2027, 5, 1), Desc: "Home Insurance", Payee: "Home Insurance", Amount: money.New(-1200_00, "USD")})
	}}); err != nil {
		t.Fatal(err)
	}
	year, err := h.Budgets.Year(t.Context(), 2027, "")
	if err != nil {
		t.Fatal(err)
	}
	want := money.New(100_00, "USD")
	if got := lineOf(t, h, "b-ins", utcOn(2027, 5, 1)).Gone(); got != want {
		t.Errorf("May says %v, want %v", got, want)
	}
	for _, row := range year.Budgets {
		if row.ID == "b-ins" && (row.Months[4].Spent != want || row.Months[4].Over || row.Spent != money.New(500_00, "USD") || row.Months[11].Expected != want) {
			t.Errorf("the year: May %+v, so far %v, December %+v, want $100 each month", row.Months[4], row.Spent, row.Months[11])
		}
	}
	if got := year.Months[4].Spent; got != want {
		t.Errorf("all budgets in May: %v, want %v", got, want)
	}
}
