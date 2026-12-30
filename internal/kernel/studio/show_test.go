// SPDX-License-Identifier: MIT

package studio_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A budget is in the list from the month it begins, as on the Budgets page, and measured from its first day.
// One of April 1st and one of the week from March 22nd were listed on March 18th with a limit of zero.
func TestABudgetIsInTheListFromTheMonthItBegins(t *testing.T) {
	h := household(t)
	for _, b := range []domain.Budget{{ID: "soon", Period: domain.PeriodWeekly, EffectiveFrom: day(time.March, 22)}, {ID: "next", Period: domain.PeriodMonthly, EffectiveFrom: day(time.April, 1)}} {
		b.Name, b.CategoryID, b.OwnerID, b.Limit = b.ID, "house", "ann", usd(50_000)
		kerneltest.Seed(t, h.Fixture, kernel.Budgets, b)
	}
	if got := text(h.show(t, list(studio.List{Of: studio.Budgets, CategoryID: "house"}))); !strings.Contains(got, "soon 0.00 of 500.00") || strings.Contains(got, "next") {
		t.Errorf("in March: %s", got)
	}
	h.Clock.Set(day(time.April, 2))
	if got := text(h.show(t, list(studio.List{Of: studio.Budgets, CategoryID: "house"}))); !strings.Contains(got, "soon 0.00 of 500.00") || !strings.Contains(got, "next 0.00 of 500.00") {
		t.Errorf("in April: %s", got)
	}
}

