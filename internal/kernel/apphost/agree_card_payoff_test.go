// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What pays off a card leaves the account, though it is no spending. Every page that rests on the usual
// month counts it, once, and as the same amount: Planning, Health, Net worth, Allocate, Fix my finances,
// Studio and Goals. The household has $3,100 of cash, and $100 of its income is left after spending.
func TestWhatPaysOffACardIsTheSameOnEveryPage(t *testing.T) {
	usd := func(amount int64) money.Money { return money.New(amount, "USD") }
	every := func(amount int64) func(int) int64 { return func(int) int64 { return amount } }
	for _, tt := range []struct {
		name                string
		owed, buys, minimum int64
		pays                func(month int) int64
		bill                bool
		// off is what pays off the card in an average month, and asked the part of it that bills ask for.
		off, asked int64
	}{
		{name: "a bill for the card", owed: 1000_00, pays: every(50_00), bill: true, off: 50_00, asked: 50_00},
		{name: "a bill and a least payment are one", owed: 1000_00, pays: every(50_00), bill: true, minimum: 50_00, off: 50_00, asked: 50_00},
		{name: "by choice", owed: 1000_00, pays: every(50_00), off: 50_00},
		{name: "more than was bought", owed: 1000_00, buys: 200_00, pays: every(250_00), off: 50_00},
		{name: "in full, a month later", owed: 200_00, buys: 200_00, pays: every(200_00)},
		{name: "one payoff", owed: 1000_00, pays: func(month int) int64 {
			if month == 12 {
				return 1000_00
			}
			return 0
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
			spending, cash := 1000_00+tt.buys, int64(3_100_00)
			var entries []domain.Transaction
			add := func(id, account, other string, day time.Time, amount int64) {
				entries = append(entries, domain.Transaction{ID: id + day.Format(time.DateOnly), AccountID: account, TransferAccountID: other, Date: day, Amount: usd(amount), Cleared: true})
				if account == "checking" {
					cash -= amount
				}
			}
			for month := range 14 { // January 2025 to February 2026
				on := func(day int) time.Time {
					return time.Date(2025, time.January+time.Month(month), day, 0, 0, 0, 0, time.UTC)
				}
				add("pay", "checking", "", on(1), spending+100_00)
				add("rent", "checking", "", on(2), -1000_00)
				if paid := tt.pays(month); paid > 0 {
					add("off", "checking", "card", on(20), -paid)
					add("in", "card", "checking", on(20), paid)
				}
				if tt.buys > 0 {
					add("food", "card", "", on(25), -tt.buys)
				}
			}
			kerneltest.Seed(t, f, kernel.Accounts,
				domain.Account{ID: "pension", Name: "Pension", Type: domain.TypeRetirement, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(10_000_00)},
				domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: usd(cash)},
				domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
					OwnerID: domain.GroupOwnerID, OpeningBalance: usd(-tt.owed), MinPayment: usd(tt.minimum), DueDayOfMonth: 20})
			kerneltest.Seed(t, f, kernel.Transactions, entries...)
			if tt.bill {
				kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Card", Amount: usd(-50_00), Cadence: domain.CadenceMonthly,
					NextDue: utcOn(2026, 3, 20), AccountID: "checking", PaysAccountID: "card"})
			}
			ctx, k := t.Context(), f.Kernel
			cost := spending + tt.off
			tenths := 3_100_00 * 10 / cost
			same := func(page string, got, want int64) {
				t.Helper()
				if got != want {
					t.Errorf("%s says %d, by hand it is %d", page, got, want)
				}
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			amount := func(m *money.Money) int64 {
				if m == nil {
					return 0
				}
				return m.Amount
			}

			buy, err := planning.New(k).Purchase(ctx, planning.PurchaseTry{Price: "2000"})
			must(err)
			if buy.Pace == nil {
				t.Fatalf("Planning has no usual month: %+v", buy)
			}
			same("Planning, what debts take", amount(buy.Pace.Debts), tt.off)
			same("Planning, kept in a month", buy.Pace.Kept.Amount, 100_00-tt.off)
			later, err := planning.New(k).Retirement(ctx, nil)
			must(err)
			same("Planning, kept in a year", amount(later.KeptYear), 12*(100_00-tt.off))

			score, err := health.New(k).Page(ctx)
			must(err)
			if score.Reserve == nil || score.Kept == nil {
				t.Fatalf("Health says nothing: %+v", score)
			}
			same("Health, a month", score.Reserve.Month.Amount, cost)
			same("Health, how long cash lasts", score.Reserve.Tenths, tenths)
			same("Health, paid to debts", amount(score.Kept.Debts), tt.off)
			same("Health, kept", score.Kept.Left.Amount, 100_00)
			same("Health, if something goes wrong", score.Basis.Spending.Amount, cost)

			worth, err := networth.New(k).Page(ctx, networth.View{})
			must(err)
			same("Net worth, a month", worth.Reserve.Spending.Amount.Amount, cost)
			same("Net worth, how long cash lasts", worth.Reserve.Tenths, tenths)

			plan, err := fixplan.New(k).Page(ctx)
			must(err)
			i := slices.IndexFunc(plan.Steps, func(s fixplan.Step) bool { return s.Kind == fixplan.Reserve })
			if i < 0 || plan.Steps[i].Savings == nil {
				t.Fatalf("Fix my finances has no step for a reserve: %+v", plan.Steps)
			}
			same("Fix my finances, a month", plan.Steps[i].Savings.Month.Amount, cost)
			same("Fix my finances, how long cash lasts", plan.Steps[i].Savings.Tenths, tenths)

			rules, err := allocation.New(k).Rules(ctx)
			must(err)
			if low := rules.Fits != nil && rules.Fits.MixID == allocation.MixSafety; low != (tenths < 30) {
				t.Errorf("the cash lasts %d tenths of a month, and Allocate advises %+v", tenths, rules.Fits)
			}

			figure, err := studio.New(k, studio.Deeds{}).Figure(ctx, "typical_cost")
			must(err)
			if figure.Value == nil {
				t.Fatalf("Studio says nothing: %+v", figure)
			}
			same("Studio, a month", figure.Value.Money.Amount, cost)

			// $200 a month is more than what is left. What no bill asks for was a choice, and can go to a goal.
			each := usd(200_00)
			target := usd(5_000_00)
			tried, err := goals.New(k).Outcome(ctx, goals.OutcomeAsk{Draft: &goals.Draft{ID: "trip", Name: "Trip", Measure: goals.Money, Currency: "USD", Target: &target, Monthly: &each, OwnerID: goals.Shared}})
			must(err)
			same("Goals, more than is left", amount(tried.TooMuch), 100_00+tt.asked)
		})
	}
}
