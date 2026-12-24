// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestBlobSyncChainHashMigrationAndSemantics(t *testing.T) {
	ctx := blobSyncContext("chain-user")

	t.Run("migrate from v23 backfills deterministic chain hashes and is idempotent", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "v23.db")
		st, err := OpenStore(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		svc := NewBlobSyncService(st, Config{})
		// Append two changes and a snapshot at seq 1, then simulate a v23 database by
		// dropping the v24 columns (rebuilding tables without them) and resetting version=23.
		if _, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws-mig",
			Changes: []backendrpc.BlobChange{
				{ChangeID: "c1", DeviceID: "d1", Blob: []byte("one")},
				{ChangeID: "c2", DeviceID: "d1", Blob: []byte("two")},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
			Workspace: "ws-mig", CoversSeq: 1, Blob: []byte("snap-1"),
		}); err != nil {
			t.Fatal(err)
		}
		want1 := computeChainHash("", 1, "c1", []byte("one"))
		want2 := computeChainHash(want1, 2, "c2", []byte("two"))

		// Wipe hash columns and reset schema_meta to 23 to prove backfill works on existing rows.
		if _, err := st.db.Exec(`UPDATE change_log SET chain_hash=''; UPDATE ws_head SET head_hash=''; UPDATE ws_snapshot SET covers_hash=''; UPDATE schema_meta SET version=23 WHERE id=1`); err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}

		reopened, err := OpenStore(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		if v, err := reopened.SchemaVersion(); err != nil || v != CurrentServerSchemaVersion {
			t.Fatalf("schema version = %d, %v; want %d", v, err, CurrentServerSchemaVersion)
		}
		// Re-running migrate must remain idempotent.
		if err := reopened.migrate(); err != nil {
			t.Fatalf("repeated migrate: %v", err)
		}

		svc2 := NewBlobSyncService(reopened, Config{})
		listed, err := svc2.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws-mig", Since: 1, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if listed.SinceHash != want1 || listed.HeadHash != want2 || len(listed.Changes) != 1 || listed.Changes[0].ChainHash != want2 {
			t.Fatalf("after v24 backfill: sinceHash=%q headHash=%q changes=%+v; want %q / %q", listed.SinceHash, listed.HeadHash, listed.Changes, want1, want2)
		}
		snap, err := svc2.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "ws-mig"})
		if err != nil || !snap.Found || snap.CoversHash != want1 {
			t.Fatalf("after v24 backfill snapshot: %+v, %v; want coversHash=%q", snap, err, want1)
		}
	})

	t.Run("append, retry, snapshot pruning, and base/expected hash guards", func(t *testing.T) {
		st, err := OpenStore(filepath.Join(t.TempDir(), "chain.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		svc := NewBlobSyncService(st, Config{})

		// Negative BaseSeq rejected.
		neg := int64(-1)
		if _, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			BaseSeq:   &neg,
			BaseHash:  "abc",
			Changes:   []backendrpc.BlobChange{{ChangeID: "bad", DeviceID: "d1", Blob: []byte("x")}},
		}); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("negative BaseSeq err = %v, want InvalidArgument", err)
		}

		// Initial append seq 1, 2.
		r1, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			Changes: []backendrpc.BlobChange{
				{ChangeID: "a1", DeviceID: "d1", Blob: []byte("b1")},
				{ChangeID: "a2", DeviceID: "d1", Blob: []byte("b2")},
			},
		})
		if err != nil || r1.Stale || r1.Head != 2 || len(r1.SeqHashes) != 2 || r1.HeadHash != r1.SeqHashes[1] {
			t.Fatalf("r1 = %+v, err=%v", r1, err)
		}
		h1, h2 := r1.SeqHashes[0], r1.SeqHashes[1]

		// Concurrent record append with matching BaseSeq=2, BaseHash=h2 succeeds after another device writes seq 3.
		r3, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			Changes:   []backendrpc.BlobChange{{ChangeID: "b3", DeviceID: "d2", Blob: []byte("b3")}},
		})
		if err != nil || r3.Head != 3 {
			t.Fatalf("r3 = %+v, err=%v", r3, err)
		}
		base2 := int64(2)
		r4, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			BaseSeq:   &base2,
			BaseHash:  h2,
			Changes:   []backendrpc.BlobChange{{ChangeID: "a4", DeviceID: "d1", Blob: []byte("b4")}},
		})
		if err != nil || r4.Stale || r4.Head != 4 || len(r4.Seqs) != 1 || r4.Seqs[0] != 4 {
			t.Fatalf("concurrent append with matching base hash failed: r4=%+v err=%v", r4, err)
		}

		// Idempotent retry of a1 after head moved to 4 returns original seq=1 and exact seqHash=h1 (not h4).
		retry, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			BaseSeq:   &base2,
			BaseHash:  "diverged-hash",
			Changes:   []backendrpc.BlobChange{{ChangeID: "a1", DeviceID: "d1", Blob: []byte("b1")}},
		})
		if err != nil || retry.Stale || retry.Seqs[0] != 1 || retry.SeqHashes[0] != h1 || retry.Head != 4 || retry.HeadHash != r4.HeadHash {
			t.Fatalf("idempotent retry = %+v, err=%v; want seq=1 seqHash=%q head=4 headHash=%q", retry, err, h1, r4.HeadHash)
		}

		// Diverging BaseHash or rolled-back BaseSeq is rejected with Stale=true.
		if resp, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			BaseSeq:   &base2,
			BaseHash:  "wrong-hash",
			Changes:   []backendrpc.BlobChange{{ChangeID: "bad-base", DeviceID: "d1", Blob: []byte("x")}},
		}); err != nil || !resp.Stale {
			t.Fatalf("diverging base hash: resp=%+v err=%v, want Stale=true", resp, err)
		}
		base99 := int64(99)
		if resp, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			BaseSeq:   &base99,
			BaseHash:  h2,
			Changes:   []backendrpc.BlobChange{{ChangeID: "future-base", DeviceID: "d1", Blob: []byte("x")}},
		}); err != nil || !resp.Stale {
			t.Fatalf("future base seq: resp=%+v err=%v, want Stale=true", resp, err)
		}

		// Snapshot append with matching ExpectedHead but wrong ExpectedHash is rejected with Stale=true.
		head4 := int64(4)
		if resp, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace:    "ws",
			Snapshot:     true,
			ExpectedHead: &head4,
			ExpectedHash: "wrong-head-hash",
			Changes:      []backendrpc.BlobChange{{ChangeID: "bad-snap", DeviceID: "d1", Blob: []byte("snap")}},
		}); err != nil || !resp.Stale {
			t.Fatalf("wrong ExpectedHash snapshot: resp=%+v err=%v, want Stale=true", resp, err)
		}

		// Snapshot at seq 2 retains coversHash even after seq 1 and seq 2 are pruned.
		old := time.Now().UTC().Add(-40 * 24 * time.Hour)
		if _, err := st.db.Exec(`UPDATE change_log SET created_at=? WHERE seq<=2`, formatSortableTime(old)); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.putBlobSnapshot(ctx, "chain-user", "ws", 2, []byte("snap-2"), 30*24*time.Hour, time.Now().UTC()); err != nil || !ok {
			t.Fatalf("putBlobSnapshot: ok=%v err=%v", ok, err)
		}
		// seq 2 is pruned from change_log, so sinceHash at 2 must come from change_hash/ws_snapshot.
		after2, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws", Since: 2, Limit: 10})
		if err != nil || after2.SinceHash != h2 || after2.SinceHashUnknown {
			t.Fatalf("pruned seq 2 sinceHash = %q unknown=%v, err=%v; want %q", after2.SinceHash, after2.SinceHashUnknown, err, h2)
		}
		// seq 1 was pruned AFTER v24, so its hash must still be kept in change_hash!
		after1, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws", Since: 1, Limit: 10})
		if err != nil || after1.SinceHash != h1 || after1.SinceHashUnknown {
			t.Fatalf("pruned seq 1 sinceHash = %q unknown=%v, err=%v; want %q from change_hash", after1.SinceHash, after1.SinceHashUnknown, err, h1)
		}
		// Simulate a row pruned BEFORE v24 (absent from change_log, change_hash, and ws_snapshot):
		// server reports SinceHashUnknown=true and BaseSeq/BaseHash falls back to sequence check.
		if _, err := st.db.Exec(`DELETE FROM change_hash WHERE user_id='chain-user' AND workspace_id='ws' AND seq=1`); err != nil {
			t.Fatal(err)
		}
		after1Unknown, err := svc.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws", Since: 1, Limit: 10})
		if err != nil || after1Unknown.SinceHash != "" || !after1Unknown.SinceHashUnknown {
			t.Fatalf("pre-v24 pruned seq 1: sinceHash=%q unknown=%v err=%v; want empty + unknown=true", after1Unknown.SinceHash, after1Unknown.SinceHashUnknown, err)
		}
		base1 := int64(1)
		if resp, err := svc.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			BaseSeq:   &base1,
			BaseHash:  "unknown-pre-v24-hash",
			Changes:   []backendrpc.BlobChange{{ChangeID: "after-pre-v24", DeviceID: "d1", Blob: []byte("ok")}},
		}); err != nil || resp.Stale {
			t.Fatalf("append with pre-v24 unknown base hash: resp=%+v err=%v, want accepted (fallback to sequence check)", resp, err)
		}
	})

	t.Run("migrateTo24 streams large blobs without loading all rows into memory", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "large-v23.db")
		st, err := OpenStore(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		const (
			numRows  = 16
			blobSize = 2 << 20 // 32 MiB total across all rows
		)
		var prev string
		wantHashes := make([]string, numRows)
		for seq := 1; seq <= numRows; seq++ {
			blob := bytes.Repeat([]byte{byte(seq)}, blobSize)
			id := "big-" + string(rune('a'+seq-1))
			wantHashes[seq-1] = computeChainHash(prev, int64(seq), id, blob)
			prev = wantHashes[seq-1]
			if _, err := st.db.Exec(
				`INSERT INTO change_log(user_id,workspace_id,seq,change_id,device_id,size,created_at,blob,chain_hash) VALUES(?,?,?,?,?,?,?,?,'')`,
				"chain-user", "ws-big", seq, id, "d1", blobSize, "2026-01-01T00:00:00.000000000Z", blob,
			); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := st.db.Exec(
			`INSERT INTO ws_head(user_id,workspace_id,next_seq,head_hash) VALUES('chain-user','ws-big',?,'')`,
			numRows+1,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := st.db.Exec(`UPDATE schema_meta SET version=23 WHERE id=1`); err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}

		// Measure peak Go heap growth while migrateTo24 executes with GOGC=25 so a full-table
		// slice of 32 MiB stays visibly above the streaming budget (<= 20 MiB).
		prevGOGC := debug.SetGCPercent(25)
		defer debug.SetGCPercent(prevGOGC)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		var peak atomic.Uint64
		peak.Store(before.HeapAlloc)
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			tick := time.NewTicker(time.Millisecond)
			defer tick.Stop()
			for {
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				for {
					cur := peak.Load()
					if ms.HeapAlloc <= cur || peak.CompareAndSwap(cur, ms.HeapAlloc) {
						break
					}
				}
				select {
				case <-stop:
					return
				case <-tick.C:
				}
			}
		}()

		reopened, err := OpenStore(dbPath)
		close(stop)
		<-done
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		runtime.GC()
		runtime.ReadMemStats(&after)

		var gotHead string
		if err := reopened.db.QueryRow(`SELECT head_hash FROM ws_head WHERE user_id='chain-user' AND workspace_id='ws-big'`).Scan(&gotHead); err != nil {
			t.Fatal(err)
		}
		if gotHead != wantHashes[numRows-1] {
			t.Fatalf("migrated head_hash = %q, want %q", gotHead, wantHashes[numRows-1])
		}
		var peakDelta int64
		if p := peak.Load(); p > before.HeapAlloc {
			peakDelta = int64(p - before.HeapAlloc)
		}
		t.Logf("migrateTo24 32 MiB log: peakDelta=%.1f MiB (before=%.1f, peak=%.1f, after=%.1f, totalAllocDelta=%.1f MiB)",
			float64(peakDelta)/(1<<20), float64(before.HeapAlloc)/(1<<20), float64(peak.Load())/(1<<20), float64(after.HeapAlloc)/(1<<20), float64(after.TotalAlloc-before.TotalAlloc)/(1<<20))
		if peakDelta > 20<<20 {
			t.Fatalf("migrateTo24 peaked at +%.1f MiB heap for 32 MiB log, want <= 20 MiB", float64(peakDelta)/(1<<20))
		}
	})
}
