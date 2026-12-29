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

func TestSystemTagsTypedOrMixedCase(t *testing.T) {
	f, api := household(t)
	// Typing system tags on Add drops them and notifies.
	d := transactions.Draft{
		ID: "new-sys", Amount: size(5_00), Payee: "Kiosk", AccountID: "checking",
		Day: day(17), CategoryID: "fun", Tags: []string{domain.ReviewTag, domain.CardPaymentTag, "ok"},
	}
	rc := done(t)(api.Add(t.Context(), d))
	got := record(t, f, kernel.Transactions, "new-sys")
	same(t, "added tags", got.Tags, []string{"ok"})
	if !slices.ContainsFunc(rc.Notices, func(n kernel.Notice) bool { return n.Code == transactions.NoticeSystemTag }) {
		t.Errorf("Add did not notify %q: %+v", transactions.NoticeSystemTag, rc.Notices)
	}

	// Bulk Change drops system tags, notifies, and keeps existing system tags on the row.
	flagged := spent("mix", "Shop", "fun", day(10), 10_00)
	flagged.Tags = []string{"Needs-Review", "prior"}
	kerneltest.Seed(t, f, kernel.Transactions, flagged)
	rc = done(t)(api.Change(t.Context(), transactions.Change{
		Transactions: refs(t, api, "mix"),
		AddTags:      []string{domain.BalanceCheckpointTag, "added"},
	}))
	got = record(t, f, kernel.Transactions, "mix")
	same(t, "bulk keeps existing system tag", got.Tags, []string{"Needs-Review", "prior", "added"})
	if !slices.ContainsFunc(rc.Notices, func(n kernel.Notice) bool { return n.Code == transactions.NoticeSystemTag }) {
		t.Errorf("Change did not notify %q: %+v", transactions.NoticeSystemTag, rc.Notices)
	}

	// Mixed-case Needs-Review waits in Review and Accept removes it.
	rv, err := api.Review(t.Context(), everything)
	if err != nil {
		t.Fatal(err)
	}
	waiting := false
	for _, row := range rv.Rows {
		for _, ref := range row.Transactions {
			if ref.ID == "mix" {
				waiting = true
			}
		}
	}
	if !waiting {
		t.Errorf("transaction with mixed-case Needs-Review did not wait in Review")
	}
	done(t)(api.Accept(t.Context(), refs(t, api, "mix")))
	got = record(t, f, kernel.Transactions, "mix")
	same(t, "accept strips mixed-case review tag", got.Tags, []string{"prior", "added"})

	// Edit drops typed system tags and notifies while keeping existing ones.
	form, err := api.Form(t.Context(), "new-sys", transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Draft.Tags = []string{"ok", domain.ReviewTag}
	rc = done(t)(api.Edit(t.Context(), form.Edit))
	got = record(t, f, kernel.Transactions, "new-sys")
	same(t, "edit tags", got.Tags, []string{"ok"})
	if !slices.ContainsFunc(rc.Notices, func(n kernel.Notice) bool { return n.Code == transactions.NoticeSystemTag }) {
		t.Errorf("Edit did not notify %q: %+v", transactions.NoticeSystemTag, rc.Notices)
	}
}
