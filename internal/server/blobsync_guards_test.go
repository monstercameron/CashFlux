// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// syncedHousehold is the household "home" of the user "u" with changes that arrived at a time.
func syncedHousehold(t *testing.T, changes int, at time.Time) (*BlobSyncService, *Store) {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	batch := make([]storedChange, changes)
	for i := range batch {
		batch[i] = storedChange{ChangeID: fmt.Sprint("c", i+1), DeviceID: "d", Blob: fmt.Appendf(nil, "sealed %d", i+1)}
	}
	if _, _, _, _, err := s.appendBlobChanges(t.Context(), "u", "home", batch, nil, "", nil, "", at); err != nil {
		t.Fatal(err)
	}
	return NewBlobSyncService(s, Config{}), s
}

// Old changes go once a copy has them. What the copy does not have stays, however old it is: a device that
// was away for months has nowhere else to get it from.
func TestAnOldChangeStaysUntilACopyHasIt(t *testing.T) {
	now := time.Now().UTC()
	svc, _ := syncedHousehold(t, 5, now.AddDate(-1, 0, 0))
	ctx := blobSyncContext("u")
	put, err := svc.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "home", CoversSeq: 3, Blob: []byte("copy of 3")})
	if err != nil || !put.Accepted {
		t.Fatal(put, err)
	}
	copied, err := svc.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "home"})
	if err != nil || copied.CoversSeq != 3 {
		t.Fatal(copied, err)
	}
	rest, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "home", Since: copied.CoversSeq})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest.Changes) != 2 || string(rest.Changes[0].Blob) != "sealed 4" || string(rest.Changes[1].Blob) != "sealed 5" {
		t.Errorf("after the copy come %+v, want the changes 4 and 5", rest.Changes)
	}
	all, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "home"})
	if err != nil || len(all.Changes) != 2 {
		t.Errorf("%d changes are left (%v), want 2: what a copy has does not stay for ever", len(all.Changes), err)
	}
}

// The newest three copies stay, and a copy of less than there is already changes nothing.
func TestTheNewestCopiesStay(t *testing.T) {
	svc, store := syncedHousehold(t, 6, time.Now().UTC())
	ctx := blobSyncContext("u")
	for covers := int64(1); covers <= 5; covers++ {
		if put, err := svc.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "home", CoversSeq: covers, Blob: fmt.Appendf(nil, "copy of %d", covers)}); err != nil || !put.Accepted {
			t.Fatal(covers, put, err)
		}
	}
	for _, covers := range []int64{1, 4, 5} {
		if put, err := svc.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "home", CoversSeq: covers, Blob: []byte("older")}); err != nil || put.Accepted {
			t.Errorf("a copy of %d after one of 5: accepted %v, %v", covers, put.Accepted, err)
		}
	}
	got, err := svc.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "home"})
	if err != nil || got.CoversSeq != 5 || string(got.Blob) != "copy of 5" {
		t.Errorf("the newest copy is %+v, %v", got, err)
	}
	var kept, oldest int64
	if err := store.db.QueryRow(`SELECT COUNT(*), MIN(covers_seq) FROM ws_snapshot`).Scan(&kept, &oldest); err != nil || kept != 3 || oldest != 3 {
		t.Errorf("%d copies are kept, the oldest of %d (%v), want those of 3, 4 and 5", kept, oldest, err)
	}
}

