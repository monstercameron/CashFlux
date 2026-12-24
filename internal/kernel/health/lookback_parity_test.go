// SPDX-License-Identifier: MIT

package health

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLookBackZeroCopyMatchesConvertibleBetween(t *testing.T) {
	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	mkTxns := func(unratedInWindow bool) []domain.Transaction {
		var txns []domain.Transaction
		for m := -8; m <= 0; m++ {
			day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).AddDate(0, m, 0)
			txns = append(txns,
				domain.Transaction{ID: "in" + day.Format("200601"), AccountID: "chk", Date: day, Amount: money.New(300_000, "USD")},
				domain.Transaction{ID: "food" + day.Format("200601"), AccountID: "chk", CategoryID: "food", Date: day, Amount: money.New(-10_000, "USD")},
			)
		}
		for m := -3; m <= -1; m++ {
			day := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC).AddDate(0, m, 0)
			txns = append(txns, domain.Transaction{ID: "spike" + day.Format("200601"), AccountID: "chk", CategoryID: "food", Date: day, Amount: money.New(-8_000, "USD")})
		}
		if unratedInWindow {
			txns = append(txns, domain.Transaction{ID: "jpy", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 4, 12, 0, 0, 0, 0, time.UTC), Amount: money.New(-500, "JPY")})
		} else {
			// Unrated transaction outside [start, end) must not be reported or trigger ConvertibleBetween.
			txns = append(txns, domain.Transaction{ID: "old-jpy", AccountID: "chk", CategoryID: "food", Date: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-500, "JPY")})
		}
		return txns
	}
	for _, unratedInWindow := range []bool{false, true} {
		txns := mkTxns(unratedInWindow)
		net := budgeting.NewNettedLedger(txns)
		rates := currency.Rates{Base: "USD"}
		cats := []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}}
		h := &household{
			today:   today,
			rates:   rates,
			missing: map[FactorKind][]string{},
			records: healthscore.Records{View: budgeting.ViewInput{Base: "USD", Rates: rates, Ledger: &net, Categories: cats}},
		}
		h.now.Typical = healthscore.MeasureOn(healthscore.Records{
			Accounts: []domain.Account{{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}},
			View:     budgeting.ViewInput{Base: "USD", Rates: rates, Ledger: &net, Transactions: txns, Categories: cats},
		}, today, false).Typical
		var got Kept
		if err := h.lookBack(&got); err != nil {
			t.Fatal(err)
		}
		start := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
		_, wantMissing := ledger.ConvertibleBetween(txns, rates, start, end)
		if !slices.Equal(h.missing[KeptFactor], wantMissing) {
			t.Errorf("unratedInWindow=%v: missing got %v want %v", unratedInWindow, h.missing[KeptFactor], wantMissing)
		}
		if len(got.Higher) != 1 || got.Higher[0].CategoryID != "food" {
			t.Errorf("unratedInWindow=%v: higher=%+v", unratedInWindow, got.Higher)
		}
	}
}
