// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// Where a transaction comes from is what started the command, and it stays when somebody edits it. What
// the assistant added names the member who agreed.
func TestSourceIsWhatStartedTheCommand(t *testing.T) {
	f, api := household(t)
	owner := f.Identity.Actor().MemberID
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: owner, Name: "Robin"})
	for kind, want := range map[kernel.CauseKind]struct{ source, agreed string }{
		"":                    {source: string(domain.TxnSourceManual)},
		kernel.CauseAssistant: {source: string(domain.TxnSourceAssistant), agreed: "Robin"},
		kernel.CauseImport:    {source: string(domain.TxnSourceImported)},
		kernel.CauseWorkflow:  {},
		kernel.CauseRule:      {},
	} {
		id, ctx := "new-"+string(kind), t.Context()
		if kind != "" {
			ctx = kernel.Through(ctx, kernel.Cause{Kind: kind, ID: "x"})
		}
		done(t)(api.Add(ctx, transactions.Draft{ID: id, Amount: size(9_50), Payee: "Cinema", CategoryID: "fun", AccountID: "checking", Day: day(17)}))
		check := func(when string) {
			t.Helper()
			got, err := api.Transaction(t.Context(), id)
			if err != nil || string(got.Source) != want.source || got.AgreedBy != want.agreed {
				t.Errorf("%q %s: from %q, agreed by %q, %v", kind, when, got.Source, got.AgreedBy, err)
			}
		}
		check("added")
		form, err := api.Form(t.Context(), id, transactions.Seed{})
		if err != nil {
			t.Fatal(err)
		}
		form.Edit.Note, form.Edit.CategoryID = "with Sam", "fun"
		done(t)(api.Edit(t.Context(), form.Edit))
		check("edited")
	}
	// Nobody noted where this one came from, and nobody says that it was typed.
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "early", AccountID: "checking", Date: day(3), Payee: "Kiosk", Desc: "Kiosk", Amount: usd(-2_00)})
	if got, err := api.Transaction(t.Context(), "early"); err != nil || got.Source != "" || got.AgreedBy != "" {
		t.Errorf("from %q, %v", got.Source, err)
	}
}