func TestWhatTilesShow(t *testing.T) {
	h := household(t)
	full := func(l studio.Line) studio.Draft {
		d := figure()
		d.Lines = []studio.Line{l}
		return d
	}
	over := func(d studio.Draft, time studio.Time) studio.Draft {
		d.Time = time
		return d
	}
	file := func(kind studio.Kind, id string) studio.Draft {
		return studio.Draft{ID: "us:t", Kind: kind, File: studio.File{ID: id, Describe: "At sea"}}
	}
	for _, c := range []struct {
		draft studio.Draft
		want  string
	}{
		{figure("income"), "3000.00"},
		{figure("income", "expense"), "3000.00; 1125.00; without CHF"},
		{figure("savings_rate"), "62.50%; without CHF"},
		{figure("income > expense"), "true; without CHF"},
		{figure("month"), "2026-03"},
		{figure("transactions"), "#8.00"},
		{over(figure("income"), studio.LastMonth), "1000.00"},
		{over(figure("income"), studio.ThisYear), "4000.00"},
		{over(figure("expense"), studio.ThisMonth), "1125.00; without CHF"},
		{full(studio.Line{Formula: "expense", Target: "income", Below: "of {{income}} and {{gone}}", Compare: true}), "1125.00 (of 3000.00 and !gone) of 3000.00 37% before 200.00 change 925.00; without CHF"},
		{full(studio.Line{Formula: "expense", Target: "2000"}), "1125.00 of 2000.00 56%; without CHF"},
		{full(studio.Line{Formula: "expense", Target: "transactions"}), "trouble formula; studio.problem.mixed"},
		{full(studio.Line{Formula: "income", Target: "0"}), "3000.00"},
		{full(studio.Line{Formula: "savings_rate", Compare: true}), "62.50% before 80.00% change -17.50%; without CHF"},
		{full(studio.Line{Formula: "month", Compare: true}), "2026-03"},
		{figure(""), "waiting"},
		{figure(), "waiting"},
		{figure("gone + 1"), "trouble figure; studio.problem.unknown"},
		{figure("income +"), "trouble formula; studio.problem.formula"},
		{figure("1 / 0"), "trouble formula; studio.problem.zero"},
		{figure("income + transactions"), "trouble formula; studio.problem.mixed"},
		{figure("99999999999999999999 * 1"), "trouble formula; studio.problem.noValue"},
		{list(studio.List{Of: studio.Transactions}), "Zug -10.00; Cafe -25.00; Market -100.00; Landlord -1000.00; Work 3000.00"},
		{list(studio.List{Of: studio.Transactions, Rows: 2, Order: studio.Oldest}), "Work 3000.00; Landlord -1000.00; +3"},
		{list(studio.List{Of: studio.Transactions, Order: studio.Largest, Rows: 10}), "Work 3000.00; Landlord -1000.00; Market -100.00; Cafe -25.00; Zug -10.00; without CHF"},
		{over(list(studio.List{Of: studio.Transactions, Rows: 10}), studio.AnyTime), "Zug -10.00; Cafe -25.00; Market -100.00; Landlord -1000.00; Work 3000.00; Market -200.00; Work 1000.00"},
		{list(studio.List{Of: studio.Transactions, Only: studio.Spent}), "Zug -10.00; Cafe -25.00; Market -100.00; Landlord -1000.00"},
		{list(studio.List{Of: studio.Transactions, Only: studio.Earned}), "Work 3000.00"},
		{list(studio.List{Of: studio.Goals, Only: studio.Earned}), text(h.show(t, list(studio.List{Of: studio.Goals})))},
		{list(studio.List{Of: studio.Transactions, CategoryID: "food"}), "Zug -10.00; Cafe -25.00; Market -40.00"},
		{list(studio.List{Of: studio.Transactions, MemberID: "ben"}), "Zug -10.00; Cafe -25.00; Market -60.00"},
		{list(studio.List{Of: studio.Transactions, Tag: "trip"}), "Market -100.00"},
		{list(studio.List{Of: studio.Transactions, AccountID: "card"}), "Cafe -25.00"},
		{list(studio.List{Of: studio.Accounts}), "Abroad 40.00; Bank 3700.00; Card -25.00"},
		{list(studio.List{Of: studio.Accounts, Order: studio.ByName}), "Abroad 40.00; Bank 3700.00; Card -25.00"},
		{list(studio.List{Of: studio.Accounts, Order: studio.Largest, MemberID: "ben"}), "Abroad 40.00; without CHF"},
		{list(studio.List{Of: studio.Budgets}), "House 1060.00 of 2000.00 53%; without CHF"},
		{list(studio.List{Of: studio.Budgets, CategoryID: "house"}), "House 1060.00 of 2000.00 53%"},
		{list(studio.List{Of: studio.Goals}), "Car 250.00 of 1000.00 25%"},
		{list(studio.List{Of: studio.Goals, MemberID: "ben"}), "empty"},
		{list(studio.List{Of: studio.Bills}), "Power 80.00"},
		{list(studio.List{Of: studio.Bills, AccountID: "card"}), "empty"},
		{list(studio.List{Of: studio.Tasks}), "Call the bank; Attic"},
		{list(studio.List{Of: studio.Tasks, MemberID: "ann"}), "Call the bank"},
		{list(studio.List{Of: studio.Categories}), "House 1060.00; Food 65.00; without CHF"},
		{list(studio.List{Of: studio.Categories, MemberID: "ben"}), "House 60.00; Food 25.00; without CHF"},
		{list(studio.List{}), "waiting"},
		{list(studio.List{Of: studio.Transactions, AccountID: "gone"}), "trouble record"},
		{list(studio.List{Of: studio.Budgets, CategoryID: "gone"}), "trouble record"},
		{list(studio.List{Of: studio.Tasks, MemberID: "gone"}), "trouble record"},
		{chart(studio.ChartOf{Over: studio.NetWorth, Months: 6}), "02-28 1800.00; 03-18 3675.00; rose 02-28 1800.00 to 03-18 3675.00; by 1875.00; without CHF"},
		{chart(studio.ChartOf{Over: studio.Flow, Months: 2}), "02-28 1000.00/200.00; 03-18 3000.00/1125.00; kept 2675.00; without CHF"},
		{chart(studio.ChartOf{Over: studio.Spending, Months: 2}), "02-28 200.00; 03-18 1125.00; highest 1125.00; without CHF"},
		{chart(studio.ChartOf{Over: studio.Spending, Months: 2, CategoryID: "food"}), "02-28 200.00; 03-18 65.00; highest 200.00; without CHF"},
		{chart(studio.ChartOf{Over: studio.Spending, Months: 2, Tag: "trip"}), "02-28 0.00; 03-18 100.00; highest 100.00"},
		{chart(studio.ChartOf{Over: studio.Spending, Months: 2, FieldKey: "shop", FieldValue: "north"}), "02-28 0.00; 03-18 100.00; highest 100.00"},
		{chart(studio.ChartOf{Over: studio.Spending, FieldKey: "shop"}), "waiting"},
		{chart(studio.ChartOf{Over: studio.Spending, CategoryID: "gone"}), "trouble record"},
		{chart(studio.ChartOf{Over: studio.Spending, Tag: "nothing"}), "empty"},
		{chart(studio.ChartOf{Over: studio.Income, Months: 2, CategoryID: "pay"}), "02-28 1000.00; 03-18 3000.00; highest 3000.00"},
		{chart(studio.ChartOf{Over: studio.Income, Months: 2, CategoryID: "food"}), "empty"},
		{chart(studio.ChartOf{Over: studio.Left, Months: 3}), "02-28 800.00; 03-18 1875.00; without CHF"},
		{chart(studio.ChartOf{Over: studio.Left, Months: 3, CategoryID: "food"}), "02-28 -200.00; 03-18 -65.00; without CHF"},
		{chart(studio.ChartOf{Over: studio.Left, Months: 2, Tag: "trip"}), "02-28 0.00; 03-18 -100.00"},
		{chart(studio.ChartOf{Over: studio.Left, FieldKey: "shop"}), "waiting"},
		{chart(studio.ChartOf{Over: studio.Shares}), "House 1060.00 9422; Food 65.00 578; leads House94.22%; without CHF"},
		{chart(studio.ChartOf{Over: studio.OfFigure, Formula: "income", Months: 2}), "02-28 1000.00; 03-18 3000.00"},
		{chart(studio.ChartOf{Over: studio.OfFigure, Formula: "savings_rate", Months: 3}), "02-28 80.00%; 03-18 62.50%; without CHF"},
		{chart(studio.ChartOf{Over: studio.OfFigure, Formula: "100 / income", Months: 3}), "02-28 #0.10; 03-18 #0.03"},
		{chart(studio.ChartOf{Over: studio.OfFigure, Formula: "gone"}), "trouble figure; studio.problem.unknown"},
		{chart(studio.ChartOf{Over: studio.OfFigure, Formula: "month"}), "trouble formula; studio.problem.formula"},
		{chart(studio.ChartOf{Over: studio.OfFigure, Formula: "income > 5", Months: 2}), "trouble formula; studio.problem.formula"},
		{chart(studio.ChartOf{Over: studio.OfFigure}), "waiting"},
		{chart(studio.ChartOf{}), "waiting"},
		{note("# Plan\n\nWe have {{income}} and\nspend {{expense}}. {{gone}}\n- See [Reports](/reports)\n* or [this](javascript:x)\n"), "heading: Plan; paragraph: We have 3000.00 and\nspend 1125.00. !gone; entry: See <Reports /reports>; entry: or [this](javascript:x); without CHF"},
		{note("> Save **first**,\n> *then* spend\nor 2 * 3 * 4 **not\n\n**{{income}} in *all* [here](/reports)**\n>"), "quote: Save +first+,\n/then/ spend; paragraph: or 2 * 3 * 4 **not; paragraph: +3000.00++ in ++/+all+/++ ++<here /reports>+"},
		{note(" "), "waiting"},
		{file(studio.Picture, "photo"), "file Beach [] [] [] 0"},
		{file(studio.Table, "sheet"), "file Prices [Thing Price] [false true] [[Tea $2.50] [Cake ]] 2"},
		{file(studio.Table, "raw"), "file raw [a b] [true false] [[1 x]] 1"},
		{file(studio.Table, "photo"), "trouble record"},
		{file(studio.Picture, "gone"), "trouble record"},
		{file(studio.Picture, ""), "waiting"},
	} {
		if got := text(h.show(t, c.draft)); got != c.want {
			t.Errorf("%+v\n shows %s\nwant %s", c.draft, got, c.want)
		}
	}
}

