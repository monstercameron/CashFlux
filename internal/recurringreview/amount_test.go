// SPDX-License-Identifier: MIT

package recurringreview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurdiscover"
)

func TestCandidateAmountKeepsSingleNonBaseCurrency(t *testing.T) {
	rates := currency.Rates{
		Base:  "USD",
		Rates: currency.Quotes(map[string]float64{"JPY": 0.00644, "EUR": 1.25}),
	}
	now := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)

	t.Run("single JPY currency avoids USD round-trip", func(t *testing.T) {
		txns := []domain.Transaction{
			{ID: "j1", Date: now, Amount: money.New(-990, "JPY")},
			{ID: "j2", Date: now.AddDate(0, -1, 0), Amount: money.New(-1200, "JPY")},
		}
		got := CandidateAmount(recurdiscover.Candidate{
			Direction: recurdiscover.Out,
			Evidence: recurdiscover.Evidence{
				TxnIDs: []string{"j1", "j2"},
				Amount: recurdiscover.AmountModel{Typical: 638},
			},
		}, txns, rates)
		if got.Amount != -990 || got.Currency != "JPY" {
			t.Fatalf("got %v, want -990 JPY", got)
		}
	})

	t.Run("base currency stays in base", func(t *testing.T) {
		txns := []domain.Transaction{{ID: "u1", Date: now, Amount: money.New(-1000, "USD")}}
		got := CandidateAmount(recurdiscover.Candidate{
			Direction: recurdiscover.Out,
			Evidence:  recurdiscover.Evidence{TxnIDs: []string{"u1"}, Amount: recurdiscover.AmountModel{Typical: 1000}},
		}, txns, rates)
		if got.Amount != -1000 || got.Currency != "USD" {
			t.Fatalf("got %v, want -1000 USD", got)
		}
	})

	t.Run("mixed currencies fall back to base", func(t *testing.T) {
		txns := []domain.Transaction{
			{ID: "j1", Date: now, Amount: money.New(-990, "JPY")},
			{ID: "e1", Date: now, Amount: money.New(-500, "EUR")},
		}
		got := CandidateAmount(recurdiscover.Candidate{
			Direction: recurdiscover.Out,
			Evidence:  recurdiscover.Evidence{TxnIDs: []string{"j1", "e1"}, Amount: recurdiscover.AmountModel{Typical: 638}},
		}, txns, rates)
		if got.Amount != -638 || got.Currency != "USD" {
			t.Fatalf("got %v, want -638 USD", got)
		}
	})

	t.Run("missing rate falls back to base", func(t *testing.T) {
		txns := []domain.Transaction{{ID: "g1", Date: now, Amount: money.New(-500, "GBP")}}
		got := CandidateAmount(recurdiscover.Candidate{
			Direction: recurdiscover.Out,
			Evidence:  recurdiscover.Evidence{TxnIDs: []string{"g1"}, Amount: recurdiscover.AmountModel{Typical: 600}},
		}, txns, rates)
		if got.Amount != -600 || got.Currency != "USD" {
			t.Fatalf("got %v, want -600 USD", got)
		}
	})

	t.Run("empty evidence uses typical amount in base", func(t *testing.T) {
		got := CandidateAmount(recurdiscover.Candidate{
			Direction: recurdiscover.In,
			Evidence:  recurdiscover.Evidence{Amount: recurdiscover.AmountModel{Typical: 2500}},
		}, nil, currency.Rates{})
		if got.Amount != 2500 || got.Currency != "USD" {
			t.Fatalf("got %v, want 2500 USD", got)
		}
	})
}
