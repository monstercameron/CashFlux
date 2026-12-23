// SPDX-License-Identifier: MIT

package reportview

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
)

func creditCard(id, code string, stored, limit int64) domain.Account {
	return domain.Account{ID: id, Name: id, Currency: code, Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(stored, code), CreditLimit: money.New(limit, code)}
}

// The example of #715: one card with a limit, one without, one that was paid too much.
func TestCardsInThePosition(t *testing.T) {
	a, b, c := creditCard("a", "USD", -100000, 500000), creditCard("b", "USD", -200000, 0), creditCard("c", "USD", 5000, 0)
	c.InterestRateAPR = domain.APR(20)
	got := BuildPosition([]domain.Account{a, b, c}, nil, nil, currency.Rates{Base: "USD"}, 0)
	v := got.Vitals
	if got.Error != nil || v.UtilizationPct != 20 || v.CardBalanceMinor != 100000 || v.CardLimitMinor != 500000 || v.CardAvailableMinor != 400000 {
		t.Fatalf("share of credit used = %+v, %v", v, got.Error)
	}
	if !slices.Equal(v.CardsNoLimit, []string{"b", "c"}) {
		t.Fatalf("cards without a limit = %v", v.CardsNoLimit)
	}
	if v.TotalDebtMinor != 300000 || len(got.Debts) != 0 {
		t.Fatalf("debt = %d, with interest %+v; the card in favour owes nothing", v.TotalDebtMinor, got.Debts)
	}
}

func TestYearlyInterestIsRounded(t *testing.T) {
	card := creditCard("a", "USD", -1005, 0) // $10.05 at 17.9% are $1.79895
	card.InterestRateAPR = domain.APR(17.9)
	got := BuildPosition([]domain.Account{card}, nil, nil, currency.Rates{Base: "USD"}, 0)
	if got.Error != nil || got.AnnualInterestMinor != 180 {
		t.Fatalf("interest = %d, %v, want 180", got.AnnualInterestMinor, got.Error)
	}
}

func TestCardsOwedAtEachMonthsEnd(t *testing.T) {
	closed := creditCard("closed", "USD", -99999, 0)
	closed.Archived = true
	accounts := []domain.Account{creditCard("usd", "USD", -40000, 100000), creditCard("eur", "EUR", -10000, 0),
		creditCard("chf", "CHF", -10000, 0), closed, {ID: "cash", Currency: "USD", Type: domain.TypeChecking, OpeningBalance: money.New(7, "USD")}}
	txns := []domain.Transaction{
		{AccountID: "usd", Date: day(time.July, 1), Amount: money.New(-30000, "USD")},
		{AccountID: "usd", Date: day(time.June, 10), Amount: money.New(10000, "USD")},
		{AccountID: "eur", Date: day(time.July, 31), Amount: money.New(15000, "EUR")}, // 50 euros too much
	}
	bounds := []time.Time{day(time.June, 1), day(time.July, 1), day(time.August, 1)}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	got := BuildSeries(accounts, txns, nil, scope.ReportScope{}, bounds, rates)
	// June: $300 and 100 euros. July: $600, and the euro card is in favour.
	if got.CardsError != nil || !slices.Equal(got.CardsOwed, []int64{50000, 60000}) {
		t.Fatalf("owed = %v, %v", got.CardsOwed, got.CardsError)
	}
	if !slices.Equal(got.CardsLeftOut, []string{"chf"}) {
		t.Fatalf("left out = %v", got.CardsLeftOut)
	}
	for name, only := range map[string][]domain.Account{"no cards": accounts[3:], "no rate": accounts[2:3]} {
		if got := BuildSeries(only, txns, nil, scope.ReportScope{}, bounds, rates); got.CardsOwed != nil || got.CardsError != nil {
			t.Errorf("%s: %v, %v", name, got.CardsOwed, got.CardsError)
		}
	}
	if got := BuildSeries(accounts, txns, nil, scope.ReportScope{}, bounds[:1], rates); got.CardsOwed != nil {
		t.Errorf("without a month: %v", got.CardsOwed)
	}
}

func TestCardsOwedRefusesWhatItCannotAdd(t *testing.T) {
	bounds := []time.Time{day(time.June, 1), day(time.July, 1)}
	big, wrong := creditCard("a", "USD", -math.MaxInt64, 0), creditCard("b", "USD", -100, 0)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	for name, accounts := range map[string][]domain.Account{
		"sum":        {big, creditCard("c", "USD", -1, 0)},
		"conversion": {creditCard("d", "EUR", -math.MaxInt64, 0)},
	} {
		got := BuildSeries(accounts, nil, nil, scope.ReportScope{}, bounds, rates)
		if !errors.Is(got.CardsError, money.ErrOverflow) || got.CardsOwed != nil {
			t.Errorf("%s: %v, %v", name, got.CardsOwed, got.CardsError)
		}
	}
	other := []domain.Transaction{{AccountID: "b", Date: day(time.June, 2), Amount: money.New(-1, "EUR")}}
	if got := BuildSeries([]domain.Account{wrong}, other, nil, scope.ReportScope{}, bounds, rates); got.CardsError == nil || got.CardsOwed != nil {
		t.Errorf("entry in another currency: %v, %v", got.CardsOwed, got.CardsError)
	}
}
