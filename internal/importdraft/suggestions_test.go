// SPDX-License-Identifier: MIT

package importdraft

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func TestSuggestLocalWithNotesExplainsHistoryAndKeepsP2PPending(t *testing.T) {
	cats := []domain.Category{
		{ID: "c-dining", Name: "Dining", Kind: domain.KindExpense},
		{ID: "c-food", Name: "Food", Kind: domain.KindExpense},
		{ID: "c-utils", Name: "Utilities", Kind: domain.KindExpense},
	}
	history := []domain.Transaction{
		{ID: "h1", Payee: "Corner Bistro", Desc: "Corner Bistro", CategoryID: "c-dining", Amount: money.New(-2200, "USD")},
		{ID: "h2", Payee: "Corner Bistro", Desc: "Corner Bistro", CategoryID: "c-dining", Amount: money.New(-1800, "USD")},
		{ID: "h3", Payee: "Mixed Store", Desc: "Mixed Store", CategoryID: "c-dining", Amount: money.New(-1000, "USD")},
		{ID: "h4", Payee: "Mixed Store", Desc: "Mixed Store", CategoryID: "c-food", Amount: money.New(-1200, "USD")},
	}
	userRules := []rules.Rule{
		{ID: "r1", Match: "CITY POWER", SetCategoryID: "c-utils"},
	}
	rows := []extract.Row{
		{ID: "row-hist", Description: "Corner Bistro", Amount: "-24.00"},
		{ID: "row-p2p", Description: "Zelle to Alex", Amount: "-50.00"},
		{ID: "row-conflict", Description: "Mixed Store", Amount: "-15.00"},
		{ID: "row-rule", Description: "CITY POWER BILL", Amount: "-90.00"},
	}
	got, notes := SuggestLocalWithNotes(rows, userRules, cats, history, 2)
	if got[0].Category != "Dining" || notes["row-hist"].Basis != "history" || notes["row-hist"].HistoryCount != 2 {
		t.Fatalf("history row = %+v note=%+v, want Dining from 2 past transactions", got[0], notes["row-hist"])
	}
	if got[1].Category != "" || notes["row-p2p"].Basis != "p2p" {
		t.Fatalf("p2p row = %+v note=%+v, want pending with p2p basis", got[1], notes["row-p2p"])
	}
	if got[2].Category != "" || notes["row-conflict"].Basis != "conflict" {
		t.Fatalf("conflict row = %+v note=%+v, want pending with conflict basis", got[2], notes["row-conflict"])
	}
	if got[3].Category != "Utilities" || notes["row-rule"].Basis != "rule" {
		t.Fatalf("rule row = %+v note=%+v, want Utilities from rule", got[3], notes["row-rule"])
	}
}
