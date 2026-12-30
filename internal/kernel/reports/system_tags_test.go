// SPDX-License-Identifier: MIT

package reports_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

func TestReportsHideSystemTags(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	tx := paid("Cafe", on(3, 5), -20_00, "food")
	tx.ID, tx.AccountID = "sys-only", "chk"
	tx.Tags = []string{domain.ReviewTag, domain.CardPaymentTag}
	kerneltest.Seed(t, f, kernel.Transactions, tx)

	api := reports.New(f.Kernel)
	p := page(t, api, march)
	if slices.ContainsFunc(p.Ways, func(w reports.Way) bool { return w.By == reports.ByTag }) {
		t.Errorf("ByTag offered when only system tags exist: %+v", p.Ways)
	}

	// Adding a charge with both a system tag and a person tag lists only the person tag.
	tx2 := paid("Roaster", on(3, 6), -15_00, "food")
	tx2.ID, tx2.AccountID = "mixed", "chk"
	tx2.Tags = []string{domain.ReviewTag, "coffee"}
	kerneltest.Seed(t, f, kernel.Transactions, tx2)
	view := march
	view.By = reports.ByTag
	byTag := page(t, api, view)
	for _, row := range byTag.Went.Lines {
		if row.ID == "tag:"+domain.ReviewTag || row.ID == "tag:"+domain.CardPaymentTag || row.ID == "tag:\n" {
			t.Errorf("ByTag listed unexpected row %+v", row)
		}
	}
	if !slices.ContainsFunc(byTag.Went.Lines, func(row reports.Line) bool { return row.ID == "tag:coffee" && row.Amount == usd(15_00) }) {
		t.Errorf("ByTag missing coffee $15.00: %+v", byTag.Went.Lines)
	}
}
