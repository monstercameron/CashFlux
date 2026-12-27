// SPDX-License-Identifier: MIT

package debt_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTryingViewAndFallbackParsing(t *testing.T) {
	_, api := household(t, visa(), store())
	got := page(t, api, debt.View{Extra: "100", By: debt.ByBalance})
	if !got.Trying || got.Plan == nil || got.Plan.Edit.By != debt.ByBalance || got.Plan.Edit.Extra != usd(100_00) {
		t.Fatalf("trying view = %+v", got)
	}
	// Invalid extra values fall back to the saved extra instead of failing.
	for _, bad := range []string{"not-a-number", "-10", "99999999999999"} {
		fb := page(t, api, debt.View{Extra: bad})
		if fb.Trying {
			t.Errorf("bad extra %q marked Trying=true", bad)
		}
	}
}

func TestAnswerEdgeCasesAndUnplannedStates(t *testing.T) {
	// Single debt whose minimum does not cover monthly interest -> Never with Debt named.
	_, api := household(t, owes("grows", 1000_00, 24, 10_00, 0))
	got := page(t, api, debt.View{})
	if got.Answer.Case != debt.Never || got.Answer.Debt != "The grows" || !got.Answer.Needed.IsPositive() {
		t.Fatalf("never single debt = %+v", got.Answer)
	}

	// Multiple debts with zero extra and no payoff beyond minimums -> Minimums case.
	_, api = household(t, visa(), store())
	got = page(t, api, debt.View{})
	if got.Answer.Case != debt.Minimums {
		t.Fatalf("zero extra two debts = %+v, want Minimums", got.Answer.Case)
	}

	// Single unplanned debt missing only minimum -> NeedsMinimum.
	noMin := with(visa(), func(a *domain.Account) { a.MinPayment = usd(0) })
	_, api = household(t, noMin)
	got = page(t, api, debt.View{})
	if got.Answer.Case != debt.NeedsMinimum || got.Answer.Debt != "The visa" {
		t.Fatalf("needs minimum = %+v", got.Answer)
	}

	// Only mortgage / excluded debts -> NonePlanned with Owed total.
	home := with(owes("home", 150000_00, 6, 1000_00, 1), func(a *domain.Account) { a.Type = domain.TypeMortgage })
	_, api = household(t, home)
	got = page(t, api, debt.View{})
	if got.Answer.Case != debt.NonePlanned || got.Answer.Owed.Amount != usd(150000_00) {
		t.Fatalf("none planned = %+v", got.Answer)
	}

	// Multiple missing details + missing FX -> NeedsDetails and concerns truncated to 3.
	noRate := with(owes("r1", 500_00, 10, 25_00, 1), func(a *domain.Account) { a.InterestRateAPR = nil })
	noMin2 := with(owes("m1", 400_00, 10, 0, 1), func(a *domain.Account) { a.MinPayment = usd(0) })
	noFX := with(owes("fx1", 300_00, 10, 20_00, 1), func(a *domain.Account) {
		a.Currency = "CHF"
		a.OpeningBalance = money.New(-300_00, "CHF")
		a.MinPayment = money.New(20_00, "CHF")
	})
	grows := owes("g1", 1000_00, 24, 10_00, 1)
	_, api = household(t, grows, noRate, noMin2, noFX)
	got = page(t, api, debt.View{})
	if len(got.Concerns) != 3 {
		t.Fatalf("concerns len = %d, want capped at 3: %+v", len(got.Concerns), got.Concerns)
	}
}

