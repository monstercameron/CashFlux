// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func renderAllocate(t *testing.T, app *appstate.App, accounts ...domain.Account) *render.Fixture {
	t.Helper()
	for _, a := range accounts {
		a.OwnerID, a.Scope, a.Currency = domain.GroupOwnerID, domain.ScopeShared, a.OpeningBalance.Currency
		if err := app.PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	f := render.New(t)
	t.Cleanup(func() {
		f.Render(ui.Fragment())
		f.Stabilize()
		f.Cleanup()
	})
	f.Render(ui.CreateElement(Allocate))
	f.Stabilize()
	return f
}

func allocateChecking(amount money.Money) domain.Account {
	return domain.Account{ID: "allocate-checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: amount}
}

func allocateCard(owed int64) domain.Account {
	return domain.Account{ID: "allocate-card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityNegativeOwed,
		OpeningBalance: money.New(-owed, "USD"), InterestRateAPR: domain.APR(20)}
}

func clickAllocate(t *testing.T, f *render.Fixture, testID string) {
	t.Helper()
	button := byTestID(f, "button", testID)
	if button == nil {
		t.Fatalf("no button %s: %s", testID, f.Text())
	}
	button.Click()
	f.Stabilize()
}

func TestAllocateKeepsAValidSplitAndRejectsMalformedMoneyWithoutSaving(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	uistate.SetAllocConfig(uistate.AllocConfig{AmountMinor: 10_000, Profile: "debt", Mode: "fill"})
	f := renderAllocate(t, app, allocateChecking(money.New(100_000, "USD")), allocateCard(8_000))

	row := byTestID(f, "div", "alloc-dest-allocate-card")
	if row == nil || !strings.Contains(row.Text(), "$80.00") {
		t.Fatalf("the card gets what is owed on it: %s", f.Text())
	}
	if byTestID(f, "button", "allocate-apply-btn") == nil {
		t.Fatal("valid allocation did not expose its apply action")
	}

	byTestID(f, "input", "allocate-amount").Input("1.234") // USD accepts at most two decimal places.
	f.Stabilize()
	if !strings.Contains(f.Text(), "Enter valid nonnegative amounts") {
		t.Fatalf("malformed money did not show its validation state: %s", f.Text())
	}
	if byTestID(f, "button", "allocate-apply-btn") != nil {
		t.Fatal("malformed money left the apply action available")
	}
	if row = byTestID(f, "div", "alloc-dest-allocate-card"); row == nil || strings.Contains(row.Text(), "$") {
		t.Fatalf("malformed money produced a plausible split: %v", row)
	}
	if saved := uistate.AllocConfigGet(); saved.AmountMinor != 10_000 {
		t.Fatalf("malformed money overwrote the last valid saved plan: %+v", saved)
	}
}

func allocateTransfers(t *testing.T, app *appstate.App) []domain.Earmark {
	t.Helper()
	all, err := app.Store().ListEarmarks()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestAllocateSharesOutListsTheTransferAndUndoes(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	uistate.SetAllocConfig(uistate.AllocConfig{AmountMinor: 5_000, Profile: "debt", Mode: "fill"})
	f := renderAllocate(t, app, allocateChecking(money.New(100_000, "USD")), allocateCard(8_000))
	clickAllocate(t, f, "allocate-apply-btn")
	clickAllocate(t, f, "allocate-confirm")
	if waits := allocateTransfers(t, app); len(waits) != 1 || waits[0].FromID != "allocate-checking" || waits[0].Amount != money.New(5_000, "USD") {
		t.Fatalf("the transfer: %+v, %s", waits, f.Text())
	}
	if byTestID(f, "div", "alloc-waiting-allocate-card") == nil {
		t.Fatalf("the transfer is not on the page: %s", f.Text())
	}
	clickAllocate(t, f, "allocate-undo")
	if waits := allocateTransfers(t, app); len(waits) != 0 {
		t.Fatalf("after undo: %+v", waits)
	}
}

func TestAllocateOffersWhatIsFreeAndNoMore(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	uistate.SetAllocConfig(uistate.AllocConfig{})
	f := renderAllocate(t, app, allocateChecking(money.New(2_500, "USD")), allocateCard(8_000))
	clickAllocate(t, f, "free-offer-use")
	if got := uistate.AllocConfigGet().AmountMinor; got != 2_500 {
		t.Fatalf("filled in: %d", got)
	}
	byTestID(f, "input", "allocate-amount").Input("25.01")
	f.Stabilize()
	clickAllocate(t, f, "allocate-apply-btn")
	if byTestID(f, "button", "allocate-confirm") != nil || !strings.Contains(f.Text(), "only has $25.00 that is free") {
		t.Fatalf("more than there is: %s", f.Text())
	}
}

func TestAllocateReportsUnavailableSources(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	f := renderAllocate(t, app)
	if !strings.Contains(strings.ToLower(f.Text()), "allocation data is unavailable") {
		t.Fatalf("closed source did not render an unavailable allocation state: %s", f.Text())
	}
	if byTestID(f, "button", "allocate-apply-btn") != nil {
		t.Fatal("unavailable source exposed an apply action")
	}
}