// TestChartsOfFinishedMonths checks the sentence of charts that compare months. The household here has
// records since the middle of October, so October itself is no measure.
func TestChartsOfFinishedMonths(t *testing.T) {
	h := household(t)
	entry := func(id string, year int, month time.Month, on int, category string, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "bank", CategoryID: category, Date: time.Date(year, month, on, 0, 0, 0, 0, time.UTC), Amount: usd(amount)}
	}
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "side", Name: "Side jobs", Kind: domain.KindIncome})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		entry("oct", 2025, time.October, 15, "pay", 900_000), entry("nov", 2025, time.November, 3, "pay", 50_000), entry("nov2", 2025, time.November, 9, "side", 67_000),
		entry("dec", 2025, time.December, 3, "pay", 60_000), entry("jan", 2026, time.January, 3, "pay", 70_000))
	chart := func(c studio.ChartOf) studio.Draft {
		c.Months = 12
		return studio.Draft{ID: "us:t", Kind: studio.Chart, Chart: c}
	}
	for _, c := range []struct {
		draft studio.Draft
		want  string
	}{
		{chart(studio.ChartOf{Over: studio.Left, CategoryID: "pay"}), "rose 11-30 500.00 to 02-28 1000.00; by 500.00"},
		{chart(studio.ChartOf{Over: studio.OfFigure, Formula: "income"}), "fell 11-30 1170.00 to 02-28 1000.00; by 170.00"},
		// It came once. The last month without it is no fall.
		{chart(studio.ChartOf{Over: studio.Left, CategoryID: "side"}), "highest 670.00"},
		// Nothing was above zero.
		{chart(studio.ChartOf{Over: studio.Left, CategoryID: "food"}), "without CHF"},
		{chart(studio.ChartOf{Over: studio.NetWorth}), "rose 10-31 10000.00 to 03-18 15145.00; by 5145.00; without CHF"},
	} {
		got := text(h.show(t, c.draft))
		if !strings.HasPrefix(got, "10-31 ") || !strings.HasSuffix(got, c.want) || strings.Contains(got, "highest") != strings.HasPrefix(c.want, "highest") {
			t.Errorf("%+v\n shows %s\nwant %s", c.draft.Chart, got, c.want)
		}
	}
}

