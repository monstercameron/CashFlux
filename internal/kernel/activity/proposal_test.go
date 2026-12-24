// SPDX-License-Identifier: MIT

package activity_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func marshalJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func rawValue(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(marshalJSON(t, v))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func rawRecord(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func readProposalValue(t *testing.T, f fixture, key string) (domain.AIProposal, bool) {
	t.Helper()
	var found bool
	text, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		v, ok, err := kernel.Value(r, kernel.Values, key)
		found = ok
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found || text == "" {
		return domain.AIProposal{}, false
	}
	var out domain.AIProposal
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out, true
}

// An entry that holds nothing but assistant proposals offers no Undo in Activity (whether recorded
// now or by an earlier build), because conversations are not in Activity and restoring only the
// proposal would leave an orphan. Immediate undo from the command receipt still restores both.
func TestActivityProposalOnlyEntriesOfferNoUndo(t *testing.T) {
	f := newFixture(t)
	const propKey = "cashflux:proposal:p-del"
	openProposal := domain.AIProposal{
		ID:             "p-del",
		ConversationID: "c-del",
		Changes:        []domain.AIChange{{ID: "ch1"}},
	}

	// 1. Live commands: creating, declining, and deleting a conversation with a proposal.
	addID := f.do(kernel.Command{Name: "assistant.send", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Conversations, domain.Conversation{ID: "c-del", Title: "Check groceries"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, propKey, marshalJSON(t, openProposal))
	}})
	declined := openProposal
	declined.Decided = "declined"
	declineID := f.do(kernel.Command{Name: "assistant.decline", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, propKey, marshalJSON(t, declined))
	}})
	removeReceipt, err := f.Do(t.Context(), kernel.Command{Name: "assistant.remove", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		if err := kernel.ClearValue(tx, kernel.Values, propKey); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Conversations, "c-del")
		return err
	}})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Pre-existing entry written by today's version and loaded from history.
	const legacyKey = "cashflux:proposal:p-legacy"
	legacyProposal := domain.AIProposal{ID: "p-legacy", ConversationID: "c-legacy", Changes: []domain.AIChange{{ID: "ch-old"}}}
	legacyEntry := auditlog.Entry{
		ID:         "legacy-remove",
		At:         f.Now().Add(-time.Hour),
		Actor:      "user",
		Action:     "deleted",
		EntityType: "appkv",
		EntityID:   legacyKey,
		Command:    "assistant.remove",
		Needs:      "own",
		MemberID:   "member-owner",
		Changes: kernel.Describe([]kernel.Change{{
			Table:  "appkv",
			ID:     legacyKey,
			Before: rawValue(t, legacyProposal),
		}}),
	}
	kerneltest.Seed(t, f.Fixture, kernel.History, legacyEntry)

	for _, id := range []string{addID, declineID, removeReceipt.EntryID, legacyEntry.ID} {
		details := f.change(id)
		if details.Change.State != activity.Fixed {
			t.Errorf("%s: State = %q, want %q", id, details.Change.State, activity.Fixed)
		}
		plan := f.plan(id)
		if plan.Blocked != activity.Unavailable {
			t.Errorf("%s: Plan.Blocked = %q, want %q", id, plan.Blocked, activity.Unavailable)
		}
		if _, err := f.area.Undo(t.Context(), id, plan.Stamp); err == nil {
			t.Errorf("%s: Activity Undo succeeded, want refusal", id)
		}
	}

	// Nothing restored the orphaned proposals via Activity.
	if _, ok := readProposalValue(t, f, propKey); ok {
		t.Fatal("Activity undo restored removed proposal without its conversation")
	}
	if _, ok := readProposalValue(t, f, legacyKey); ok {
		t.Fatal("Activity undo restored legacy proposal without its conversation")
	}

	// Immediate receipt Undo right after removing still restores both conversation and proposal.
	if _, err := f.Undo(t.Context(), removeReceipt); err != nil {
		t.Fatalf("immediate Undo failed: %v", err)
	}
	if _, ok := get(f, kernel.Conversations, "c-del"); !ok {
		t.Fatal("immediate Undo did not restore conversation")
	}
	if got, ok := readProposalValue(t, f, propKey); !ok || got.Decided != "declined" {
		t.Fatalf("immediate Undo proposal = %+v (ok=%v), want declined", got, ok)
	}
}