func TestTrendWaysAndCombineWorksheets(t *testing.T) {
	// Debt balance that went UP over the past year -> Trend.Way == More.
	f, api := household(t, owes("up", 1000_00, 12, 100_00, 10))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "spend-early", AccountID: "up", Date: on(2026, 1, 15), Amount: usd(-50_00), Desc: "Early"},
		domain.Transaction{ID: "spend", AccountID: "up", Date: on(2026, 4, 15), Amount: usd(-300_00), Desc: "Charge"})
	got := page(t, api, debt.View{})
	if got.Trend.Way != debt.More || got.Trend.Amount != usd(300_00) {
		t.Fatalf("rising trend = %+v, want Way=More $300", got.Trend)
	}

	// Debt balance that went DOWN over the past year -> Trend.Way == Less.
	f2, api2 := household(t, owes("down", 1000_00, 12, 100_00, 10))
	kerneltest.Seed(t, f2, kernel.Transactions,
		domain.Transaction{ID: "pay-early", AccountID: "down", Date: on(2026, 1, 15), Amount: usd(50_00), Desc: "Early"},
		domain.Transaction{ID: "pay", AccountID: "down", Date: on(2026, 4, 15), Amount: usd(200_00), Desc: "Payment"})
	got2 := page(t, api2, debt.View{})
	if got2.Trend.Way != debt.Less || got2.Trend.Amount != usd(200_00) {
		t.Fatalf("falling trend = %+v, want Way=Less $200", got2.Trend)
	}

	// Combine worksheet: incomplete, validation errors, more-expensive/shorter, and non-ending saved plan.
	_, api3 := household(t, visa(), store())
	notReady, err := api3.Combine(t.Context(), debt.Offer{AccountIDs: []string{"visa"}, Rate: percent(t, 10), Count: ptr(12)})
	if err != nil || notReady.Ready {
		t.Fatalf("single account combine = %+v, %v", notReady, err)
	}
	if _, err := api3.Combine(t.Context(), debt.Offer{
		AccountIDs: []string{"visa", "store"}, Rate: percent(t, -1), Count: ptr(0), Fee: ptr(money.New(-5, "USD")),
	}); err == nil {
		t.Fatal("expected validation error for bad combine offer")
	}
	// Expensive consolidation with high rate + origination fee -> Cost=More, Above>0 on short term.
	costly, err := api3.Combine(t.Context(), debt.Offer{
		AccountIDs: []string{"visa", "store"}, Rate: percent(t, 30), Count: ptr(6), Fee: ptr(usd(200_00)),
	})
	if err != nil || !costly.Ready || costly.Cost != debt.More || costly.Time != debt.Less || !costly.Above.IsPositive() {
		t.Fatalf("costly combine = %+v, err=%v", costly, err)
	}
	// Low-rate consolidation -> Cost=Less.
	longer, err := api3.Combine(t.Context(), debt.Offer{
		AccountIDs: []string{"visa", "store"}, Rate: percent(t, 4), Count: ptr(60), Fee: ptr(usd(0)),
	})
	if err != nil || !longer.Ready || longer.Cost != debt.Less {
		t.Fatalf("low-rate combine = %+v, err=%v", longer, err)
	}
	// Saved plan never ends -> compare returns early with SavedEnds=false.
	_, apiNever := household(t, owes("g1", 1000_00, 24, 10_00, 5), owes("g2", 1000_00, 24, 10_00, 10))
	rescued, err := apiNever.Combine(t.Context(), debt.Offer{
		AccountIDs: []string{"g1", "g2"}, Rate: percent(t, 10), Count: ptr(24),
	})
	if err != nil || !rescued.Ready || rescued.SavedEnds || !rescued.Ends {
		t.Fatalf("rescue combine = %+v, err=%v", rescued, err)
	}
}

func TestEstimateAndOldPageExcludedAssets(t *testing.T) {
	_, api := household(t, visa())
	// Incomplete estimate -> Ready=false.
	est, err := api.Estimate(t.Context(), debt.Single{Owed: ptr(usd(1000_00))})
	if err != nil || est.Ready {
		t.Fatalf("incomplete estimate = %+v, %v", est, err)
	}
	// Non-clearing estimate -> Ready=true, Ends=false.
	est, err = api.Estimate(t.Context(), debt.Single{Owed: ptr(usd(1000_00)), Rate: percent(t, 24), Payment: ptr(usd(10_00))})
	if err != nil || !est.Ready || est.Ends {
		t.Fatalf("non-clearing estimate = %+v, %v", est, err)
	}
	// Invalid currency / non-positive amounts -> validation error.
	if _, err := api.Estimate(t.Context(), debt.Single{Owed: ptr(money.New(100, "EUR")), Rate: percent(t, 10), Payment: ptr(usd(0))}); err == nil {
		t.Fatal("expected error for wrong currency and zero payment")
	}

	// OldPage skips ExcludeFromNetWorth assets and LeftOut debts in minimums.
	excludedAsset := domain.Account{
		ID: "ex-asset", Name: "Hidden Asset", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: usd(9999_00), ExcludeFromNetWorth: true,
	}
	excludedDebt := with(owes("ex-debt", 500_00, 10, 50_00, 1), func(a *domain.Account) { a.ExcludeFromNetWorth = true })
	f, _ := household(t, visa(), excludedAsset, excludedDebt)
	got := oldPage(t, f)
	if !got.Assets.Amount.IsZero() || got.Minimums.Amount != usd(50_00) {
		t.Fatalf("excluded asset/debt leaked into totals: assets=%v minimums=%v", got.Assets, got.Minimums)
	}
}
