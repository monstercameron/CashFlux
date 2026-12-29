// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// resealRig is a server with a household of four changes, two copies and a name, all sealed with "old".
type resealRig struct {
	*testing.T
	store *Store
	svc   *BlobSyncService
	file  string
}

const anew = "home"

func newResealRig(t *testing.T) *resealRig {
	t.Helper()
	file := filepath.Join(t.TempDir(), "sync.db")
	s, err := OpenStore(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	r := &resealRig{t, s, NewBlobSyncService(s, Config{}), file}
	r.put("old name", 0)
	for i := range 4 {
		r.append(fmt.Sprintf("c%d", i+1), fmt.Sprintf("old %d", i+1), nil)
	}
	for _, covers := range []int64{1, 2} {
		if got, err := r.svc.PutSnapshot(blobSyncContext("u"), backendrpc.PutSnapshotRequest{Workspace: anew, CoversSeq: covers, Blob: sealedBlob(t, "old copy")}); err != nil || !got.Accepted {
			t.Fatalf("copy: %+v, %v", got, err)
		}
	}
	return r
}

func (r *resealRig) put(name string, seen int64) error {
	_, err := r.svc.PutWorkspace(blobSyncContext("u"), backendrpc.PutSealedWorkspaceRequest{ID: anew, Label: sealedBlob(r.T, name), Seen: seen})
	return err
}

func (r *resealRig) append(id, text string, base *int64) backendrpc.AppendChangesResponse {
	r.Helper()
	got, err := r.svc.AppendChanges(blobSyncContext("u"), backendrpc.AppendChangesRequest{
		Workspace: anew, BaseSeq: base, Changes: []backendrpc.BlobChange{{ChangeID: id, DeviceID: "d", Blob: sealedBlob(r.T, text)}},
	})
	if err != nil {
		r.Fatal(err)
	}
	return got
}

func (r *resealRig) list(since int64) backendrpc.ListChangesResponse {
	r.Helper()
	got, err := r.svc.ListChanges(blobSyncContext("u"), backendrpc.ListChangesRequest{Workspace: anew, Since: since})
	if err != nil {
		r.Fatal(err)
	}
	return got
}

// request seals the household anew and hands in the last n changes.
func (r *resealRig) request(n int) backendrpc.ResealWorkspaceRequest {
	r.Helper()
	now := r.list(0)
	req := backendrpc.ResealWorkspaceRequest{
		Workspace: anew, Head: now.Head, HeadHash: now.HeadHash, Mark: backendrpc.BlobChange{ChangeID: "mark", DeviceID: "d", Blob: sealedBlob(r.T, "new mark")},
		Snapshot: sealedBlob(r.T, "new copy"), Label: sealedBlob(r.T, "new name"),
	}
	for _, change := range now.Changes[len(now.Changes)-n:] {
		req.Changes = append(req.Changes, backendrpc.BlobChange{Seq: change.Seq, Blob: sealedBlob(r.T, fmt.Sprintf("new %d", change.Seq))})
	}
	return req
}

func (r *resealRig) reseal(req backendrpc.ResealWorkspaceRequest) backendrpc.ResealWorkspaceResponse {
	r.Helper()
	got, err := r.svc.ResealWorkspace(blobSyncContext("u"), req)
	if err != nil {
		r.Fatal(err)
	}
	return got
}

func TestResealReplacesEverything(t *testing.T) {
	r := newResealRig(t)
	before := r.list(0)
	got := r.reseal(r.request(3))
	if got.Stale || got.Head != 5 || got.HeadHash == "" {
		t.Fatalf("%+v", got)
	}
	// A device that has read the first change goes on from there: numbers, ids and hashes are as they were.
	after := r.list(1)
	if after.Head != 5 || after.HeadHash != got.HeadHash || after.SinceHash != before.Changes[0].ChainHash || len(after.Changes) != 4 {
		t.Fatalf("%+v", after)
	}
	for i, change := range after.Changes[:3] {
		was := before.Changes[i+1]
		if change.Seq != was.Seq || change.ChangeID != was.ChangeID || change.ChainHash != was.ChainHash || !bytes.Equal(change.Blob, sealedBlob(t, fmt.Sprintf("new %d", change.Seq))) {
			t.Errorf("change %d: %+v", i, change)
		}
	}
	snap, err := r.svc.GetSnapshot(blobSyncContext("u"), backendrpc.GetSnapshotRequest{Workspace: anew})
	if err != nil || snap.CoversSeq != 4 || snap.CoversHash != before.HeadHash || !bytes.Equal(snap.Blob, sealedBlob(t, "new copy")) {
		t.Errorf("copy %+v, %v", snap, err)
	}
	// Nothing of before is in any table, nor in the file.
	if left := contentsOf(t, r.store, "u", anew); left["change_log"] != 4 || left["ws_snapshot"] != 1 {
		t.Errorf("the server holds %v", left)
	}
	if err := r.store.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(r.file)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"old 1", "old 2", "old 3", "old 4", "old copy", "old name"} {
		if bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString([]byte(text+"-tag-of-16-bytes")))) {
			t.Errorf("the file still has %q", text)
		}
	}
}