// An approval that changes a transaction alongside its proposal keeps full Activity Undo: both the
// transaction and the proposal's state go back (to open), including for entries recorded by today's
// version.
func TestActivityApprovedProposalUndoRestoresTransactionAndProposal(t *testing.T) {
	t.Run("recorded_command", func(t *testing.T) {
		f := newFixture(t)
		const propKey = "cashflux:proposal:p-approve"
		txn := shopping("t-1", "Corner Market", -1250) // category "food"
		kerneltest.Seed(t, f.Fixture, kernel.Transactions, txn)

		openProposal := domain.AIProposal{
			ID:             "p-approve",
			ConversationID: "c-approve",
			Changes:        []domain.AIChange{{ID: "ch1", TransactionIDs: []string{"t-1"}, CategoryID: "cafe"}},
		}
		f.do(kernel.Command{Name: "assistant.send", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
			return kernel.SetValue(tx, kernel.Values, propKey, marshalJSON(t, openProposal))
		}})

		approved := openProposal
		approved.Decided = "approved"
		approved.Changes = []domain.AIChange{{ID: "ch1", Made: true, TransactionIDs: []string{"t-1"}, CategoryID: "cafe"}}
		ctx := kernel.Through(t.Context(), kernel.Cause{Kind: kernel.CauseAssistant, ID: "p-approve"})
		receipt, err := f.Do(ctx, kernel.Command{Name: "assistant.approve", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			updated := txn
			updated.CategoryID = "cafe"
			if err := kernel.Put(tx, kernel.Transactions, updated); err != nil {
				return err
			}
			return kernel.SetValue(tx, kernel.Values, propKey, marshalJSON(t, approved))
		}})
		if err != nil {
			t.Fatal(err)
		}

		if details := f.change(receipt.EntryID); details.Change.State != activity.Possible {
			t.Fatalf("approve State = %q, want %q", details.Change.State, activity.Possible)
		}
		if plan := f.plan(receipt.EntryID); plan.Blocked != activity.NotBlocked {
			t.Fatalf("approve Plan.Blocked = %q, want empty", plan.Blocked)
		}

		f.undo(receipt.EntryID)

		gotTxn, ok := get(f, kernel.Transactions, "t-1")
		if !ok || gotTxn.CategoryID != "food" {
			t.Fatalf("after Activity undo transaction = %+v (ok=%v), want category food", gotTxn, ok)
		}
		gotProp, ok := readProposalValue(t, f, propKey)
		if !ok || gotProp.Decided != "" || gotProp.Changes[0].Made {
			t.Fatalf("after Activity undo proposal = %+v (ok=%v), want open and Made=false", gotProp, ok)
		}
	})

	t.Run("recorded_in_earlier_form", func(t *testing.T) {
		f := newFixture(t)
		const propKey = "cashflux:proposal:p-existing"
		beforeTxn := shopping("t-2", "Roastery", -600) // category "food"
		afterTxn := beforeTxn
		afterTxn.CategoryID = "cafe"

		openProposal := domain.AIProposal{
			ID:             "p-existing",
			ConversationID: "c-existing",
			Changes:        []domain.AIChange{{ID: "ch1", TransactionIDs: []string{"t-2"}, CategoryID: "cafe"}},
		}
		approvedProposal := openProposal
		approvedProposal.Decided = "approved"
		approvedProposal.Changes = []domain.AIChange{{ID: "ch1", Made: true, TransactionIDs: []string{"t-2"}, CategoryID: "cafe"}}

		// Seed current state as left by an approval from today's version.
		kerneltest.Seed(t, f.Fixture, kernel.Transactions, afterTxn)
		f.Store.Write(t, "appkv", propKey, marshalJSON(t, approvedProposal))
		entry := auditlog.Entry{
			ID:         "existing-approve",
			At:         f.Now().Add(-2 * time.Hour),
			Actor:      "user",
			Action:     "updated",
			EntityType: "transaction",
			EntityID:   "t-2",
			Summary:    "Roastery",
			Command:    "assistant.approve",
			Needs:      "records",
			MemberID:   "member-owner",
			Cause:      string(kernel.CauseAssistant),
			CauseID:    "p-existing",
			Changes: kernel.Describe([]kernel.Change{
				{Table: kernel.Transactions.Table(), ID: "t-2", Before: rawRecord(t, beforeTxn), After: rawRecord(t, afterTxn)},
				{Table: "appkv", ID: propKey, Before: rawValue(t, openProposal), After: rawValue(t, approvedProposal)},
			}),
		}
		kerneltest.Seed(t, f.Fixture, kernel.History, entry)

		if details := f.change(entry.ID); details.Change.State != activity.Possible {
			t.Fatalf("existing approve State = %q, want %q", details.Change.State, activity.Possible)
		}
		f.undo(entry.ID)

		gotTxn, ok := get(f, kernel.Transactions, "t-2")
		if !ok || gotTxn.CategoryID != "food" {
			t.Fatalf("after Activity undo transaction = %+v (ok=%v), want category food", gotTxn, ok)
		}
		gotProp, ok := readProposalValue(t, f, propKey)
		if !ok || gotProp.Decided != "" || gotProp.Changes[0].Made {
			t.Fatalf("after Activity undo proposal = %+v (ok=%v), want open and Made=false", gotProp, ok)
		}
	})
}