func TestWhoIsLooking(t *testing.T) {
	h := household(t)
	view := studio.View{From: day(time.March, 12), To: day(time.March, 1), MemberID: "ben"}
	period := studio.Link{MemberID: "ben", From: day(time.March, 1), To: day(time.March, 12)}
	reports, records := period, period
	reports.Reports, records.Of = true, studio.Transactions
	months := reports
	months.From, months.To = day(time.February, 1), day(time.March, 18)
	// Reports cannot be about one category, so a chart of one leads to its transactions.
	food := months
	food.Reports, food.Of, food.CategoryID = false, studio.Transactions, "food"
	for _, c := range []struct {
		draft studio.Draft
		want  string
		link  studio.Link
	}{
		{figure("expense"), "85.00", reports},
		{list(studio.List{Of: studio.Transactions}), "Cafe -25.00; Market -60.00", records},
		{chart(studio.ChartOf{Over: studio.Shares}), "House 60.00 7059; Food 25.00 2941; leads House70.59%", reports},
		{chart(studio.ChartOf{Over: studio.Flow, Months: 2}), "02-28 0.00/0.00; 03-18 0.00/85.00; overspent 85.00; without CHF", months},
		{chart(studio.ChartOf{Over: studio.Spending, CategoryID: "food", Months: 2}), "02-28 0.00; 03-18 25.00; highest 25.00; without CHF", food},
		{chart(studio.ChartOf{Over: studio.NetWorth, Months: 2}), "03-18 -25.00; without CHF", studio.Link{Worth: true, MemberID: "ben"}},
	} {
		shown, err := h.Preview(t.Context(), c.draft, view)
		if err != nil {
			t.Fatal(err)
		}
		if got := text(shown); got != c.want || shown.Link != c.link {
			t.Errorf("%s: %s %+v\nwant %s %+v", c.draft.Kind, got, shown.Link, c.want, c.link)
		}
	}
	if _, err := h.Preview(t.Context(), figure("income"), studio.View{MemberID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a member who does not exist: %v", err)
	}
}

// Reports says what came in and went out. A figure about what is there leads to a page that says so.
func TestAFigureLeadsToThePageThatHasIt(t *testing.T) {
	h := household(t)
	for figureName, want := range map[string]studio.Link{
		"networth_cash": {Worth: true}, "networth_liquid_pct": {Worth: true}, "assets": {Worth: true},
		"liquid_cash": {Of: studio.Accounts}, "safe_to_spend": {Of: studio.Accounts}, "idle_cash": {Of: studio.Accounts},
		"expense": {Reports: true, From: day(time.March, 1), To: day(time.March, 18)},
	} {
		shown, err := h.Preview(t.Context(), figure(figureName), studio.View{})
		if err != nil {
			t.Fatal(err)
		}
		if shown.Link != want {
			t.Errorf("%s leads to %+v, want %+v", figureName, shown.Link, want)
		}
	}
}

// TestARowNamesWhatItsFigureLeavesOut checks that a sum without one of its currencies is told from one
// that is complete, also when both stand on the same tile.
func TestARowNamesWhatItsFigureLeavesOut(t *testing.T) {
	h := household(t)
	h.add(t, figure("income", "expense"))
	row, lines := h.page(t).Tiles[0], h.saved(t, "us:t").Lines
	if len(row.Missing) > 0 || len(lines[0].Missing) > 0 || !slices.Equal(lines[1].Missing, []string{"CHF"}) {
		t.Errorf("the row leaves out %v, its lines %+v", row.Missing, lines)
	}
	if err := h.edit(t, "us:t", func(e *studio.Edit) { e.Lines = e.Lines[1:] }); err != nil {
		t.Fatal(err)
	}
	if row := h.page(t).Tiles[0]; !slices.Equal(row.Missing, []string{"CHF"}) {
		t.Errorf("the row of the costs leaves out %v", row.Missing)
	}
}

func TestGoalsListCountsMoneySetAside(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Goals,
		domain.Goal{
			ID: "baby", Name: "Baby fund", TargetAmount: usd(1_200_000), CurrentAmount: usd(320_000),
			Allocations: []domain.GoalAllocation{{AccountID: "bank", Amount: usd(500_000)}},
		},
		domain.Goal{
			ID: "rainy", Name: "Rainy day", TargetAmount: usd(100_000), CurrentAmount: usd(0),
			Allocations: []domain.GoalAllocation{{AccountID: "bank", Amount: usd(40_000)}},
		},
		domain.Goal{
			ID: "pass", Name: "Renew passport", Kind: domain.GoalKindMilestone, DoneAt: day(time.March, 1),
		},
	)
	got := text(h.show(t, list(studio.List{Of: studio.Goals})))
	for _, want := range []string{"Baby fund 8200.00 of 12000.00 68%", "Rainy day 400.00 of 1000.00 40%", "Renew passport"} {
		if !strings.Contains(got, want) {
			t.Errorf("goals list = %q, want %q", got, want)
		}
	}
}

