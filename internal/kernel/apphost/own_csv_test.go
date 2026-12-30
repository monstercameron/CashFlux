// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txncsv"
)

// TestOwnListOnDocuments: the list of payments that CashFlux saves is read on Documents without a question about its
// text, whatever a payment says about itself.
func TestOwnListOnDocuments(t *testing.T) {
	e := newC52Env(t, filesDay(59))
	if _, err := e.host.Accounts.Add(e.ctx, accounts.Draft{ID: "A", Start: &accounts.Start{Amount: money.New(100_00, "USD")},
		Details: accountedit.Details{Name: "Everyday", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID}}); err != nil {
		t.Fatal(err)
	}
	listed := map[string]domain.Transaction{
		"Corner shop":        {Payee: "Corner shop", Desc: "Milk"},
		"Card payment 4711":  {Desc: "Card payment 4711"},
		"=1+1 party":         {Payee: "=1+1 party"},
		"Food / Groceries":   {CategoryID: "groceries"},
		"Savings":            {TransferAccountID: "savings"},
		"For the neighbours": {Note: "For the neighbours"},
		"Everyday":           {},
	}
	var all []domain.Transaction
	for _, p := range listed {
		p.ID, p.AccountID, p.Date = fmt.Sprint("p", len(all)), "A", filesDay(len(all))
		p.Amount = money.New(-int64(10_00+len(all)), "USD")
		all = append(all, p)
	}
	raw, err := txncsv.Write(all, txncsv.Names{Accounts: map[string]string{"A": "Everyday", "savings": "Savings"},
		Categories: map[string]string{"groceries": "Groceries"}, CategoryPaths: map[string]string{"groceries": "Food / Groceries"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	read, err := e.host.Documents.Read(e.ctx, "own", documents.File{Name: "own.csv", AccountID: "A", Data: raw})
	if err != nil {
		t.Fatal(err)
	}
	review, err := e.host.Documents.Review(e.ctx, read.ImportID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range review.Lines.Need {
		t.Errorf("asked about %q: %s %s", line.Text, line.Doubt, line.Problem)
	}
	for _, line := range review.Lines.New {
		if _, ok := listed[line.Text]; !ok {
			t.Errorf("a payment is called %q", line.Text)
		}
		delete(listed, line.Text)
	}
	if len(listed) > 0 {
		t.Errorf("not there: %v", listed)
	}
}
