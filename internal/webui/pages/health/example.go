// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
//
// Its figures belong together: they follow the rules in internal/kernel/health.
func Example() health.API { return example{} }

type example struct{}

func (example) Page(context.Context) (health.Page, error) {
	return health.Page{
		Today: on(12, 22), CanEdit: true,
		Score: &health.Score{Points: 66, Band: health.Good, Gap: health.ReserveFactor},
		Bands: []health.BandRange{
			{Band: health.Excellent, From: 80, To: 100}, {Band: health.Good, From: 60, To: 79}, {Band: health.Fair, From: 40, To: 59},
			{Band: health.Weak, From: 25, To: 39}, {Band: health.Critical, From: 0, To: 24},
		},
		Factors: []health.Factor{
			{Kind: health.ReserveFactor, Points: 12, Of: 25, Percent: 48, GoodFrom: 60, Rating: health.Short},
			{Kind: health.KeptFactor, Points: 15, Of: 25, Percent: 60, GoodFrom: 100, Rating: health.Short},
			{Kind: health.CardsFactor, Points: 5, Of: 10, Percent: 53, GoodFrom: 70, Rating: health.Short},
			{Kind: health.WorthFactor, Points: 6, Of: 10, Percent: 55, GoodFrom: 80, Rating: health.Short},
			{Kind: health.BudgetsFactor, Points: 8, Of: 10, Percent: 80, GoodFrom: 100, Rating: health.Short},
			{Kind: health.PaymentsFactor, Points: 20, Of: 20, Percent: 100, GoodFrom: 50, Rating: health.OnTarget},
		},
		Kept: exampleKept(), Reserve: exampleReserve(), Payments: examplePayments(), Budgets: exampleBudgets(), Cards: exampleCards(),
		Worth: &health.Worth{Day: on(7, 1), Before: usd(182_000_00), Now: usd(187_642_00), Way: health.Up, Percent: 310, Short: some(3_458_00)},
		Months: []health.Month{
			{From: on(9, 1), To: on(9, 30), In: usd(4_050_00), Out: usd(3_640_00), Kept: usd(410_00)},
			{From: on(10, 1), To: on(10, 31), In: usd(3_950_00), Out: usd(3_380_00), Kept: usd(570_00)},
			{From: on(11, 1), To: on(11, 30), In: usd(4_000_00), Out: usd(3_540_00), Kept: usd(460_00)},
		},
		History: exampleHistory(), Change: health.Change{Way: health.Up, Points: 3},
		Shocks: exampleShocks(),
		Basis:  health.Basis{Income: usd(4_000_00), Spending: usd(3_520_00), Cash: usd(8_096_00), Owed: usd(2_185_00)},
	}, nil
}

func exampleKept() *health.Kept {
	from, to := on(9, 1), on(11, 30)
	return &health.Kept{
		Case: health.Keeps, In: usd(4_000_00), Out: usd(3_520_00), Left: usd(480_00), Percent: 1200, Short: some(320_00),
		Higher: []health.Habit{
			{CategoryID: "food", Name: "Groceries", Recent: usd(640_00), Usual: usd(480_00), From: from, To: to},
			{CategoryID: "school", Name: "School trips, music lessons and sports for the twins", Recent: usd(215_00), Usual: usd(140_00), From: from, To: to},
		},
		Bills: kernel.Total{Amount: usd(1_480_00)},
	}
}

func exampleReserve() *health.Reserve {
	return &health.Reserve{
		Cash: usd(8_096_00), Month: usd(3_520_00), Tenths: 23, Short: some(2_464_00),
		Accounts: []health.Item{item("rainy", "Rainy day savings", 4_200_00), item("joint", "Joint checking", 3_096_00), item("lisbon", "Savings in Lisbon", 800_00)},
	}
}

func examplePayments() *health.Payments {
	return &health.Payments{
		Case: health.Pays, Month: usd(560_00), Income: usd(4_000_00), Percent: 1400,
		Debts: []health.Debt{
			{Item: item("car", "Car loan", 420_00), Known: true}, {Item: item("visa", "Everyday Visa", 90_00), Known: true},
			{Item: item("travel", "Travel card", 50_00), Known: true}, {Item: item("family", "Loan from my sister", 0)},
		},
	}
}

func exampleBudgets() *health.Budgets {
	return &health.Budgets{
		Kept: 8, Count: 10, Month: on(12, 1),
		Over: []health.Item{item("trip", "Winter holidays with the whole family", 112_40), item("out", "Eating out", 38_00)},
	}
}

func exampleCards() *health.Cards {
	return &health.Cards{
		Owed: usd(2_100_00), Limits: usd(5_000_00), Percent: 4200, Short: some(600_00),
		Cards: []health.Card{
			{Item: item("visa", "Everyday Visa", 1_780_00), Limit: some(3_000_00)}, {Item: item("travel", "Travel card", 320_00), Limit: some(2_000_00)},
			{Item: item("store", "Furniture store card", 85_00)},
		},
	}
}

func exampleHistory() []health.Reading {
	var out []health.Reading
	for i, points := range []int{58, 58, 60, 61, 59, 60, 62, 61, 62, 64, 63} {
		out = append(out, health.Reading{Day: on(time.Month(i+2), 1).AddDate(0, 0, -1), Points: points})
	}
	return append(out, health.Reading{Day: on(12, 22), Points: 66})
}

func exampleShocks() []health.Shock {
	return []health.Shock{
		{Kind: health.PayCut, Standard: 1, Sizes: []health.Outcome{
			{Percent: 10, Case: health.Spares, Amount: usd(80_00)}, {Percent: 20, Case: health.Lasts, Tenths: 253},
			{Percent: 30, Case: health.Lasts, Tenths: 112}, {Percent: 50, Case: health.Lasts, Tenths: 53},
		}},
		{Kind: health.Bill, Standard: 1, Sizes: []health.Outcome{
			{Bill: usd(1_000_00), Case: health.Leaves, Amount: usd(7_096_00)}, {Bill: usd(2_000_00), Case: health.Leaves, Amount: usd(6_096_00)},
			{Bill: usd(4_000_00), Case: health.Leaves, Amount: usd(4_096_00)}, {Bill: usd(7_000_00), Case: health.Leaves, Amount: usd(1_096_00)},
		}},
		{Kind: health.Rates, Standard: 1, Sizes: []health.Outcome{
			{Percent: 3, Case: health.CostsMore, Amount: usd(5_46), Year: usd(65_55)}, {Percent: 5, Case: health.CostsMore, Amount: usd(9_10), Year: usd(109_25)},
			{Percent: 10, Case: health.CostsMore, Amount: usd(18_21), Year: usd(218_50)},
		}},
	}
}

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func some(cents int64) *money.Money { amount := usd(cents); return &amount }

func item(id, name string, cents int64) health.Item {
	return health.Item{ID: id, Name: name, Amount: usd(cents)}
}
