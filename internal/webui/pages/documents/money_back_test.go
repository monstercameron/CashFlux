// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/rules"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
)

// A refund that a rule files under a category for spending says that it is money back, and a person can say in
// the form of the line that it is income.
func TestTheReviewShowsMoneyBackAndLetsItBeIncome(t *testing.T) {
	f := household(t)
	kerneltest.Seed(t, f.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f.Fixture, kernel.Rules, rules.Rule{ID: "back", Match: "Corner", SetCategoryID: "food"})
	s := f.Open(t, "/documents", "/documents?open=new&account=checking", page.Page(documents.New(f.Kernel)), page.Copy)
	s.Fill("Lines from your bank, a receipt or an order", "Date,Description,Amount\n2026-07-05,Corner Refund,12.00\n2026-07-06,Bakery,-4.00\n")
	s.Press("button", "Read this text")
	shows(s, "Corner Refund", "Money back")
	s.Press("link", "Corner Refund")
	shows(s, "It lowers what you spent in this category. Switch it off if it is income.")
	s.Press("switch", "Money back")
	s.Press("button", "Save line")
	hides(s, "Money back")
	area := documents.New(f.Kernel)
	review, err := area.Review(t.Context(), onlyImport(t, area))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range review.Lines.New {
		if line.MoneyBack || line.Text == "Corner Refund" && line.CategoryID != "food" {
			t.Errorf("got %+v", line)
		}
	}
}
