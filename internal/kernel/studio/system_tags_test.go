// SPDX-License-Identifier: MIT

package studio_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func TestStudioFormHidesSystemTagsButKeepsMatching(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "sys1", AccountID: "bank", CategoryID: "food", Date: h.Today(), Payee: "Cafe", Amount: usd(-10_00), Tags: []string{domain.ReviewTag, domain.CardPaymentTag}},
	)
	form, err := h.Form(t.Context(), studio.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sys := range domain.SystemTags() {
		if slices.Contains(form.Tags, sys) {
			t.Errorf("studio Form offered system tag %q: %v", sys, form.Tags)
		}
	}
	if !slices.Contains(form.Tags, "Trip") {
		t.Errorf("studio Form missing person tag Trip: %v", form.Tags)
	}
	// A saved list condition naming a system tag still matches.
	shown, err := h.Preview(t.Context(), studio.Draft{
		Kind:  studio.Records,
		Title: "Needs review",
		Time:  studio.ThisMonth,
		List:  studio.List{Of: studio.Transactions, Tag: domain.ReviewTag},
	}, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(shown.Rows) != 1 {
		t.Errorf("saved list matching %q: got %d rows, want 1", domain.ReviewTag, len(shown.Rows))
	}
}
