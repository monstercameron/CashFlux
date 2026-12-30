// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package duplicates_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestMoneyBackChoiceAndUndo(t *testing.T) {
	march := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	cases := []struct {
		name      string
		manual    bool
		imported  bool
		click     string
		wantFinal bool
	}{
		{"manual income + file money back -> pick Income", false, true, "Counts as: Income, from entry 1", false},
		{"manual income + file money back -> pick Money back", false, true, "Counts as: Money back (reduces spending), from entry 2", true},
		{"manual money back + file income -> pick Income", true, false, "Counts as: Income, from entry 2", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := webuitest.New(t)
			kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
				ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_00),
			})
			kerneltest.Seed(t, app.Fixture, kernel.Documents, domain.Document{ID: "march", Filename: "March.csv"})
			typed := domain.Transaction{
				ID: "typed", AccountID: "chk", Payee: "Store", Date: march(10),
				Amount: usd(40_00), Source: domain.TxnSourceManual, MoneyBack: tc.manual,
			}
			booked := typed
			booked.ID, booked.Source, booked.SourceDocID, booked.MoneyBack = "filed", domain.TxnSourceImported, "march", tc.imported
			kerneltest.Seed(t, app.Fixture, kernel.Transactions, typed, booked)

			s := app.Open(t, "/duplicates", "/duplicates", page.Page(duplicates.New(app.Kernel)), page.Copy)
			card(s, "Store, +$40")
			s.WaitFor("Counts as row", has(s, "Counts as"))
			s.WaitFor("Money back option", has(s, "Money back (reduces spending)"))
			s.WaitFor("Income option", has(s, "Income"))

			s.Press("button", tc.click)
			s.WaitFor("chosen button pressed", func() bool {
				pressed, _ := s.Find("button", tc.click).Attr("aria-pressed")
				return pressed == "true"
			})
			decide(s, "merge")
			s.WaitFor("nothing left", has(s, "Nothing looks entered twice"))

			rows := kerneltest.All(t, app.Fixture, kernel.Transactions)
			if len(rows) != 1 || rows[0].MoneyBack != tc.wantFinal {
				t.Fatalf("after merge got %+v, want single row with MoneyBack=%v", rows, tc.wantFinal)
			}

			s.Press("button", "Undo")
			card(s, "Store, +$40")
			restored := map[string]bool{}
			for _, row := range kerneltest.All(t, app.Fixture, kernel.Transactions) {
				restored[row.ID] = row.MoneyBack
			}
			if len(restored) != 2 || restored["typed"] != tc.manual || restored["filed"] != tc.imported {
				t.Fatalf("after Undo got %+v, want typed=%v filed=%v", restored, tc.manual, tc.imported)
			}
		})
	}
}
