// SPDX-License-Identifier: MIT

package reportview

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"
	_ "time/tzdata"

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
	big, fine := creditCard("a", "USD", -math.MaxInt64, 0), creditCard("b", "USD", -100, 0)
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
	if got := BuildSeries([]domain.Account{fine}, other, nil, scope.ReportScope{}, bounds, rates); got.CardsError != nil || !slices.Equal(got.CardsOwed, []int64{100}) {
		t.Errorf("without an entry in another currency: %v, %v", got.CardsOwed, got.CardsError)
	}
}

func TestCardsOwedUsesTheCalendarDay(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	nz, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	rates := currency.Rates{Base: "USD"}
	card := []domain.Account{creditCard("visa", "USD", 0, 100000)}

	// West of UTC: a late-evening charge on June 30 belongs to June even though it is July 1 in UTC.
	// East of UTC: an early-morning charge on July 1 belongs to July even though it is June 30 in UTC.
	utcBounds := []time.Time{day(time.June, 1), day(time.July, 1), day(time.August, 1)}
	txnsLocal := []domain.Transaction{
		{AccountID: "visa", Date: day(time.June, 30), Amount: money.New(-1000, "USD")},
		{AccountID: "visa", Date: time.Date(2026, time.June, 30, 22, 0, 0, 0, ny), Amount: money.New(-2000, "USD")},
		{AccountID: "visa", Date: time.Date(2026, time.July, 1, 1, 0, 0, 0, nz), Amount: money.New(-4000, "USD")},
		{AccountID: "visa", Date: day(time.July, 1), Amount: money.New(-8000, "USD")},
	}
	got := BuildSeries(card, txnsLocal, nil, scope.ReportScope{}, utcBounds, rates)
	if got.CardsError != nil || !slices.Equal(got.CardsOwed, []int64{3000, 15000}) {
		t.Fatalf("local zones with UTC bounds: owed = %v, %v, want [3000 15000]", got.CardsOwed, got.CardsError)
	}

	// Stored in UTC with local bounds: west-of-UTC evening stays in June; stored 00:00 UTC day stays on its day.
	nyBounds := []time.Time{
		time.Date(2026, time.June, 1, 0, 0, 0, 0, ny),
		time.Date(2026, time.July, 1, 0, 0, 0, 0, ny),
		time.Date(2026, time.August, 1, 0, 0, 0, 0, ny),
	}
	nyTxns := []domain.Transaction{
		{AccountID: "visa", Date: day(time.June, 30), Amount: money.New(-1000, "USD")},
		{AccountID: "visa", Date: time.Date(2026, time.June, 30, 22, 0, 0, 0, ny).UTC(), Amount: money.New(-2000, "USD")},
		{AccountID: "visa", Date: day(time.July, 1), Amount: money.New(-4000, "USD")},
	}
	got = BuildSeries(card, nyTxns, nil, scope.ReportScope{}, nyBounds, rates)
	if got.CardsError != nil || !slices.Equal(got.CardsOwed, []int64{3000, 7000}) {
		t.Fatalf("NY bounds with UTC-stored moment: owed = %v, %v, want [3000 7000]", got.CardsOwed, got.CardsError)
	}

	// East of UTC with local bounds: July 1 01:00 Auckland stored as June 30 13:00 UTC stays in July.
	nzBounds := []time.Time{
		time.Date(2026, time.June, 1, 0, 0, 0, 0, nz),
		time.Date(2026, time.July, 1, 0, 0, 0, 0, nz),
		time.Date(2026, time.August, 1, 0, 0, 0, 0, nz),
	}
	nzTxns := []domain.Transaction{
		{AccountID: "visa", Date: day(time.June, 30), Amount: money.New(-1000, "USD")},
		{AccountID: "visa", Date: time.Date(2026, time.July, 1, 1, 0, 0, 0, nz).UTC(), Amount: money.New(-2000, "USD")},
		{AccountID: "visa", Date: day(time.July, 1), Amount: money.New(-4000, "USD")},
	}
	got = BuildSeries(card, nzTxns, nil, scope.ReportScope{}, nzBounds, rates)
	if got.CardsError != nil || !slices.Equal(got.CardsOwed, []int64{1000, 7000}) {
		t.Fatalf("Auckland bounds with UTC-stored moment: owed = %v, %v, want [1000 7000]", got.CardsOwed, got.CardsError)
	}

	// Across a clock change (fall back on Nov 1 in New York): Oct 31 23:30 EDT is October, Nov 1 00:30 EDT is November.
	dstBounds := []time.Time{
		time.Date(2026, time.October, 1, 0, 0, 0, 0, ny),
		time.Date(2026, time.November, 1, 0, 0, 0, 0, ny),
		time.Date(2026, time.December, 1, 0, 0, 0, 0, ny),
	}
	dstTxns := []domain.Transaction{
		{AccountID: "visa", Date: time.Date(2026, time.October, 31, 23, 30, 0, 0, ny).UTC(), Amount: money.New(-1000, "USD")},
		{AccountID: "visa", Date: time.Date(2026, time.November, 1, 0, 30, 0, 0, ny).UTC(), Amount: money.New(-2000, "USD")},
	}
	got = BuildSeries(card, dstTxns, nil, scope.ReportScope{}, dstBounds, rates)
	if got.CardsError != nil || !slices.Equal(got.CardsOwed, []int64{1000, 3000}) {
		t.Fatalf("clock change: owed = %v, %v, want [1000 3000]", got.CardsOwed, got.CardsError)
	}
}
