// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strconv"
	"testing"

	"github.com/monstercameron/CashFlux/internal/debtplan"
	"github.com/monstercameron/CashFlux/internal/domain"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// TestBiweeklyPanelPicksADebtFromTheAccountPicker checks that the panel starts on
// the first debt and that choosing another debt in the picker switches to it.
func TestBiweeklyPanelPicksADebtFromTheAccountPicker(t *testing.T) {
	f := render.New(t)
	defer f.Cleanup()
	f.Render(Body(ui.CreateElement(biweeklyPanel, acceleratePanelProps{
		Debts: []debtplan.Debt{
			{ID: "visa", Name: "Visa", BalanceMinor: 500000, APRPct: 24, MinPaymentMinor: 15000},
			{ID: "car", Name: "Car loan", BalanceMinor: 1500000, APRPct: 6, MinPaymentMinor: 35000},
		},
		DebtAccounts: []domain.Account{
			{ID: "visa", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability},
			{ID: "car", Name: "Car loan", Type: domain.TypeLoan, Class: domain.ClassLiability},
		},
		Base: "USD", FmtM: func(v int64) string { return strconv.FormatInt(v, 10) },
	})))
	f.Stabilize()
	if got := byTestID(f, "button", "accel-debt").Text(); got != "Visa" {
		t.Fatalf("the picker starts on %q, want the first debt, Visa", got)
	}
	acctPickerChoose(t, f, "accel-debt", "Car loan")
	if got := byTestID(f, "button", "accel-debt").Text(); got != "Car loan" {
		t.Fatalf("the picker shows %q after choosing Car loan", got)
	}
}
