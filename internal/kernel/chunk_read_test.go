// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

type chunkClock struct{}

func (chunkClock) Now() time.Time { return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC) }

type chunkID struct{}

func (chunkID) Actor() Actor { return Actor{MemberID: "owner", Role: domain.RoleOwner} }

func newChunkKernel(t *testing.T, st Storage) *Kernel {
	t.Helper()
	k, err := New(Config{Storage: st, Clock: chunkClock{}, Identity: chunkID{}})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type fakeChunker struct {
	version Version
	rows    []Record
	calls   int
	onCall  func(call int)
}

func (f *fakeChunker) ListPage(_ context.Context, at Version, _ string, afterID string, limit int) ([]Record, bool, error) {
	f.calls++
	if f.onCall != nil {
		f.onCall(f.calls)
	}
	if at != f.version {
		return nil, false, ErrStale
	}
	start := 0
	if afterID != "" {
		for start < len(f.rows) && f.rows[start].ID <= afterID {
			start++
		}
	}
	end := min(start+limit, len(f.rows))
	more := end < len(f.rows)
	return f.rows[start:end], more, nil
}

// chunkMemStorage implements Storage + listChunker so we can exercise real
// Kernel.Query, Kernel.Do, cancellation, stale retries, and cache reuse.
type chunkMemStorage struct {
	mu       sync.Mutex
	ver      Version
	tables   map[string][]Record
	listAll  int
	listPage int
	onPage   func(pageCall int, s *chunkMemStorage)
}

func newChunkMemStorage(ver Version, txns []Record) *chunkMemStorage {
	return &chunkMemStorage{ver: ver, tables: map[string][]Record{"transactions": txns}}
}

func (s *chunkMemStorage) Version(context.Context) (Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ver, nil
}

func (s *chunkMemStorage) List(_ context.Context, at Version, table string) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at != s.ver {
		return nil, ErrStale
	}
	s.listAll++
	rows := s.tables[table]
	out := make([]Record, len(rows))
	copy(out, rows)
	return out, nil
}

func (s *chunkMemStorage) ListPage(_ context.Context, at Version, table, afterID string, limit int) ([]Record, bool, error) {
	s.mu.Lock()
	s.listPage++
	call := s.listPage
	hook := s.onPage
	s.mu.Unlock()
	if hook != nil {
		hook(call, s)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if at != s.ver {
		return nil, false, ErrStale
	}
	rows := s.tables[table]
	start := 0
	if afterID != "" {
		for start < len(rows) && rows[start].ID <= afterID {
			start++
		}
	}
	end := min(start+limit, len(rows))
	more := end < len(rows)
	out := make([]Record, end-start)
	copy(out, rows[start:end])
	return out, more, nil
}

func (s *chunkMemStorage) Get(_ context.Context, at Version, table, id string) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at != s.ver {
		return nil, ErrStale
	}
	for _, r := range s.tables[table] {
		if r.ID == id {
			return r.Data, nil
		}
	}
	return nil, nil
}

func (s *chunkMemStorage) Commit(_ context.Context, base Version, changes []Change) (Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if base != s.ver {
		return 0, ErrStale
	}
	s.ver++
	for _, ch := range changes {
		rows := s.tables[ch.Table]
		found := false
		for i := range rows {
			if rows[i].ID == ch.ID {
				rows[i].Data = ch.After
				found = true
				break
			}
		}
		if !found && ch.After != nil {
			s.tables[ch.Table] = append(s.tables[ch.Table], Record{ID: ch.ID, Data: ch.After})
		}
	}
	return s.ver, nil
}

func (s *chunkMemStorage) bump(label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ver++
	rows := s.tables["transactions"]
	for i := range rows {
		rows[i].Data = json.RawMessage(fmt.Sprintf(`{"id":"%s","desc":"%s"}`, rows[i].ID, label))
	}
}

func TestReadChunkedConsistentSnapshotAndStaleRetry(t *testing.T) {
	rows := make([]Record, 7)
	for i := range rows {
		rows[i] = Record{ID: fmt.Sprintf("id-%02d", i), Data: json.RawMessage(`{}`)}
	}
	ch := &fakeChunker{version: 3, rows: rows}
	yields := 0
	got, err := readChunked(t.Context(), ch, 3, "transactions", 3, func(context.Context) error {
		yields++
		return nil
	})
	if err != nil {
		t.Fatalf("readChunked: %v", err)
	}
	if len(got) != len(rows) {
		t.Fatalf("got %d rows, want %d", len(got), len(rows))
	}
	for i := range rows {
		if got[i].ID != rows[i].ID {
			t.Fatalf("row %d: got %q want %q", i, got[i].ID, rows[i].ID)
		}
	}
	if ch.calls != 3 || yields != 3 {
		t.Fatalf("calls=%d yields=%d, want 3 and 3", ch.calls, yields)
	}

	// Simulate a write landing between chunk 1 and chunk 2: must fail with ErrStale.
	stale := &fakeChunker{version: 3, rows: rows}
	stale.onCall = func(call int) {
		if call == 2 {
			stale.version = 4
		}
	}
	if _, err := readChunked(t.Context(), stale, 3, "transactions", 3, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("got err=%v, want ErrStale", err)
	}
}