func TestGoalsListWorksOutDebtGoalFromLoan(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{
		ID: "car", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-1_000_00),
		InterestRateAPR: domain.APR(6), BalanceAsOf: day(time.March, 1),
	})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, domain.Transaction{
		ID: "pay-car", AccountID: "car", Date: day(time.March, 10), Amount: usd(250_00),
	})
	kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{
		ID: "payoff", Name: "Pay off car", AccountID: "car",
		TargetAmount: usd(1_000_00), CurrentAmount: usd(10_00), CreatedAt: day(time.March, 1),
	})
	got := text(h.show(t, list(studio.List{Of: studio.Goals})))
	if !strings.Contains(got, "Pay off car 250.00 of 1000.00 25%") {
		t.Errorf("goals list = %q, want Pay off car 250.00 of 1000.00 25%%", got)
	}
}

// The list of budgets and their figures count a car loan that was paid by transfer, as the Budgets page does.
func TestBudgetsCountBillsPaidByTransfer(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, domain.Account{ID: "loan", Name: "Loan", OwnerID: "ann", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-900_000)})
	kerneltest.Seed(t, h.Fixture, kernel.Recurring, domain.Recurring{ID: "loan", Label: "Car loan", Amount: usd(-110_000), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 15), AccountID: "bank", CategoryID: "house"})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "out", AccountID: "bank", TransferAccountID: "loan", Desc: "Car loan", Date: day(time.March, 15), Amount: usd(-110_000)},
		domain.Transaction{ID: "in", AccountID: "loan", TransferAccountID: "bank", Desc: "Car loan", Date: day(time.March, 15), Amount: usd(110_000)})
	for _, c := range []struct {
		draft studio.Draft
		want  string
	}{
		{list(studio.List{Of: studio.Budgets, CategoryID: "house"}), "House 2160.00 of 2000.00 108%"},
		{figure("budget_house_over"), "160.00"},
	} {
		if got := text(h.show(t, c.draft)); got != c.want {
			t.Errorf("%+v\n shows %s\nwant %s", c.draft, got, c.want)
		}
	}
}

