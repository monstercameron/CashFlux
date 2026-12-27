// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAssistantApproveTwoChangesOnSameTransaction verifies that Assistant.Approve executes all
// approved changes against one staged Together transaction so sequential changes touching the same
// transaction (categorize + merge) see staged records and stamps instead of failing with ErrConflict.
func TestAssistantApproveTwoChangesOnSameTransaction(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 15, 18, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	today := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)

	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	dev := new(household.Memory)
	host, err := New(app, Options{Device: dev, Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = host.Household.AddPerson(ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner})
	_ = dev.Choose("m1")
	_, _ = host.Categories.Add(ctx, categories.Draft{ID: "c-food", Name: "Food", Kind: categories.Spending})
	_, _ = host.Categories.Add(ctx, categories.Draft{ID: "c-coffee", Name: "Coffee", Kind: categories.Spending})
	_, _ = host.Accounts.Add(ctx, accounts.Draft{
		ID:      "a-chk",
		Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: money.New(1000_00, "USD")},
	})
	amt := money.New(8_00, "USD")
	for _, id := range []string{"t1", "t2"} {
		if _, err := host.Transactions.Add(ctx, transactions.Draft{
			ID: id, AccountID: "a-chk", CategoryID: "c-food", Payee: "Roastery", Day: today, Amount: &amt,
		}); err != nil {
			t.Fatal(err)
		}
	}

	rawProp, err := json.Marshal(domain.AIProposal{
		ID:             "prop-1",
		ConversationID: "conv-1",
		Changes: []domain.AIChange{
			{ID: "ch-cat", Says: domain.AssistantFact{Kind: string(assistant.ChangeCategory)}, TransactionIDs: []string{"t1"}, CategoryID: "c-coffee"},
			{ID: "ch-merge", Says: domain.AssistantFact{Kind: string(assistant.ChangeMerge)}, TransactionIDs: []string{"t1", "t2"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetKV("cashflux:proposal:prop-1", string(rawProp)); err != nil {
		t.Fatal(err)
	}

	prop, err := host.Assistant.Proposal(ctx, "prop-1")
	if err != nil {
		t.Fatalf("Assistant.Proposal: %v", err)
	}
	for _, ch := range prop.Changes {
		if ch.Problem != nil {
			t.Fatalf("expected change %s to be valid, got %+v", ch.ID, ch.Problem)
		}
	}
	rec, err := host.Assistant.Approve(ctx, assistant.Approval{
		ProposalID: "prop-1", ChangeIDs: []string{"ch-cat", "ch-merge"}, Stamp: prop.Stamp,
	})
	if err != nil {
		t.Fatalf("Assistant.Approve failed: %v", err)
	}
	txns := app.Transactions()
	if len(txns) != 1 || txns[0].CategoryID != "c-coffee" {
		t.Fatalf("after approve: got %d txns (%+v), want 1 txn in c-coffee", len(txns), txns)
	}
	// Undoing the single approval restores both original transactions in c-food.
	if _, err := host.Kernel.Undo(ctx, rec); err != nil {
		t.Fatalf("Undo(Approve): %v", err)
	}
	if got := app.Transactions(); len(got) != 2 {
		t.Fatalf("after Undo(Approve): got %d txns, want 2", len(got))
	}
}
