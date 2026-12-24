// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestDebtLoansNativeDebtSummaryHostParityAndOverflowAvailability(t *testing.T) {
	t.Run("valid liability total remains visible", func(t *testing.T) {
		app := bud2TestApp(t)
		if err := app.PutAccount(domain.Account{ID: "visa", Name: "Visa", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard, OpeningBalance: money.New(-12345, "USD")}); err != nil {
			t.Fatal(err)
		}
		f := render.New(t)
		f.Render(ui.CreateElement(debtSummaryWidget, debtSummaryProps{App: app}))
		figure := byTestID(f, "div", "debt-total-owed")
		if figure == nil || figure.Text() != "$123.45" {
			t.Fatalf("valid debt total=%q", debtSummaryText(f))
		}
	})
	t.Run("absolute-value overflow is disclosed", func(t *testing.T) {
		app := bud2TestApp(t)
		if err := app.PutAccount(domain.Account{ID: "overflow", Name: "Overflow", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard, OpeningBalance: money.New(math.MinInt64, "USD")}); err != nil {
			t.Fatal(err)
		}
		f := render.New(t)
		f.Render(ui.CreateElement(debtSummaryWidget, debtSummaryProps{App: app}))
		figure := byTestID(f, "div", "debt-total-owed")
		missing := byTestID(f, "p", "debt-not-counted")
		if figure == nil || figure.Text() != "—" || missing == nil || !strings.Contains(missing.Text(), "Overflow") {
			t.Fatalf("overflow was rendered as a plausible balance: node=%v text=%q", figure, debtSummaryText(f))
		}
	})
}

func debtSummaryText(f *render.Fixture) string {
	if n := byTestID(f, "div", "debt-total-owed"); n != nil {
		return n.Text()
	}
	return "<missing>"
}

// A debt without an exchange rate is named, and the plan of the others stays (#642).
func TestDebtTunerNamesADebtWithoutAnExchangeRate(t *testing.T) {
	app := bud2TestApp(t)
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	settings.FXRates = nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, account := range []domain.Account{
		{ID: "usd-card", Name: "USD card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard, OpeningBalance: money.New(-100_000, "USD"), MinPayment: money.New(5_000, "USD"), InterestRateAPR: loanAPRPtr(12)},
		{ID: "eur-card", Name: "EUR card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "EUR", Class: domain.ClassLiability, Type: domain.TypeCreditCard, OpeningBalance: money.New(-1_000, "EUR"), MinPayment: money.New(100, "EUR"), InterestRateAPR: loanAPRPtr(12)},
	} {
		if err := app.PutAccount(account); err != nil {
			t.Fatal(err)
		}
	}

	f := render.New(t)
	f.Render(ui.CreateElement(debtTunerWidget, debtPanelProps{App: app}))
	if left := byTestID(f, "p", "debt-left-out-eur-card"); left == nil || !strings.Contains(left.Text(), "EUR card") {
		t.Fatalf("the debt without an exchange rate is not named: %q", f.Text())
	}
	// $1,000.00 at 12% takes 23 payments of $50.00.
	if stats := byTestID(f, "div", "debt-tuner-stats"); stats == nil || !strings.Contains(stats.Text(), fmtMonthsHuman(23)) {
		t.Fatalf("the plan of the other debt is missing: %q", f.Text())
	}
	if suggest := byTestID(f, "button", "debt-extra-suggest"); suggest == nil || isDisabled(suggest) {
		t.Fatalf("no amount can be suggested for the other debt: node=%v", suggest)
	}
}

func TestDebtLoansNativeLoanCardExtraMoneyAndInvalidPrecision(t *testing.T) {
	app := bud2TestApp(t)
	if err := app.PutAccount(domain.Account{ID: "loan", Name: "Family loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeLoan, OpeningBalance: money.New(-120_000, "USD"), MinPayment: money.New(10_000, "USD"), TermMonths: 12, InterestRateAPR: loanAPRPtr(0)}); err != nil {
		t.Fatal(err)
	}
	f := render.New(t)
	f.Render(ui.CreateElement(loanCard, loanCardProps{AccountID: "loan"}))
	f.InputByID("loan-extra-loan", "12.34")
	f.Stabilize()
	if n := byTestID(f, "div", "loan-preview-loan"); n == nil || !strings.Contains(n.Text(), "$112.34") {
		t.Fatalf("valid exact extra-payment preview missing: %q", loanCardText(f))
	}

	f.InputByID("loan-extra-loan", "12.345")
	f.Stabilize()
	if byTestID(f, "p", "loan-extra-error-loan") == nil {
		t.Fatalf("excess precision was silently accepted: %q", loanCardText(f))
	}
	if byTestID(f, "div", "loan-preview-loan") != nil || byTestID(f, "div", "loan-savings-loan") != nil {
		t.Fatalf("invalid extra payment retained plausible savings: %q", loanCardText(f))
	}
}

func loanCardText(f *render.Fixture) string {
	if n := byTestID(f, "div", "loan-preview-loan"); n != nil {
		return n.Text()
	}
	if n := byTestID(f, "p", "loan-extra-error-loan"); n != nil {
		return n.Text()
	}
	return "<no loan preview/error>"
}

func loanAPRPtr(v float64) *float64 { return &v }
