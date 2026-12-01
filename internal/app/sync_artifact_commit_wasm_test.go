// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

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

func TestLegacyCompetingAuthorityRequiresReview(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	meta := syncMeta{AuthorityHash: "same", AuthorityAt: now.Add(-time.Minute)}
	if !competingLegacyAuthority(meta, "same", now) {
		t.Fatal("a repeated competing copy must pause")
	}
	if competingLegacyAuthority(meta, "new", now) {
		t.Fatal("a new client edit is not the same repeated assertion")
	}
	if competingLegacyAuthority(meta, "same", now.Add(3*time.Minute)) {
		t.Fatal("an old assertion must not pause an unrelated later change")
	}
	meta.AuthorityReview = true
	if !competingLegacyAuthority(meta, "same", now.Add(3*time.Hour)) {
		t.Fatal("a review decision must remain pending")
	}
}

func TestLegacyAcknowledgmentPreservesOnlyMatchingAuthority(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	previous := syncMeta{Owner: "user", Server: "server", AuthorityHash: "hash", AuthorityAt: now, AuthorityReview: true}
	ack := syncMeta{Owner: "user", Server: "server", Hash: "hash", Version: 10}
	if got := syncMetaAfterAck(previous, ack); !got.AuthorityReview || got.AuthorityHash != "hash" || !got.AuthorityAt.Equal(now) {
		t.Fatal("same acknowledged snapshot lost competing-device protection")
	}
	ack.Hash = "new"
	if got := syncMetaAfterAck(previous, ack); got.AuthorityHash != "" || got.AuthorityReview {
		t.Fatal("new client data inherited an unrelated authority marker")
	}
	ack.Hash, ack.Owner = "hash", "other"
	if got := syncMetaAfterAck(previous, ack); got.AuthorityHash != "" || got.AuthorityReview {
		t.Fatal("authority marker crossed account scope")
	}
}

func TestLegacyKeepLocalUsesCurrentClientData(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Store().Close()
	if err := app.Store().PutTransaction(domain.Transaction{ID: "latest", Desc: "current client edit"}); err != nil {
		t.Fatal(err)
	}
	item, err := refreshConflictBackupFromLive(app, queuedSyncMutation{Dataset: "older conflict copy", Hash: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(item.Dataset, "current client edit") || strings.Contains(item.Dataset, "older conflict copy") || item.Hash != datasetHash([]byte(item.Dataset)) {
		t.Fatal("keep-local used a stale saved copy")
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