func TestResealTwiceIsOnce(t *testing.T) {
	r := newResealRig(t)
	req := r.request(4)
	first := r.reseal(req)
	at := int64(5)
	r.append("later", "new later", &at)
	if again := r.reseal(req); again.Stale || again.Head != 6 {
		t.Errorf("the first said %+v, the second %+v", first, again)
	}
	if now := r.list(0); now.Head != 6 || len(now.Changes) != 6 {
		t.Errorf("%d changes up to %d", len(now.Changes), now.Head)
	}
}

func TestResealOnlyOfWhatTheDeviceHasRead(t *testing.T) {
	r := newResealRig(t)
	req := r.request(4)
	r.append("another", "old another", nil)
	if got := r.reseal(req); !got.Stale {
		t.Errorf("%+v", got)
	}
	if now := r.list(0); now.Head != 5 || !bytes.Equal(now.Changes[4].Blob, sealedBlob(t, "old another")) || !bytes.Equal(now.Changes[0].Blob, sealedBlob(t, "old 1")) {
		t.Errorf("a refused one changed something: %+v", now)
	}
	req = r.request(5) // the first change is tidied away meanwhile
	if _, err := r.store.db.Exec(`DELETE FROM change_log WHERE seq=1`); err != nil {
		t.Fatal(err)
	}
	if got := r.reseal(req); !got.Stale || contentsOf(t, r.store, "u", anew)["ws_snapshot"] != 2 {
		t.Errorf("%+v", got)
	}
}

// Whoever has not read the mark could still seal with the passcode of before.
func TestAfterAResealTheServerTakesOnlyWhatFollowsTheMark(t *testing.T) {
	r := newResealRig(t)
	r.reseal(r.request(4))
	four, five := int64(4), int64(5)
	if got := r.append("late", "old late", nil); !got.Stale {
		t.Error("it took a change of a device that says nothing")
	}
	if got := r.append("late", "old late", &four); !got.Stale {
		t.Error("it took a change of a device that has not read the mark")
	}
	if got := r.append("c2", "old 2", &four); got.Stale || got.Seqs[0] != 2 {
		t.Errorf("one that it has already: %+v", got)
	}
	if got := r.append("late", "new late", &five); got.Stale {
		t.Error("it refused a change of a device that has read the mark")
	}
	if err := r.put("old name", 4); status.Code(err) != codes.Aborted {
		t.Errorf("a name of before: %v", err)
	}
	if err := r.put("new name", 6); err != nil {
		t.Error(err)
	}
}

func TestResealRefuses(t *testing.T) {
	r := newResealRig(t)
	for name, spoil := range map[string]func(*backendrpc.ResealWorkspaceRequest){
		"no workspace":        func(q *backendrpc.ResealWorkspaceRequest) { q.Workspace = " " },
		"no mark":             func(q *backendrpc.ResealWorkspaceRequest) { q.Mark.ChangeID = "" },
		"no head":             func(q *backendrpc.ResealWorkspaceRequest) { q.Head = 0 },
		"a gap":               func(q *backendrpc.ResealWorkspaceRequest) { q.Changes = q.Changes[:3] },
		"an open copy":        func(q *backendrpc.ResealWorkspaceRequest) { q.Snapshot = []byte("open") },
		"an open change":      func(q *backendrpc.ResealWorkspaceRequest) { q.Changes[1].Blob = []byte("open") },
		"an open mark":        func(q *backendrpc.ResealWorkspaceRequest) { q.Mark.Blob = nil },
		"an open name":        func(q *backendrpc.ResealWorkspaceRequest) { q.Label = []byte("Family") },
		"a name that is long": func(q *backendrpc.ResealWorkspaceRequest) { q.Label = bytes.Repeat([]byte("x"), 5000) },
	} {
		req := r.request(4)
		spoil(&req)
		if got, err := r.svc.ResealWorkspace(blobSyncContext("u"), req); err == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got, err := r.svc.ResealWorkspace(blobSyncContext("somebody else"), r.request(4)); err != nil || !got.Stale {
		t.Errorf("somebody else: %+v, %v", got, err)
	}
	if now := r.list(0); now.Head != 4 {
		t.Errorf("head %d", now.Head)
	}
}
