// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

func TestIssue535BillsPriceCreepCancelWatchAndConfirmCurrency(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	prevDefault := appstate.Default
	appstate.Default = app
	t.Cleanup(func() { appstate.Default = prevDefault })

	settings, err := app.Store().GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.BaseCurrency = "USD"
	settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.25, "JPY": 0.00644})
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	due := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if err := app.PutRecurring(domain.Recurring{
		ID: "sub-eur", Label: "Stream", Amount: money.New(-2000, "EUR"),
		Cadence: domain.CadenceMonthly, NextDue: due,
	}); err != nil {
		t.Fatal(err)
	}
	for i, back := range []int{1, 2} {
		when := due.AddDate(0, -back, 3)
		if err := app.PutTransaction(domain.Transaction{
			ID: "eur-c" + string(rune('1'+i)), AccountID: "a-chk", Date: when,
			Amount: money.New(-2600, "EUR"), Desc: "Stream",
		}); err != nil {
			t.Fatal(err)
		}
	}
	creep, ok := PriceCreepFor(app, "sub-eur", time.Sunday)
	if !ok || creep.Currency != "EUR" || creep.ExpectedMinor != 2000 || creep.NewMinor != 2600 {
		t.Fatalf("PriceCreepFor = %+v, ok=%v; want EUR 2000->2600", creep, ok)
	}

	rates := settings.RatesIn("USD")
	watched := cancelwatch.Check([]domain.SubscriptionCancellation{
		{ID: "c1", SubName: "Cloud", CancelledOn: now.AddDate(0, -3, 0)},
	}, []domain.Transaction{
		{ID: "u", Payee: "Cloud", Desc: "Cloud", Date: now.AddDate(0, -2, 0), Amount: money.New(-1000, "USD")},
		{ID: "e", Payee: "Cloud", Desc: "Cloud", Date: now.AddDate(0, -1, 0), Amount: money.New(-1000, "EUR")},
	}, now)
	text := stillChargingText(watched[0], rates)
	if !strings.Contains(text, "$22.50") || strings.Contains(text, "$20.00") {
		t.Fatalf("stillChargingText = %q, want $22.50", text)
	}

	watchedMissing := cancelwatch.Check([]domain.SubscriptionCancellation{
		{ID: "c2", SubName: "Box", CancelledOn: now.AddDate(0, -3, 0)},
	}, []domain.Transaction{
		{ID: "g1", Payee: "Box", Desc: "Box", Date: now.AddDate(0, -2, 0), Amount: money.New(-1000, "GBP")},
		{ID: "g2", Payee: "Box", Desc: "Box", Date: now.AddDate(0, -1, 0), Amount: money.New(-1000, "GBP")},
	}, now)
	missingText := stillChargingText(watchedMissing[0], rates)
	if !strings.Contains(missingText, "GBP") || strings.Contains(missingText, "$0.00") {
		t.Fatalf("stillChargingText missing GBP = %q, want GBP named without $0.00", missingText)
	}

	if err := app.PutTransaction(domain.Transaction{
		ID: "jpy-1", AccountID: "a-jpy", Date: now.AddDate(0, -1, 0),
		Amount: money.New(-990, "JPY"), Payee: "Anime", Desc: "Anime",
	}); err != nil {
		t.Fatal(err)
	}
	gotAmt := app.CandidateAmount(recurdiscover.Candidate{
		Payee:     "Anime",
		Direction: recurdiscover.Out,
		Evidence: recurdiscover.Evidence{
			TxnIDs: []string{"jpy-1"},
			Amount: recurdiscover.AmountModel{Typical: 638},
		},
	}, "USD")
	if gotAmt.Amount != -990 || gotAmt.Currency != "JPY" {
		t.Fatalf("candidateAmount = %v, want -990 JPY", gotAmt)
	}
}
