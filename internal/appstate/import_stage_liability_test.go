// SPDX-License-Identifier: MIT

package appstate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestStageLiabilityCardTranslatesCashflowSignToOwedBalance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sign    domain.LiabilitySign
		opening int64
	}{
		{"positive_owed", domain.LiabilityPositiveOwed, 50000},
		{"negative_owed", domain.LiabilityNegativeOwed, -50000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newApp(t, false)
			card := domain.Account{
				ID:             "card",
				Name:           "Card",
				OwnerID:        domain.GroupOwnerID,
				Scope:          domain.ScopeShared,
				Class:          domain.ClassLiability,
				Type:           domain.TypeCreditCard,
				LiabilitySign:  tc.sign,
				Currency:       "USD",
				OpeningBalance: money.New(tc.opening, "USD"),
			}
			if err := app.PutAccount(card); err != nil {
				t.Fatal(err)
			}
			rows := []extract.Row{
				{ID: "r1", Date: "2026-03-05", Description: "Coffee Shop", Amount: "-25.00"},
				{ID: "r2", Date: "2026-03-06", Description: "Card Payment", Amount: "100.00"},
			}
			staged, err := app.Stage(domain.DocumentKind("statement"), rows, "card")
			if err != nil {
				t.Fatal(err)
			}
			preview := importdraft.BatchPreview(staged.Batch, app.Accounts(), app.Transactions(), "card", nil)
			if !preview.HasBalance || !preview.IsLiability {
				t.Fatalf("expected liability balance preview, got %+v", preview)
			}
			if preview.OwedBefore != 50000 || preview.OwedDelta != -7500 || preview.OwedAfter != 42500 {
				t.Fatalf("owed = %d -> %d (delta %d), want 50000 -> 42500 (-7500)", preview.OwedBefore, preview.OwedAfter, preview.OwedDelta)
			}
			summary := importdraft.Summarize(staged.Batch)
			if summary.Expense != 2500 || summary.Income != 10000 {
				t.Fatalf("summary = %+v, want Expense=2500 Income=10000", summary)
			}
		})
	}
}
