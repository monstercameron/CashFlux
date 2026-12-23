// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"path/filepath"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func int64Ptr(v int64) *int64 { return &v }

func TestBlobSyncAppendChangesExpectedHeadCheck(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	svc := NewBlobSyncService(s, Config{})
	ctx := blobSyncContext("u")

	// Empty workspace has head 0: expecting 1 must fail without writing anything.
	_, err = svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(1),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c-bad", DeviceID: "d1", Blob: []byte("a")}},
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("empty workspace expectedHead=1: code=%v err=%v, want FailedPrecondition", status.Code(err), err)
	}
	listed, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws-1", Since: 0, Limit: 10})
	if err != nil || listed.Head != 0 || len(listed.Changes) != 0 {
		t.Fatalf("after rejected append on empty workspace: head=%d len=%d err=%v", listed.Head, len(listed.Changes), err)
	}

	// ExpectedHead=0 succeeds on empty workspace -> seq 1.
	resp, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(0),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: []byte("first")}},
	})
	if err != nil || len(resp.Seqs) != 1 || resp.Seqs[0] != 1 {
		t.Fatalf("expectedHead=0 append: resp=%+v err=%v", resp, err)
	}

	// Another device advances head to 2.
	resp, err = svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(1),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c2-newer", DeviceID: "d2", Blob: []byte("newer")}},
	})
	if err != nil || len(resp.Seqs) != 1 || resp.Seqs[0] != 2 {
		t.Fatalf("expectedHead=1 append: resp=%+v err=%v", resp, err)
	}

	// Stale device still expecting head=1 is refused without appending anything.
	_, err = svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(1),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c3-stale", DeviceID: "d1", Blob: []byte("stale")}},
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("stale expectedHead=1: code=%v err=%v, want FailedPrecondition", status.Code(err), err)
	}
	listed, err = svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws-1", Since: 0, Limit: 10})
	if err != nil || listed.Head != 2 || len(listed.Changes) != 2 {
		t.Fatalf("after stale reject: head=%d len=%d err=%v, want head=2 len=2", listed.Head, len(listed.Changes), err)
	}

	// Idempotent retry of already-committed c1 succeeds even though head is now 2.
	retry, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace:    "ws-1",
		ExpectedHead: int64Ptr(0),
		Changes:      []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: []byte("first")}},
	})
	if err != nil || len(retry.Seqs) != 1 || retry.Seqs[0] != 1 {
		t.Fatalf("idempotent retry after head advance: resp=%+v err=%v", retry, err)
	}

	// Legacy client omitting ExpectedHead still appends cleanly.
	legacy, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-1",
		Changes:   []backendrpc.BlobChange{{ChangeID: "c3-legacy", DeviceID: "d3", Blob: []byte("legacy")}},
	})
	if err != nil || len(legacy.Seqs) != 1 || legacy.Seqs[0] != 3 {
		t.Fatalf("legacy append without ExpectedHead: resp=%+v err=%v", legacy, err)
	}
}
