// SPDX-License-Identifier: MIT

package syncengine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/store"
)

// resealServer takes a household sealed anew. The rules of the real one have their tests in internal/server.
type resealServer struct {
	*chainMemServer
	got   []backendrpc.ResealWorkspaceRequest
	stale bool
}

func (s *resealServer) ResealWorkspace(_ context.Context, req backendrpc.ResealWorkspaceRequest) (backendrpc.ResealWorkspaceResponse, error) {
	s.got = append(s.got, req)
	return backendrpc.ResealWorkspaceResponse{Stale: s.stale}, nil
}

// resealing is an engine that has read a log of 7 changes, three at a time.
func resealing(t *testing.T) (*Engine, *resealServer, *memStateStore, string) {
	t.Helper()
	scope := conflictcheckpoint.Scope{ServerID: "srv", AccountID: "acct", WorkspaceID: "ws"}
	srv, local, state := &resealServer{chainMemServer: newChainMemServer()}, newSQLiteLocalAdapter(t), newMemStateStore()
	seedHousehold(t, local.db)
	eng, err := New(Config{Scope: scope, DeviceID: "dev", PageLimit: 3}, srv, &fakeCipher{prefix: []byte("OLD:")}, local, state)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		if i > 0 {
			enqueue(t, eng, i)
		}
		if err := eng.SyncOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	return eng, srv, state, scope.WorkspaceID
}

func enqueue(t *testing.T, eng *Engine, i int) {
	t.Helper()
	id := fmt.Sprintf("tx-%d", i)
	err := eng.EnqueueRecords("change-"+id, []store.RecordChange{{Table: "transactions", ID: id, After: []byte(`{"id":"` + id + `"}`)}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestResealSealsEverythingWithTheNewPasscode(t *testing.T) {
	next := &fakeCipher{prefix: []byte("NEW:")}
	for name, tc := range map[string]struct {
		log  func(changes []backendrpc.BlobChange)
		want int // changes of the log that are handed over
	}{
		"all of them": {func([]backendrpc.BlobChange) {}, 7},
		"one has the new passcode already": {func(c []backendrpc.BlobChange) {
			c[4].Blob = bytes.Replace(c[4].Blob, []byte("OLD:"), []byte("NEW:"), 1)
		}, 7},
		"one cannot be read by anybody":       {func(c []backendrpc.BlobChange) { c[3].Blob = []byte("LOST:") }, 3},
		"the last one cannot be read either":  {func(c []backendrpc.BlobChange) { c[6].Blob = []byte("LOST:") }, 0},
		"the first ones were tidied away yet": {nil, 5},
	} {
		t.Run(name, func(t *testing.T) {
			eng, srv, _, ws := resealing(t)
			if tc.log != nil {
				tc.log(srv.changes[ws])
			} else {
				srv.changes[ws] = srv.changes[ws][2:]
			}
			if err := eng.Reseal(t.Context(), next, []byte("label")); err != nil {
				t.Fatal(err)
			}
			req := srv.got[0]
			if req.Head != srv.head[ws] || req.HeadHash != srv.headHash[ws] || string(req.Label) != "label" {
				t.Errorf("head %d %q, label %q", req.Head, req.HeadHash, req.Label)
			}
			if len(req.Changes) != tc.want {
				t.Fatalf("%d changes, want %d", len(req.Changes), tc.want)
			}
			for i, change := range req.Changes {
				if want := req.Head - int64(tc.want) + int64(i) + 1; change.Seq != want {
					t.Errorf("change %d has the number %d, want %d", i, change.Seq, want)
				}
			}
			for _, sealed := range append([]backendrpc.BlobChange{{Blob: req.Snapshot}, req.Mark}, req.Changes...) {
				if !bytes.HasPrefix(sealed.Blob, []byte("NEW:")) {
					t.Errorf("%.20q is not sealed with the new passcode", sealed.Blob)
				}
			}
			if opens, err := eng.NextOpens(t.Context(), next); opens || err != nil {
				t.Errorf("nothing new, but %v, %v", opens, err)
			}
			srv.changes[ws] = append(srv.changes[ws], backendrpc.BlobChange{Seq: req.Head + 1, ChangeID: "mark", Blob: req.Mark.Blob})
			srv.head[ws]++
			if opens, err := eng.NextOpens(t.Context(), next); !opens || err != nil {
				t.Errorf("the mark: %v, %v", opens, err)
			}
		})
	}
}

func TestResealWaitsForWhatThisDeviceHasNotReadOrSent(t *testing.T) {
	next := &fakeCipher{prefix: []byte("NEW:")}
	for name, tc := range map[string]struct {
		before func(t *testing.T, eng *Engine, srv *resealServer, ws string)
		want   error
		asked  bool
	}{
		"something waits here": {func(t *testing.T, eng *Engine, _ *resealServer, _ string) { enqueue(t, eng, 9) }, ErrNotYetSealed, false},
		"the log is longer":    {func(_ *testing.T, _ *Engine, srv *resealServer, ws string) { srv.head[ws]++ }, ErrNotYetSealed, false},
		"another log":          {func(_ *testing.T, _ *Engine, srv *resealServer, ws string) { srv.headHash[ws] = "other" }, ErrNotYetSealed, false},
		"longer just now":      {func(_ *testing.T, _ *Engine, srv *resealServer, _ string) { srv.stale = true }, ErrNotYetSealed, true},
		"an earlier server":    {func(_ *testing.T, eng *Engine, srv *resealServer, _ string) { eng.transport = srv.chainMemServer }, ErrCannotReseal, false},
	} {
		t.Run(name, func(t *testing.T) {
			eng, srv, _, ws := resealing(t)
			tc.before(t, eng, srv, ws)
			if err := eng.Reseal(t.Context(), next, nil); !errors.Is(err, tc.want) {
				t.Errorf("%v, want %v", err, tc.want)
			}
			if asked := len(srv.got) > 0; asked != tc.asked {
				t.Errorf("the server was asked: %v", asked)
			}
		})
	}
}

func TestNewestWithin(t *testing.T) {
	changes := []backendrpc.BlobChange{{Seq: 1, Blob: make([]byte, 5)}, {Seq: 2, Blob: make([]byte, 5)}, {Seq: 3, Blob: make([]byte, 5)}}
	for size, want := range map[int]int{0: 0, 4: 0, 5: 1, 14: 2, 15: 3, 99: 3} {
		if got := newestWithin(changes, size); len(got) != want || want > 0 && got[len(got)-1].Seq != 3 {
			t.Errorf("%d bytes: %d changes, want %d", size, len(got), want)
		}
	}
}