// A list about somebody or something sorts by the part of a payment that fits, shows it, and says what
// the whole payment was.
func TestAListSortsByThePartThatFits(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "club", AccountID: "bank", Payee: "Club", Date: day(time.March, 15), Amount: usd(-28_891),
			Splits: []domain.CategorySplit{{CategoryID: "out", Amount: usd(-28_391), MemberID: "ann"}, {CategoryID: "food", Amount: usd(-500), MemberID: "ben"}}},
		domain.Transaction{ID: "abroad-split", AccountID: "abroad", Payee: "Markt", Date: day(time.March, 16), Amount: money.New(-900, "CHF"),
			Splits: []domain.CategorySplit{{CategoryID: "house", Amount: money.New(-600, "CHF")}, {CategoryID: "food", Amount: money.New(-300, "CHF")}}})
	largest := func(l studio.List) studio.Draft {
		l.Of, l.Order, l.Only, l.Rows = studio.Transactions, studio.Largest, studio.Spent, 10
		return list(l)
	}
	for _, c := range []struct {
		draft studio.Draft
		want  string
	}{
		{largest(studio.List{MemberID: "ben"}), "Market -60.00; Cafe -25.00; Club -5.00; Markt -9.00; Zug -10.00; without CHF"},
		{largest(studio.List{CategoryID: "food"}), "Club -288.91; Market -40.00; Cafe -25.00; Markt -3.00; Zug -10.00; without CHF"},
		{largest(studio.List{CategoryID: "house"}), "Landlord -1000.00; Market -60.00; Markt -6.00; without CHF"},
	} {
		if got := text(h.show(t, c.draft)); got != c.want {
			t.Errorf("%+v\n shows %s\nwant %s", c.draft.List, got, c.want)
		}
	}
	rows := h.show(t, largest(studio.List{CategoryID: "house"})).Rows
	if rows[0].Whole != nil || rows[1].Whole == nil || *rows[1].Whole != usd(-10_000) || rows[1].About != "House" || *rows[2].Whole != money.New(-900, "CHF") {
		t.Errorf("whole payments: %+v", rows)
	}
}