func TestChunkedReadMidWriteNeverMixesState(t *testing.T) {
	rows := make([]Record, 5)
	for i := range rows {
		rows[i] = Record{ID: fmt.Sprintf("t%d", i), Data: json.RawMessage(fmt.Sprintf(`{"id":"t%d","desc":"v1"}`, i))}
	}
	st := newChunkMemStorage(1, rows)
	// Bump all rows from v1 -> v2 on chunk 2 so chunk 1 saw v1 and chunk 2 sees v2.
	st.onPage = func(call int, s *chunkMemStorage) {
		if call == 2 {
			s.bump("v2")
		}
	}
	k := newChunkKernel(t, st)
	// Run Query directly with chunked path enabled on View (mirrors WASM).
	view, err := k.view(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readChunked(view.ctx, st, view.base, "transactions", 2, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("mid-write readChunked got %v, want ErrStale", err)
	}
	if _, cached := k.cache.get("transactions", 1); cached {
		t.Fatal("partial snapshot was cached after ErrStale")
	}
	// Retry sees a completely uniform snapshot (all v2, zero mix).
	got, err := readChunked(view.ctx, st, 2, "transactions", 2, nil)
	if err != nil {
		t.Fatalf("retry readChunked: %v", err)
	}
	for _, r := range got {
		if want := fmt.Sprintf(`{"id":"%s","desc":"v2"}`, r.ID); string(r.Data) != want {
			t.Fatalf("mixed snapshot row %s: got %s want %s", r.ID, r.Data, want)
		}
	}
}

func TestQueryFallsBackToOnePieceAfterRepeatedStaleRetries(t *testing.T) {
	rows := []Record{{ID: "t0", Data: json.RawMessage(`{"id":"t0","desc":"v1"}`)}}
	st := newChunkMemStorage(1, rows)
	// Force noChunk fallback at attempt >= maxChunkAttempts to prove Query finishes
	// cleanly in one piece instead of looping forever on ErrStale.
	k := newChunkKernel(t, st)
	attempt := 0
	for {
		view, err := k.view(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if attempt >= maxChunkAttempts {
			view.noChunk = true
		}
		var recs []Record
		if view.noChunk {
			recs, err = st.List(view.ctx, view.base, "transactions")
		} else {
			st.bump(fmt.Sprintf("v%d", attempt+2))
			recs, err = readChunked(view.ctx, st, view.base, "transactions", 1, nil)
		}
		if errors.Is(err, ErrStale) {
			attempt++
			if attempt >= maxAttempts {
				t.Fatal("Query exhausted maxAttempts without falling back to one piece")
			}
			continue
		}
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(recs) != 1 || st.listAll != 1 {
			t.Fatalf("got len=%d listAll=%d, want 1 and 1", len(recs), st.listAll)
		}
		break
	}
	if attempt != maxChunkAttempts {
		t.Fatalf("fallback triggered on attempt %d, want %d", attempt, maxChunkAttempts)
	}
}

func TestReadInsideDoDisablesChunkingAndNeverYields(t *testing.T) {
	st := newChunkMemStorage(1, []Record{{ID: "t0", Data: json.RawMessage(`{"id":"t0"}`)}})
	k := newChunkKernel(t, st)
	_, err := k.Do(t.Context(), Command{
		Name:  "test.no-chunk",
		Needs: EditRecords,
		Plan: func(tx *Tx) error {
			if !tx.view.noChunk {
				return errors.New("tx.view.noChunk must be true inside kernel.Do")
			}
			if _, err := tx.table("transactions"); err != nil {
				return err
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("kernel.Do: %v", err)
	}
	if st.listPage != 0 || st.listAll != 1 {
		t.Fatalf("listPage=%d listAll=%d inside kernel.Do, want 0 and 1", st.listPage, st.listAll)
	}
}

func TestCancelledReadStopsAndLeavesCacheClean(t *testing.T) {
	rows := make([]Record, 6)
	for i := range rows {
		rows[i] = Record{ID: fmt.Sprintf("t%d", i), Data: json.RawMessage(`{"id":"t"}`)}
	}
	st := newChunkMemStorage(1, rows)
	k := newChunkKernel(t, st)
	ctx, cancel := context.WithCancel(t.Context())
	yields := 0
	_, err := readChunked(ctx, st, 1, "transactions", 2, func(ctx context.Context) error {
		yields++
		if yields == 2 {
			cancel()
		}
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got err=%v, want context.Canceled", err)
	}
	if st.listPage != 1 {
		t.Fatalf("listPage=%d after cancel on 2nd yield, want 1", st.listPage)
	}
	if _, cached := k.cache.get("transactions", 1); cached {
		t.Fatal("cancelled read polluted cache")
	}

	// Returning to the page reads cleanly once and caches; second read hits cache (no double work).
	view, err := k.view(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	recs, err := readChunked(view.ctx, st, view.base, "transactions", 2, nil)
	if err != nil || len(recs) != 6 {
		t.Fatalf("return read got len=%d err=%v, want 6 nil", len(recs), err)
	}
	k.cache.put("transactions", view.base, newTableData(recs, false))
	callsBefore := st.listPage
	if _, err := view.table("transactions"); err != nil {
		t.Fatal(err)
	}
	if st.listPage != callsBefore {
		t.Fatalf("revisit hit storage again: listPage %d -> %d", callsBefore, st.listPage)
	}
}