// Large changes come in several answers that together have all of them.
func TestLargeChangesComeInSeveralAnswers(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var batch []storedChange
	for i := range 4 {
		batch = append(batch, storedChange{ChangeID: fmt.Sprint(i), DeviceID: "d", Blob: make([]byte, 3<<20)})
	}
	if _, _, _, _, err := s.appendBlobChanges(t.Context(), "u", "home", batch, nil, "", nil, "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	svc := NewBlobSyncService(s, Config{})
	since, answers := int64(0), 0
	for {
		got, err := svc.ListChanges(blobSyncContext("u"), backendrpc.ListChangesRequest{Workspace: "home", Since: since})
		if err != nil || len(got.Changes) == 0 {
			t.Fatal(since, len(got.Changes), err)
		}
		size := 0
		for _, c := range got.Changes {
			if c.Seq != since+1 {
				t.Fatalf("change %d follows %d", c.Seq, since)
			}
			since, size = c.Seq, size+len(c.Blob)
		}
		if answers++; size > 4<<20 {
			t.Errorf("answer %d has %d bytes", answers, size)
		}
		if since == got.Head {
			break
		}
	}
	if since != 4 || answers != 4 {
		t.Errorf("%d answers up to change %d, want 4 up to 4", answers, since)
	}
}

// Nobody gets anything of a household that was deleted, and nobody writes to it.
func TestADeletedHouseholdGivesAndTakesNothing(t *testing.T) {
	svc, _ := syncedHousehold(t, 1, time.Now().UTC())
	ctx := blobSyncContext("u")
	key, err := svc.PutKeyring(ctx, backendrpc.PutKeyringRequest{Workspace: "home", Blob: []byte("key")})
	if err != nil || !key.Updated {
		t.Fatal(key, err)
	}
	if put, err := svc.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "home", CoversSeq: 1, Blob: []byte("copy")}); err != nil || !put.Accepted {
		t.Fatal(put, err)
	}
	if gone, err := svc.DeleteWorkspace(ctx, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "home"}); err != nil || !gone.Deleted {
		t.Fatal(gone, err)
	}
	for name, ask := range map[string]func() error{
		"changes": func() error {
			_, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "home"})
			return err
		},
		"the copy": func() error {
			_, err := svc.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "home"})
			return err
		},
		"the keys": func() error {
			_, err := svc.GetKeyring(ctx, backendrpc.GetKeyringRequest{Workspace: "home"})
			return err
		},
		"new keys": func() error {
			_, err := svc.PutKeyring(ctx, backendrpc.PutKeyringRequest{Workspace: "home", ExpectedVersion: key.Version, Blob: []byte("other")})
			return err
		},
		"a new copy": func() error {
			_, err := svc.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "home", CoversSeq: 1, Blob: []byte("x")})
			return err
		},
		"a change": func() error {
			_, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: "home", Changes: []backendrpc.BlobChange{{ChangeID: "n", DeviceID: "d", Blob: []byte("x")}}})
			return err
		},
	} {
		if err := ask(); status.Code(err) != codes.FailedPrecondition {
			t.Errorf("%s of a deleted household: %v", name, err)
		}
	}
}

// Whoever may only look cannot delete the household for everybody.
func TestAViewerDeletesNoHousehold(t *testing.T) {
	svc, store := syncedHousehold(t, 1, time.Now().UTC())
	if err := store.UpsertUser(User{ID: "u", Provider: "local", Subject: "u", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE users SET role = ? WHERE id = 'u'`, RoleViewer); err != nil {
		t.Fatal(err)
	}
	ctx := blobSyncContext("u")
	if _, err := svc.DeleteWorkspace(ctx, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "home"}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("deleting: %v", err)
	}
	if got, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "home"}); err != nil || len(got.Changes) != 1 {
		t.Errorf("the household has %d changes, %v", len(got.Changes), err)
	}
}

// One account listens a limited number of times at once, and gets a place back when it stops.
func TestAnAccountListensALimitedNumberOfTimes(t *testing.T) {
	svc := NewBlobSyncService(nil, Config{GRPCMaxStreamsPerUser: 2})
	_, stop, err := svc.subscribeWatcher("u", "home")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.subscribeWatcher("u", "other"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.subscribeWatcher("u", "home"); status.Code(err) != codes.ResourceExhausted {
		t.Errorf("a third time: %v", err)
	}
	if _, _, err := svc.subscribeWatcher("somebody else", "home"); err != nil {
		t.Errorf("somebody else: %v", err)
	}
	stop()
	stop() // does nothing more
	if _, _, err := svc.subscribeWatcher("u", "home"); err != nil {
		t.Errorf("after one stopped: %v", err)
	}
	if _, _, err := svc.subscribeWatcher("u", "home"); status.Code(err) != codes.ResourceExhausted {
		t.Errorf("after one stopped, two more: %v", err)
	}
}
