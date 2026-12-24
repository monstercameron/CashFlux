// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// TestBiweeklyPanelPicksALoanFromTheAccountPicker checks that choosing another loan in the picker
// answers for that loan. A card is not offered: it has no fixed payment to halve.
func TestBiweeklyPanelPicksALoanFromTheAccountPicker(t *testing.T) {
	app := bud2TestApp(t)
	for _, a := range []domain.Account{
		{ID: "visa", Name: "Visa", Type: domain.TypeCreditCard, OpeningBalance: money.New(-500_000, "USD"), MinPayment: money.New(15_000, "USD"), InterestRateAPR: loanAPRPtr(24)},
		{ID: "car", Name: "Car loan", Type: domain.TypeLoan, OpeningBalance: money.New(-1_500_000, "USD"), MinPayment: money.New(35_000, "USD"), InterestRateAPR: loanAPRPtr(6)},
		{ID: "boat", Name: "Boat loan", Type: domain.TypeLoan, OpeningBalance: money.New(-900_000, "USD"), MinPayment: money.New(20_000, "USD"), InterestRateAPR: loanAPRPtr(8)},
	} {
		a.OwnerID, a.Scope, a.Class, a.Currency = domain.GroupOwnerID, domain.ScopeShared, domain.ClassLiability, "USD"
		if err := app.PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(ui.CreateElement(biweeklyPanel, biweeklyPanelProps{})))
	f.Stabilize()
	for _, want := range []struct{ name, half string }{{"Boat loan", "$100.00"}, {"Car loan", "$175.00"}} {
		if got := byTestID(f, "button", "accel-debt"); got == nil {
			t.Fatalf("there is no picker: %q", f.Text())
		} else if got.Text() != want.name {
			acctPickerChoose(t, f, "accel-debt", want.name)
		}
		if got := byTestID(f, "button", "accel-debt").Text(); got != want.name {
			t.Fatalf("the picker shows %q after choosing %s", got, want.name)
		}
		if cost := byTestID(f, "p", "accel-biweekly-cost"); cost == nil || !strings.Contains(cost.Text(), want.half) {
			t.Fatalf("half of the payment of %s is not there: %q", want.name, f.Text())
		}
	}
}
