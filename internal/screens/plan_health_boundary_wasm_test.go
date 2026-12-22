// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func planHealthBoundaryFixture(t *testing.T, accounts []domain.Account) *appstate.App {
	t.Helper()
	app := primaryAccountsGoalsApp(t)
	now := time.Now()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	dataset := store.Dataset{Settings: store.Settings{BaseCurrency: "USD"}, Accounts: accounts}
	for i := 1; i <= 3; i++ {
		date := month.AddDate(0, -i, 10)
		dataset.Transactions = append(dataset.Transactions,
			domain.Transaction{ID: date.Format("2006-01") + "-income", AccountID: "cash", Date: date, Amount: money.New(20_000, "USD")},
			domain.Transaction{ID: date.Format("2006-01") + "-expense", AccountID: "cash", Date: date, Amount: money.New(-10_000, "USD")},
		)
	}
	if err := app.Store().Load(dataset); err != nil {
		t.Fatal(err)
	}
	return app
}

func planHealthRenderHost(t *testing.T, node ui.Node) *render.Fixture {
	t.Helper()
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(previousCSS) })
	f := render.New(t)
	t.Cleanup(f.Cleanup)
	f.Render(node)
	return f
}

// A step is judged by the records it rests on (#399, #616). What a debt costs in a month says nothing
// about whether it is expensive; its balance and its interest rate do, and the plan says so when one of
// them cannot be read.
func TestPlanHealthBoundaryPlanHostKeepsFailedLiabilityFXNotAssessable(t *testing.T) {
	check := func(t *testing.T, change func(*domain.Account), wantTakeaway string) {
		t.Helper()
		card := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(10_000, "USD"), InterestRateAPR: domain.APR(9), MinPayment: money.New(1_000, "USD")}
		change(&card)
		app := planHealthBoundaryFixture(t, []domain.Account{
			{ID: "cash", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1_000, "USD")},
			card,
		})
		for key, value := range map[string]string{"plan.framework": "foo", "plan.q.match": "yes", "plan.q.deductible": "yes"} {
			if err := app.SetKV(key, value); err != nil {
				t.Fatal(err)
			}
		}
		f := planHealthRenderHost(t, ui.CreateElement(PlanScreen))
		current := byTestID(f, "div", "plan-current")
		if current == nil || !strings.Contains(current.Text(), "Pay off high-interest debt") {
			t.Fatalf("plan next move=%v; rendered=%s", current, f.Text())
		}
		if takeaway := byTestID(f, "p", "plan-takeaway"); takeaway == nil || !strings.Contains(takeaway.Text(), wantTakeaway) {
			t.Fatalf("plan takeaway=%v; want %q; rendered=%s", takeaway, wantTakeaway, f.Text())
		}
	}
	t.Run("known liability facts", func(t *testing.T) { check(t, func(*domain.Account) {}, "Knock out your expensive debt") })
	t.Run("liability minimum FX failure", func(t *testing.T) {
		check(t, func(card *domain.Account) { card.MinPayment.Currency = "EUR" }, "Knock out your expensive debt")
	})
	t.Run("liability balance failure", func(t *testing.T) {
		check(t, func(card *domain.Account) { card.OpeningBalance.Currency = "EUR" }, "The balance of Card can't be worked out")
	})
	t.Run("liability interest unknown", func(t *testing.T) {
		check(t, func(card *domain.Account) { card.InterestRateAPR = nil }, "Add the interest rate of Card")
	})
}

// Each answer rests on its own facts, and names what it leaves out (ADR 0002, rule 6): the interest
// rate of a card plays no part while cash covers the bill, and cash without an exchange rate is left out
// by name.
func TestPlanHealthBoundaryHealthHostKeepsResilienceSourcesIndependent(t *testing.T) {
	t.Run("known liquidity and card balance with unknown APR", func(t *testing.T) {
		planHealthBoundaryFixture(t, []domain.Account{
			{ID: "cash", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1_000, "USD")},
			{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(10_000, "USD"), CreditLimit: money.New(100_000, "USD")},
		})
		f := planHealthRenderHost(t, ui.CreateElement(HealthScreen))
		runway := byTestID(f, "p", "stress-runway")
		surprise := byTestID(f, "p", "stress-surprise")
		rate := byTestID(f, "p", "stress-rate")
		if runway == nil || !strings.Contains(runway.Text(), "cash buffer") || surprise == nil || !strings.Contains(surprise.Text(), "surprise leaves") || rate == nil || !strings.Contains(rate.Text(), "Rates +5 points would add") {
			t.Fatalf("unknown card APR obscured independent resilience facts: runway=%v surprise=%v rate=%v rendered=%s", runway, surprise, rate, f.Text())
		}
	})

	t.Run("a bill beyond the cash claims no interest with unknown APR", func(t *testing.T) {
		planHealthBoundaryFixture(t, []domain.Account{
			{ID: "cash", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(-26_000, "USD")},
			{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(10_000, "USD"), CreditLimit: money.New(100_000, "USD")},
		})
		f := planHealthRenderHost(t, ui.CreateElement(HealthScreen))
		surprise := byTestID(f, "p", "stress-surprise")
		if surprise == nil || !strings.Contains(surprise.Text(), "would leave you owing") || strings.Contains(surprise.Text(), "interest") {
			t.Fatalf("surprise=%v rendered=%s", surprise, f.Text())
		}
	})

	t.Run("liquidity FX failure leaves card balance known", func(t *testing.T) {
		planHealthBoundaryFixture(t, []domain.Account{
			{ID: "cash", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1_000, "USD")},
			{ID: "foreign-cash", Name: "Foreign checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OpeningBalance: money.New(5_000, "EUR")},
			{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(10_000, "USD"), CreditLimit: money.New(100_000, "USD"), InterestRateAPR: domain.APR(20)},
		})
		f := planHealthRenderHost(t, ui.CreateElement(HealthScreen))
		runway := byTestID(f, "p", "stress-runway")
		surprise := byTestID(f, "p", "stress-surprise")
		rate := byTestID(f, "p", "stress-rate")
		const without = "Amounts in EUR are left out"
		if runway == nil || !strings.Contains(runway.Text(), "cash buffer") || !strings.Contains(runway.Text(), without) || surprise == nil || !strings.Contains(surprise.Text(), without) ||
			rate == nil || !strings.Contains(rate.Text(), "Rates +5 points would add") || strings.Contains(rate.Text(), without) {
			t.Fatalf("liquidity FX failure contaminated card balance availability: runway=%v rate=%v rendered=%s", runway, rate, f.Text())
		}
	})

	t.Run("card FX failure leaves liquidity known", func(t *testing.T) {
		planHealthBoundaryFixture(t, []domain.Account{
			{ID: "cash", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1_000, "USD")},
			{ID: "card", Name: "Foreign card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "JPY", OpeningBalance: money.New(10_000, "JPY"), CreditLimit: money.New(100_000, "JPY"), InterestRateAPR: domain.APR(20)},
		})
		f := planHealthRenderHost(t, ui.CreateElement(HealthScreen))
		runway := byTestID(f, "p", "stress-runway")
		rate := byTestID(f, "p", "stress-rate")
		if runway == nil || !strings.Contains(runway.Text(), "cash buffer") || rate == nil || !strings.Contains(rate.Text(), "estimate is unavailable") {
			t.Fatalf("card FX failure contaminated known liquidity or concealed card unavailability: runway=%v rate=%v rendered=%s", runway, rate, f.Text())
		}
	})
}
