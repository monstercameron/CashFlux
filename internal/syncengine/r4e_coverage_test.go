// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

func TestClassifySyncAndCipherErrors(t *testing.T) {
	cipherCases := []struct {
		name string
		err  error
		want syncstate.SyncPhase
	}{
		{"data protection", ErrDataProtectionRequired, syncstate.PhaseNeedsDataProtection},
		{"wrong passcode", ErrWrongPasscode, syncstate.PhaseLockedDifferentPasscode},
		{"locked", ErrDatasetLocked, syncstate.PhaseLocked},
		{"other", errors.New("boom"), syncstate.PhaseError},
	}
	for _, tc := range cipherCases {
		if got := classifyCipherError(tc.err); got != tc.want {
			t.Errorf("classifyCipherError(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}

	syncCases := []struct {
		name string
		err  error
		want syncstate.SyncPhase
	}{
		{"data protection", ErrDataProtectionRequired, syncstate.PhaseNeedsDataProtection},
		{"wrong passcode", ErrWrongPasscode, syncstate.PhaseLockedDifferentPasscode},
		{"locked", ErrDatasetLocked, syncstate.PhaseLocked},
		{"identity unknown", ErrIdentityUnknown, syncstate.PhaseIdentityUnknown},
		{"workspace deleted", ErrWorkspaceDeleted, syncstate.PhaseWorkspaceDeleted},
		{"offline", ErrOffline, syncstate.PhaseOffline},
		{"local waiting", ErrLocalWaiting, syncstate.PhaseSyncing},
		{"newer app", ErrNewerApp, syncstate.PhaseNewerApp},
		{"store newer", store.ErrNewer, syncstate.PhaseNewerApp},
		{"other", errors.New("network flake"), syncstate.PhaseError},
	}
	for _, tc := range syncCases {
		if got := classifySyncError(tc.err); got != tc.want {
			t.Errorf("classifySyncError(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRewindToResetsCursorState(t *testing.T) {
	cur := WorkspaceCursor{
		AppliedSeq:           12,
		AppliedHash:          "h12",
		AckedChangeIDs:       []string{"c1", "c2"},
		Ahead:                []string{"c13"},
		SnapshotSeq:          10,
		ChangesSinceSnapshot: 2,
	}
	cur.rewindTo(5)
	if cur.AppliedSeq != 5 || cur.AppliedHash != "" || len(cur.AckedChangeIDs) != 0 || len(cur.Ahead) != 0 || cur.SnapshotSeq != 0 || cur.ChangesSinceSnapshot != 0 {
		t.Fatalf("after rewindTo(5): %+v", cur)
	}
	cur.AckedChangeIDs = []string{"c6"}
	cur.rewindToHash(3, "h3")
	if cur.AppliedSeq != 3 || cur.AppliedHash != "h3" || len(cur.AckedChangeIDs) != 0 {
		t.Fatalf("after rewindToHash(3, h3): %+v", cur)
	}
}

type deletedWorkspaceTransport struct {
	Transport
	err error
}

func (d deletedWorkspaceTransport) ListChanges(context.Context, backendrpc.ListChangesRequest) (backendrpc.ListChangesResponse, error) {
	return backendrpc.ListChangesResponse{}, d.err
}

func (d deletedWorkspaceTransport) GetSnapshot(context.Context, backendrpc.GetSnapshotRequest) (backendrpc.GetSnapshotResponse, error) {
	return backendrpc.GetSnapshotResponse{}, d.err
}

func TestWorkspaceDeletedStopsRetryAndReturnsSentinel(t *testing.T) {
	scope := conflictcheckpoint.Scope{ServerID: "srv", AccountID: "acc", WorkspaceID: "ws-del"}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"reason code", &rpcprotocol.Error{Code: "FailedPrecondition", Reason: "WORKSPACE_DELETED", Message: "precondition failed"}},
		{"message text", &rpcprotocol.Error{Code: "FailedPrecondition", Message: "workspace has been deleted"}},
		{"sentinel", ErrWorkspaceDeleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := deletedWorkspaceTransport{Transport: newMemBlobSyncServer(), err: tc.err}
			eng, err := New(Config{Scope: scope, DeviceID: "dev-2"}, tr, &fakeCipher{}, newSQLiteLocalAdapter(t), newMemStateStore())
			if err != nil {
				t.Fatal(err)
			}
			err = eng.SyncOnce(context.Background())
			if !errors.Is(err, ErrWorkspaceDeleted) {
				t.Fatalf("SyncOnce err = %v, want ErrWorkspaceDeleted", err)
			}
			st := eng.Status()
			if st.Phase != syncstate.PhaseWorkspaceDeleted || !st.NextRetryAt.IsZero() {
				t.Fatalf("status = %+v, want PhaseWorkspaceDeleted with no retry", st)
			}
			if _, _, _, fErr := eng.FetchRemote(context.Background()); !errors.Is(fErr, ErrWorkspaceDeleted) {
				t.Fatalf("FetchRemote err = %v, want ErrWorkspaceDeleted", fErr)
			}
		})
	}
}

type failingExportLocal struct {
	LocalDataset
	err error
}

func (f failingExportLocal) ExportRedactedJSON() ([]byte, error) {
	return nil, f.err
}

func TestInitialSyncReportsExportFailure(t *testing.T) {
	wantErr := errors.New("disk read failed")
	scope := conflictcheckpoint.Scope{ServerID: "srv", AccountID: "acc", WorkspaceID: "ws-exp"}
	local := failingExportLocal{LocalDataset: newSQLiteLocalAdapter(t), err: wantErr}
	eng, err := New(Config{Scope: scope, DeviceID: "dev-1"}, newMemBlobSyncServer(), &fakeCipher{}, local, newMemStateStore())
	if err != nil {
		t.Fatal(err)
	}
	err = eng.SyncOnce(context.Background())
	if !errors.Is(err, wantErr) {
		t.Fatalf("SyncOnce err = %v, want wrapping %v", err, wantErr)
	}
	if st := eng.Status(); st.Phase == syncstate.PhaseSynced {
		t.Fatalf("status unexpectedly reported PhaseSynced after initial export failure: %+v", st)
	}
}
