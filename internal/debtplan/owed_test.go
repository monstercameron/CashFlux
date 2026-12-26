// SPDX-License-Identifier: MIT

package debtplan

import (
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestOwedIsInTheBaseCurrency(t *testing.T) {
	debt := func(id, code string, balance, payment int64) domain.Account {
		return domain.Account{ID: id, Name: id, Type: domain.TypeCreditCard, Currency: code,
			OpeningBalance: money.New(balance, code), MinPayment: money.New(payment, code)}
	}
	archived := debt("archived", "USD", -100, 10)
	archived.Archived = true
	savings := debt("savings", "USD", 100, 0)
	savings.Type = domain.TypeSavings
	all := []domain.Account{
		debt("dollars", "USD", -100_000, 5_000),
		debt("euros", "EUR", -100_000, 5_000),
		debt("no payment", "EUR", -200, 0),
		debt("no rate", "GBP", -100_000, 5_000),
		debt("paid off", "GBP", 0, 5_000),
		debt("too large", "USD", math.MinInt64, 0),
		debt("payment too large", "EUR", -100, math.MaxInt64),
		archived, savings,
	}
	debts, from, missing := Owed(all, nil, currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})})
	want := []Debt{
		{ID: "dollars", Name: "dollars", BalanceMinor: 100_000, MinPaymentMinor: 5_000},
		{ID: "euros", Name: "euros", BalanceMinor: 125_000, MinPaymentMinor: 6_250},
		{ID: "no payment", Name: "no payment", BalanceMinor: 250},
	}
	if !reflect.DeepEqual(debts, want) {
		t.Errorf("debts = %+v, want %+v", debts, want)
	}
	if len(from) != 3 || from[1].ID != "euros" {
		t.Errorf("accounts = %+v", from)
	}
	if want := []string{"no rate", "too large", "payment too large"}; !reflect.DeepEqual(missing, want) {
		t.Errorf("missing = %q, want %q", missing, want)
	}
}

func TestOwedSkipsOverpaidAndExcludedDebts(t *testing.T) {
	overpaidCard := domain.Account{
		ID: "overpaid", Name: "Overpaid Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(200_00, "USD"), MinPayment: money.New(25_00, "USD"),
	}.WithRateAPR(24)
	overpaidAfterPayment := domain.Account{
		ID: "overpaid-tx", Name: "Overpaid After Payment", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-100_00, "USD"), MinPayment: money.New(25_00, "USD"),
	}.WithRateAPR(24)
	legacyOwed := domain.Account{
		ID: "legacy-owed", Name: "Legacy Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD",
		OpeningBalance: money.New(500_00, "USD"), MinPayment: money.New(20_00, "USD"),
	}.WithRateAPR(19)
	legacyOverpaid := domain.Account{
		ID: "legacy-overpaid", Name: "Legacy Overpaid", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD",
		OpeningBalance: money.New(100_00, "USD"), MinPayment: money.New(20_00, "USD"),
	}.WithRateAPR(19)
	excluded := domain.Account{
		ID: "excluded", Name: "Excluded Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", ExcludeFromNetWorth: true,
		OpeningBalance: money.New(-300_00, "USD"), MinPayment: money.New(50_00, "USD"),
	}.WithRateAPR(8)
	overpaidForeign := domain.Account{
		ID: "overpaid-gbp", Name: "Overpaid GBP Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "GBP",
		OpeningBalance: money.New(50_00, "GBP"), MinPayment: money.New(10_00, "GBP"),
	}.WithRateAPR(24)

	txns := []domain.Transaction{
		{ID: "p1", AccountID: "overpaid-tx", Amount: money.New(300_00, "USD")},
		{ID: "p2", AccountID: "legacy-overpaid", Amount: money.New(-300_00, "USD")},
	}
	debts, from, missing := Owed(
		[]domain.Account{overpaidCard, overpaidAfterPayment, legacyOwed, legacyOverpaid, excluded, overpaidForeign},
		txns,
		currency.Rates{Base: "USD"},
	)
	if len(missing) != 0 {
		t.Fatalf("missing = %q, want empty", missing)
	}
	want := []Debt{
		{ID: "legacy-owed", Name: "Legacy Card", BalanceMinor: 500_00, APRPct: 19, MinPaymentMinor: 20_00},
	}
	if !reflect.DeepEqual(debts, want) {
		t.Errorf("debts = %+v, want %+v", debts, want)
	}
	if len(from) != 1 || from[0].ID != "legacy-owed" {
		t.Errorf("from = %+v, want only legacy-owed", from)
	}
}

func TestOwedKeepsTinyForeignDebtAndRejectsMismatchedPaymentOrBadAPR(t *testing.T) {
	tinyRate, err := money.NewRate(1, 10000)
	if err != nil {
		t.Fatal(err)
	}
	rates := currency.Rates{
		Base:  "USD",
		Rates: map[string]money.Rate{"COP": tinyRate, "EUR": mustRate(t, 125, 100)},
	}
	tinyDebt := domain.Account{
		ID: "tiny-cop", Name: "Tiny COP", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "COP",
		OpeningBalance: money.New(-10, "COP"), MinPayment: money.New(5, "COP"),
	}.WithRateAPR(18)
	mismatchedMin := domain.Account{
		ID: "mismatch", Name: "Mismatch Min", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-500_00, "USD"), MinPayment: money.New(25_00, "EUR"),
	}.WithRateAPR(20)
	nanAPR := domain.Account{
		ID: "nan-apr", Name: "NaN APR", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-500_00, "USD"), MinPayment: money.New(25_00, "USD"),
	}.WithRateAPR(math.NaN())
	infAPR := domain.Account{
		ID: "inf-apr", Name: "Inf APR", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD",
		OpeningBalance: money.New(-500_00, "USD"), MinPayment: money.New(25_00, "USD"),
	}.WithRateAPR(math.Inf(1))

	debts, from, missing := Owed([]domain.Account{tinyDebt, mismatchedMin, nanAPR, infAPR}, nil, rates)
	want := []Debt{
		{ID: "tiny-cop", Name: "Tiny COP", BalanceMinor: 1, APRPct: 18, MinPaymentMinor: 1},
	}
	if !reflect.DeepEqual(debts, want) {
		t.Errorf("debts = %+v, want %+v", debts, want)
	}
	if len(from) != 1 || from[0].ID != "tiny-cop" {
		t.Errorf("from = %+v, want tiny-cop", from)
	}
	wantMissing := []string{"Mismatch Min", "NaN APR", "Inf APR"}
	if !reflect.DeepEqual(missing, wantMissing) {
		t.Errorf("missing = %q, want %q", missing, wantMissing)
	}
}

func mustRate(t *testing.T, num, den int64) money.Rate {
	t.Helper()
	r, err := money.NewRate(num, den)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
