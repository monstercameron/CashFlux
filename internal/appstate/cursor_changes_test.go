// SPDX-License-Identifier: MIT

package appstate

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
)

func TestCursorChangeHelpers(t *testing.T) {
	a, err := New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	if err := a.Store().Load(store.SampleDataset()); err != nil {
		t.Fatal(err)
	}

	pt, err := a.CursorPoint()
	if err != nil {
		t.Fatal(err)
	}
	if a.CursorMoved(pt) {
		t.Fatal("CursorMoved reported true before any edit")
	}
	if ch, whole := a.OutboundChangesSince(pt.Cursor); whole || len(ch) != 0 {
		t.Fatalf("OutboundChangesSince before edit = (%d, %v), want (0, false)", len(ch), whole)
	}
	base, waiting, err := a.BaseCursorIfClean(pt.Cursor, true)
	if err != nil || waiting || base != pt.Cursor {
		t.Fatalf("BaseCursorIfClean before edit = (%d, %v, %v), want (%d, false, nil)", base, waiting, err, pt.Cursor)
	}

	// Simulate a device-local write and verify AdvanceCursorPastLocalWrites advances past it.
	s := a.Settings()
	s.OpenAIKey = "local-only-key"
	if err := a.PutSettings(s); err != nil {
		t.Fatal(err)
	}
	if got := a.AdvanceCursorPastLocalWrites(pt.Cursor); got <= pt.Cursor {
		t.Fatalf("AdvanceCursorPastLocalWrites did not advance past local-only settings edit: got %d, base %d", got, pt.Cursor)
	}
	afterLocal, err := a.CursorPoint()
	if err != nil {
		t.Fatal(err)
	}

	// An outbound household edit must be returned, block AdvanceCursorPastLocalWrites, and mark waiting.
	b := a.Budgets()[0]
	b.Limit.Amount += 500
	if err := a.PutBudget(b); err != nil {
		t.Fatal(err)
	}
	if !a.CursorMoved(afterLocal) {
		t.Fatal("CursorMoved reported false after budget edit")
	}
	if got := a.AdvanceCursorPastLocalWrites(afterLocal.Cursor); got != afterLocal.Cursor {
		t.Fatalf("AdvanceCursorPastLocalWrites advanced past outbound edit: got %d, want %d", got, afterLocal.Cursor)
	}
	ch, whole := a.OutboundChangesSince(afterLocal.Cursor)
	if whole || len(ch) == 0 {
		t.Fatalf("OutboundChangesSince after edit = (%d, %v), want >0 outbound changes", len(ch), whole)
	}
	if _, waiting, err := a.BaseCursorIfClean(afterLocal.Cursor, true); err != nil || !waiting {
		t.Fatalf("BaseCursorIfClean after edit = (waiting=%v, err=%v), want (true, nil)", waiting, err)
	}

	// ChangesThrough must stop at exact cursor instead of swallowing a later edit.
	exact, err := a.Store().ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	b2 := a.Budgets()[1]
	b2.Limit.Amount += 700
	if err := a.PutBudget(b2); err != nil {
		t.Fatal(err)
	}
	through, records, err := a.ChangesThrough(afterLocal.Cursor, exact)
	if err != nil || through != exact {
		t.Fatalf("ChangesThrough = (through=%d, err=%v), want %d", through, err, exact)
	}
	for _, r := range records {
		if r.Table == "budgets" && r.ID == b2.ID {
			t.Fatalf("ChangesThrough swallowed later budget edit %q past exact cursor %d", b2.ID, exact)
		}
	}
	if through, records, err := a.ChangesThrough(exact, exact-1); err != nil || through != exact-1 || len(records) != 0 {
		t.Fatalf("ChangesThrough with exact<=from = (%d, %d, %v), want (%d, 0, nil)", through, len(records), err, exact-1)
	}
}

func TestImportJSONWithBlobsNow(t *testing.T) {
	a, err := New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store().Close()
	if err := a.Store().Load(store.SampleDataset()); err != nil {
		t.Fatal(err)
	}
	data, err := a.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	after, err := a.ImportJSONWithBlobsNow(data)
	if err != nil {
		t.Fatalf("ImportJSONWithBlobsNow: %v", err)
	}
	cur, err := a.Store().ChangeCursor()
	if err != nil || after != cur {
		t.Fatalf("after = %d, cur = %d (err=%v)", after, cur, err)
	}
	raw, pt, err := a.ExportRedactedWithCursor()
	if err != nil || len(raw) == 0 || pt.Cursor != after {
		t.Fatalf("ExportRedactedWithCursor = (len=%d, pt=%+v, err=%v), want cursor %d", len(raw), pt, err, after)
	}
	after2, err := a.ImportJSONWithBlobsAt(data, after)
	if err != nil {
		t.Fatalf("ImportJSONWithBlobsAt: %v", err)
	}
	if _, _, _, wrote, err := a.ApplyAndChangesThrough(after, true, func() (uint64, error) {
		return 0, store.ErrStaleCommit
	}); wrote || err != store.ErrStaleCommit {
		t.Fatalf("ApplyAndChangesThrough write error = (wrote=%v, err=%v), want (false, ErrStaleCommit)", wrote, err)
	}
	gotAfter, _, _, wrote, err := a.ApplyAndChangesThrough(after, true, func() (uint64, error) {
		return after2, nil
	})
	if !wrote || err != nil || gotAfter != after2 {
		t.Fatalf("ApplyAndChangesThrough ok = (after=%d, wrote=%v, err=%v), want (%d, true, nil)", gotAfter, wrote, err, after2)
	}
}
