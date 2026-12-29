// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func TestSystemTagsHiddenFromDetailsChoicesSearchAndForm(t *testing.T) {
	f, api := household(t)
	flagged := spent("flagged", "Blue Bottle", "food", day(10), 12_00)
	flagged.Tags = []string{"coffee", domain.ReviewTag, domain.CardPaymentTag}
	corr := spent("corr", "Balance correction", "", day(11), 5_00)
	corr.CategoryID = ""
	corr.BalanceCheckpointAt = day(11)
	corr.ExcludeFromReports = true
	corr.Source = domain.TxnSourceManual
	corr.Tags = []string{domain.BalanceCheckpointTag}
	kerneltest.Seed(t, f, kernel.Transactions, flagged, corr)

	det := details(t, api, "flagged")
	same(t, "details tags", det.Tags, []string{"coffee"})

	corrDet := details(t, api, "corr")
	same(t, "correction tags", corrDet.Tags, []string(nil))
	same(t, "correction source", corrDet.Source, transactions.Source(""))

	page, err := api.Page(t.Context(), transactions.View{Time: allDays})
	if err != nil {
		t.Fatal(err)
	}
	for _, sys := range domain.SystemTags() {
		if slices.Contains(page.Choices.Tags, sys) {
			t.Errorf("Choices.Tags leaked system tag %q: %v", sys, page.Choices.Tags)
		}
		found, err := api.Page(t.Context(), transactions.View{Time: allDays, Search: sys})
		if err != nil {
			t.Fatal(err)
		}
		if found.Count != 0 {
			t.Errorf("Search(%q) matched %d rows, want 0", sys, found.Count)
		}
		byTag, err := api.Page(t.Context(), transactions.View{Time: allDays, Tags: []string{sys}})
		if err != nil {
			t.Fatal(err)
		}
		if byTag.Count != 0 {
			t.Errorf("Tags filter(%q) matched %d rows, want 0", sys, byTag.Count)
		}
	}

	form, err := api.Form(t.Context(), "flagged", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "form draft tags", form.Draft.Tags, []string{"coffee"})
	for _, sys := range domain.SystemTags() {
		if slices.Contains(form.Tags, sys) {
			t.Errorf("Form.Tags leaked system tag %q: %v", sys, form.Tags)
		}
	}
	form.Note = "edited"
	done(t)(api.Edit(t.Context(), form.Edit))
	after := record(t, f, kernel.Transactions, "flagged")
	for _, sys := range []string{domain.ReviewTag, domain.CardPaymentTag} {
		if !slices.Contains(after.Tags, sys) {
			t.Errorf("editing lost system tag %q: %v", sys, after.Tags)
		}
	}
	if !slices.Contains(after.Tags, "coffee") {
		t.Errorf("editing lost person tag coffee: %v", after.Tags)
	}

	done(t)(api.SaveTemplate(t.Context(), "tpl-flagged", "flagged"))
	tpls, err := api.Templates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(tpls) != 1 || tpls[0].ID != "tpl-flagged" {
		t.Fatalf("templates = %+v", tpls)
	}
}
