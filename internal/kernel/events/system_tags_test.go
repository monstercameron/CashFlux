// SPDX-License-Identifier: MIT

package events_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestEventsIgnoreSystemTagsForSuggestions(t *testing.T) {
	f, api := household(t)
	tx := spend("review-item", 7, 500, "USD")
	tx.Payee = "Cafe"
	tx.Tags = []string{domain.ReviewTag}
	kerneltest.Seed(t, f, kernel.Transactions, tx)
	// Event lasting 20 days (> shortDays) named "Review" should not match via the system tag needs-review.
	draft := events.Draft{ID: "long", Name: "Review", FirstDay: day(1), LastDay: day(20)}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	links, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.TxnLink, error) {
		return kernel.List(r, kernel.TxnLinks)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range links {
		if l.Kind == domain.TxnLinkEventTxn && l.EventID == "long" && l.HasTxn("review-item") {
			t.Errorf("event matched transaction by system tag %q: %+v", domain.ReviewTag, l)
		}
	}
}
