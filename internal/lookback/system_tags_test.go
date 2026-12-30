// SPDX-License-Identifier: MIT

package lookback_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestByTagIgnoresSystemTags(t *testing.T) {
	day := time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC)
	byTag := lookback.ByTag()
	rates := currency.Rates{Base: "USD"}
	entry := func(tags ...string) domain.Transaction {
		return domain.Transaction{
			ID: "t1", AccountID: "chk", CategoryID: "food", Date: day,
			Amount: money.New(-10_00, "USD"), Tags: tags,
		}
	}
	counter := counted.NewAsOf(nil, nil, rates, day)
	c1, _ := counter.Count(entry(domain.ReviewTag))
	parts := byTag(entry(domain.ReviewTag), c1.Lines[0])
	if len(parts) != 1 || parts[0].Key != "" {
		t.Errorf("system tag alone: got %+v, want empty key", parts)
	}
	c2, _ := counter.Count(entry(domain.ReviewTag, "coffee"))
	parts = byTag(entry(domain.ReviewTag, "coffee"), c2.Lines[0])
	if len(parts) != 1 || parts[0].Key != "coffee" {
		t.Errorf("system tag plus person tag: got %+v, want key %q", parts, "coffee")
	}
}
