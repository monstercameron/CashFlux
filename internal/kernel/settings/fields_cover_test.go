// SPDX-License-Identifier: MIT

package settings_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCoverFieldRenameSkipsBudgetWithoutCover(t *testing.T) {
	f, api, _ := household(t)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "plain", Name: "Plain", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")},
		domain.Budget{ID: "covered", Name: "Covered", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(10000, "USD"),
			RecurringCover: &domain.RecurringCover{Custom: map[string]any{"note_key": "keep"}}},
	)
	if _, err := api.AddField(t.Context(), settings.FieldDraft{ID: "cf-cover", For: "cover", Name: "Note key", Key: "note_key", Kind: settings.FieldText}); err != nil {
		t.Fatalf("AddField: %v", err)
	}
	field := fieldOf(t, api, "cf-cover")
	if _, err := api.EditField(t.Context(), settings.FieldEdit{
		FieldDraft: settings.FieldDraft{ID: field.ID, For: "cover", Name: "Note key", Key: "note_key_new", Kind: settings.FieldText},
		Stamp:      field.Stamp,
	}); err != nil {
		t.Fatalf("EditField panicked or failed: %v", err)
	}
	if _, err := api.RemoveField(t.Context(), field.ID); err != nil {
		t.Fatalf("RemoveField panicked or failed: %v", err)
	}
}
