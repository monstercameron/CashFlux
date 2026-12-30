// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

type scanMemStorage struct {
	*chunkMemStorage
	scans     int
	scanPages int
	counts    int
	onScan    func(call int, s *scanMemStorage)
}

func (s *scanMemStorage) Count(_ context.Context, at Version, table string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at != s.ver {
		return 0, ErrStale
	}
	s.counts++
	return len(s.tables[table]), nil
}

func (s *scanMemStorage) Scan(_ context.Context, at Version, table string, visit func(id string, data []byte) error) error {
	s.mu.Lock()
	if at != s.ver {
		s.mu.Unlock()
		return ErrStale
	}
	s.scans++
	call := s.scans
	rows := append([]Record(nil), s.tables[table]...)
	onScan := s.onScan
	s.mu.Unlock()
	if onScan != nil {
		onScan(call, s)
	}
	for _, row := range rows {
		if err := visit(row.ID, row.Data); err != nil {
			return err
		}
	}
	return nil
}

func (s *scanMemStorage) ScanPage(_ context.Context, at Version, table, afterID string, limit int, visit func(id string, data []byte) error) (string, bool, error) {
	s.mu.Lock()
	if at != s.ver {
		s.mu.Unlock()
		return "", false, ErrStale
	}
	s.scanPages++
	rows := s.tables[table]
	start := 0
	if afterID != "" {
		for start < len(rows) && rows[start].ID <= afterID {
			start++
		}
	}
	end := min(start+limit, len(rows))
	more := end < len(rows)
	page := append([]Record(nil), rows[start:end]...)
	s.mu.Unlock()
	lastID := ""
	for _, row := range page {
		if err := visit(row.ID, row.Data); err != nil {
			return "", false, err
		}
		lastID = row.ID
	}
	return lastID, more, nil
}

func TestStreamScanDecodesOnceAndReturnsIsolatedCopies(t *testing.T) {
	rows := make([]Record, 12)
	for i := range rows {
		tx := domain.Transaction{
			ID:        fmt.Sprintf("tx-%03d", i),
			AccountID: "acct-1",
			Payee:     "Coffee",
			Desc:      "Latte",
			Amount:    money.New(-450, "USD"),
		}
		raw, err := json.Marshal(tx)
		if err != nil {
			t.Fatal(err)
		}
		rows[i] = Record{ID: tx.ID, Data: raw}
	}
	st := &scanMemStorage{chunkMemStorage: newChunkMemStorage(1, rows)}
	k := newChunkKernel(t, st)

	first, err := Query(t.Context(), k, func(r Reader) ([]domain.Transaction, error) {
		return List(r, Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(rows) || st.listAll != 0 {
		t.Fatalf("got %d rows with listAll=%d, want %d rows via streaming scan", len(first), st.listAll, len(rows))
	}
	// Mutating the caller's returned slice must not affect subsequent readers.
	first[0].Payee = "Mutated"
	first[0].MemberIDs = append(first[0].MemberIDs, "intruder")

	second, err := Query(t.Context(), k, func(r Reader) ([]domain.Transaction, error) {
		return List(r, Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	if second[0].Payee != "Coffee" || len(second[0].MemberIDs) != 0 {
		t.Fatalf("cache leaked mutation: %+v", second[0])
	}
	if st.scans+st.scanPages > 1 && !chunkReadsEnabled {
		t.Fatalf("expected single scan, got scans=%d scanPages=%d", st.scans, st.scanPages)
	}
}

func TestStreamScanRetriesOnStaleAndReportsBadJSON(t *testing.T) {
	rows := []Record{{ID: "tx-1", Data: json.RawMessage(`{"id":"tx-1","accountId":"a1","amount":{"Amount":-10,"Currency":"USD"}}`)}}
	st := &scanMemStorage{chunkMemStorage: newChunkMemStorage(1, rows)}
	st.onScan = func(call int, s *scanMemStorage) {
		if call == 1 {
			s.mu.Lock()
			s.ver = 2
			s.mu.Unlock()
		}
	}
	// Force stale return on first attempt via version bump before second scan.
	k := newChunkKernel(t, st)
	got, err := Query(t.Context(), k, func(r Reader) ([]domain.Transaction, error) {
		return List(r, Transactions)
	})
	if err != nil || len(got) != 1 || got[0].ID != "tx-1" {
		t.Fatalf("got (%+v, %v), want tx-1", got, err)
	}

	bad := &scanMemStorage{chunkMemStorage: newChunkMemStorage(1, []Record{{ID: "bad-1", Data: json.RawMessage(`{not json`)}})}
	kBad := newChunkKernel(t, bad)
	if _, err := Query(t.Context(), kBad, func(r Reader) ([]domain.Transaction, error) {
		return List(r, Transactions)
	}); err == nil || errors.Is(err, ErrStale) {
		t.Fatalf("expected decode error for bad JSON, got %v", err)
	}
}
