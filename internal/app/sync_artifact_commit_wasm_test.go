// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestArtifactChangesRequireCommittedSnapshotForSync(t *testing.T) {
	if syncNeedsArtifactSnapshot([]store.RecordChange{{Table: "transactions"}}) {
		t.Fatal("ordinary transaction changes should remain incremental")
	}
	for _, change := range []store.RecordChange{
		{Table: "artifacts", ID: "added", After: []byte(`{"id":"added"}`)},
		{Table: "artifacts", ID: "deleted", Before: []byte(`{"id":"deleted"}`)},
	} {
		if !syncNeedsArtifactSnapshot([]store.RecordChange{{Table: "transactions"}, change}) {
			t.Fatalf("artifact change %s needs a snapshot containing its files", change.ID)
		}
	}
}

func TestSyncSnapshotComparisonChecksAttachmentBytes(t *testing.T) {
	client := store.EmptyDataset()
	client.Artifacts = []domain.Artifact{{ID: "file", Kind: artifacts.KindPDF, Bytes: []byte("data"), Size: 4}}
	local, err := store.Export(client)
	if err != nil {
		t.Fatal(err)
	}
	server, err := store.Import(local)
	if err != nil {
		t.Fatal(err)
	}
	server.Artifacts[0].BlobRef = &domain.BlobRef{Hash: "server-storage-hash", Size: 4}
	remote, err := store.Export(server)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := compareCompletedSyncSnapshots(local, remote); err != nil || !same {
		t.Fatalf("same file with different storage representation: same=%t err=%v", same, err)
	}
	server.Artifacts[0].Bytes = []byte("else")
	remote, _ = store.Export(server)
	if same, err := compareCompletedSyncSnapshots(local, remote); err != nil || same {
		t.Fatalf("different file bytes: same=%t err=%v", same, err)
	}
	server.Artifacts[0].Bytes = nil
	remote, _ = store.Export(server)
	if _, err := compareCompletedSyncSnapshots(local, remote); err == nil {
		t.Fatal("missing server file must not compare equal")
	}
}

func TestSyncQueueFailureDoesNotAcknowledgeAndRetriesFullSnapshot(t *testing.T) {
	a, commits := bv6dJournal(t, false)
	previous := onLocalDatasetCommitted
	t.Cleanup(func() { onLocalDatasetCommitted = previous })
	writes := 0
	onLocalDatasetCommitted = func(_ string, full bool, _ []store.RecordChange, dataset []byte) error {
		writes++
		if writes == 1 {
			return errors.New("queue storage failed")
		}
		if !full || len(dataset) == 0 {
			return errors.New("retry did not queue a full committed snapshot")
		}
		return nil
	}
	budget := a.Budgets()[0]
	budget.Limit.Amount++
	if err := a.PutBudget(budget); err != nil {
		t.Fatal(err)
	}
	done := make(chan appstate.DurableResult, 1)
	a.RequestDurable(func(result appstate.DurableResult) { done <- result })
	bv6dFinish(t, waitSOLP2Commit(t, commits))
	if result := <-done; result.Err == nil {
		t.Fatal("queue failure was acknowledged as durable")
	}
	a.RequestDurable(func(result appstate.DurableResult) { done <- result })
	bv6dFinish(t, waitSOLP2Commit(t, commits))
	if result := <-done; result.Err != nil {
		t.Fatal(result.Err)
	}
	if writes != 2 {
		t.Fatalf("got %d queue attempts", writes)
	}
}
