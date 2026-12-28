// SPDX-License-Identifier: MIT

package saving

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func refSumUsually(b Book, counts func(domain.Transaction) bool) (money.Money, error) {
	total := money.Zero(b.Rates.Base)
	from, to := b.Month.Flows[0].From, b.Month.Flows[len(b.Month.Flows)-1].To
	for _, t := range b.netted {
		day := dateutil.CalendarDayUTC(t.Date)
		if day.Before(from) || day.After(to) || !counts(t) {
			continue
		}
		amount, err := b.Rates.Convert(t.Amount, total.Currency)
		if noRate(err) {
			continue
		}
		if err == nil {
			total, err = total.Sub(amount)
		}
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func TestSumUsuallyFromParity(t *testing.T) {
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	b := Book{
		netted: budgeting.NettedLedger{
			{ID: "loan-usd", AccountID: "chk", TransferAccountID: "loan", Date: from, Amount: money.New(-50000, "USD")},
			{ID: "loan-eur", AccountID: "chk", TransferAccountID: "loan", Date: to, Amount: money.New(-10000, "EUR")},
			{ID: "loan-gbp", AccountID: "chk", TransferAccountID: "loan", Date: from.AddDate(0, 1, 0), Amount: money.New(-5000, "GBP")},
			{ID: "refund", AccountID: "chk", TransferAccountID: "loan", Date: from.AddDate(0, 1, 0), Amount: money.New(2000, "USD")},
			{ID: "split", AccountID: "loan", Date: from.AddDate(0, 1, 0), Amount: money.New(-3000, "USD"), Splits: []domain.CategorySplit{{CategoryID: "int", Amount: money.New(-3000, "USD")}}},
			{ID: "future", AccountID: "chk", TransferAccountID: "loan", Date: to.AddDate(0, 0, 1), Amount: money.New(-9000, "USD")},
			{ID: "before", AccountID: "chk", TransferAccountID: "loan", Date: from.AddDate(0, 0, -1), Amount: money.New(-9000, "USD")},
			{ID: "damaged", AccountID: "", Date: time.Time{}, Amount: money.Money{}},
		},
	}
	b.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	b.Month.Flows = []cashflow.MonthFlow{{From: from, To: to}}
	rows := b.usuallyRows()
	for name, pred := range map[string]func(domain.Transaction) bool{
		"transfers to loan": func(tx domain.Transaction) bool { return tx.TransferAccountID == "loan" && tx.Amount.IsNegative() },
		"both ways":         func(tx domain.Transaction) bool { return tx.TransferAccountID == "loan" },
		"loan interest":     func(tx domain.Transaction) bool { return tx.AccountID == "loan" && !tx.IsTransfer() },
	} {
		got, err := b.sumUsuallyFrom(rows, pred)
		if err != nil {
			t.Fatalf("%s got err: %v", name, err)
		}
		want, err := refSumUsually(b, pred)
		if err != nil {
			t.Fatalf("%s want err: %v", name, err)
		}
		if got != want {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
	}
}
