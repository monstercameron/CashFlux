// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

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
