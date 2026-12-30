// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
)

func TestStoreHistoryIndexCoverage(t *testing.T) {
	if got := newStoreHistoryIndex(nil); got != nil {
		t.Fatalf("newStoreHistoryIndex(nil) = %v, want nil", got)
	}
	app, h := newHost(t, Options{})
	// Record two audit entries via kernel commands so pagination has a cursor.
	for _, id := range []string{"ev-1", "ev-2"} {
		if _, err := h.Events.Add(t.Context(), events.Draft{
			ID: id, Name: "Event " + id, FirstDay: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("Events.Add(%s): %v", id, err)
		}
	}
	idx := newStoreHistoryIndex(app.Store())
	if _, err := idx.Step(t.Context(), 50*time.Millisecond); err != nil {
		t.Fatalf("Step(50ms): %v", err)
	}
	// Non-blocking background kickoff path (budget <= 0), called twice to exercise CAS contention.
	if _, err := idx.Step(t.Context(), 0); err != nil {
		t.Fatalf("Step(0) first: %v", err)
	}
	if _, err := idx.Step(t.Context(), 0); err != nil {
		t.Fatalf("Step(0) second: %v", err)
	}
	// Wait briefly for the background goroutine to finish cleanly before closing the store.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, err := idx.Status(t.Context())
		if err != nil {
			t.Fatalf("Status: %v", err)
		}
		if st.Ready {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	page1, next, hasMore, err := idx.Page(t.Context(), time.UTC, nil, 1)
	if err != nil || len(page1) != 1 || !hasMore || next == nil {
		t.Fatalf("Page 1 = len %d, next=%v, hasMore=%v, err=%v", len(page1), next, hasMore, err)
	}
	page2, _, _, err := idx.Page(t.Context(), time.UTC, next, 1)
	if err != nil || len(page2) != 1 {
		t.Fatalf("Page 2 = len %d, err=%v", len(page2), err)
	}

	now := time.Now().UTC()
	counts, err := idx.Counts(t.Context(), []activity.DayRange{
		{StartSec: now.Add(-24 * time.Hour).Unix(), EndSec: now.Add(24 * time.Hour).Unix()},
	})
	if err != nil || counts.Total == 0 {
		t.Fatalf("Counts = %+v, err=%v", counts, err)
	}

	if err := app.Store().Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Counts(t.Context(), []activity.DayRange{{StartSec: 0, EndSec: 1}}); err == nil {
		t.Fatal("Counts on closed store succeeded, want error")
	}
}

func TestStoragePaginationGetManyChangesAndReplacing(t *testing.T) {
	app, h := newHost(t, Options{})
	s := storage{app.Store()}
	at, err := s.Version(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	// ListPage: normal pagination, stale version, unknown table.
	rows, more, err := s.ListPage(t.Context(), at, "accounts", "", 1)
	if err != nil || len(rows) != 1 || !more {
		t.Fatalf("ListPage = len %d more %v err %v", len(rows), more, err)
	}
	if _, _, err := s.ListPage(t.Context(), at+1, "accounts", "", 1); !errors.Is(err, kernel.ErrStale) {
		t.Fatalf("ListPage stale = %v, want ErrStale", err)
	}
	if _, _, err := s.ListPage(t.Context(), at, "no_such_table", "", 1); err == nil {
		t.Fatal("ListPage unknown table succeeded")
	}

	// GetMany: normal, stale version, unknown table.
	got, err := s.GetMany(t.Context(), at, "accounts", []string{rows[0].ID})
	if err != nil || len(got) != 1 {
		t.Fatalf("GetMany = %d err %v", len(got), err)
	}
	if _, err := s.GetMany(t.Context(), at+1, "accounts", []string{rows[0].ID}); !errors.Is(err, kernel.ErrStale) {
		t.Fatalf("GetMany stale = %v, want ErrStale", err)
	}
	if _, err := s.GetMany(t.Context(), at, "no_such_table", []string{"x"}); err == nil {
		t.Fatal("GetMany unknown table succeeded")
	}

	// Commit stale version -> kernel.ErrStale.
	if _, err := s.Commit(t.Context(), at+1, []kernel.Change{{Table: "accounts", ID: "x"}}); !errors.Is(err, kernel.ErrStale) {
		t.Fatalf("Commit stale = %v, want ErrStale", err)
	}

	// Changes: at <= from, cancelled context, valid range after commit, closed store.
	if ch, ok, err := s.Changes(t.Context(), at, at, 10); err != nil || ok || ch != nil {
		t.Fatalf("Changes(at, at) = %v %v %v", ch, ok, err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.Changes(cancelled, at, at+1, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("Changes(cancelled) = %v, want context.Canceled", err)
	}
	if _, err := h.Events.Add(t.Context(), events.Draft{
		ID: "ev-ch", Name: "Change", FirstDay: time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	after, err := s.Version(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if ch, ok, err := s.Changes(t.Context(), at, after, 50); err != nil || !ok || len(ch) == 0 {
		t.Fatalf("Changes(at, after) = len %d ok=%v err=%v", len(ch), ok, err)
	}

	// replacing guard: open=true/false with owner and viewer.
	dev := new(household.Memory)
	guard := replacing(h.Kernel, app.Log(), dev)
	owners := []domain.Member{{ID: "ana", Name: "Ana", Role: domain.RoleOwner}}
	if ok, err := guard(true, owners, owners); err != nil || !ok {
		t.Fatalf("guard(open=true, owner) = %v, %v", ok, err)
	}
	if ok, err := guard(false, owners, owners); err != nil || !ok {
		t.Fatalf("guard(open=false, owner) = %v, %v", ok, err)
	}
	withViewer := []domain.Member{
		{ID: "ana", Name: "Ana", Role: domain.RoleOwner},
		{ID: "ben", Name: "Ben", Role: domain.RoleViewer},
	}
	if err := dev.Choose("ben"); err != nil {
		t.Fatal(err)
	}
	if _, err := guard(false, withViewer, owners); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("guard(open=false, viewer) = %v, want ErrForbidden", err)
	}

	// follower.Committed error path on closed store + Reverses path.
	app2, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app2.Store().Close(); err != nil {
		t.Fatal(err)
	}
	follower{app2}.Committed(t.Context(), kernel.Receipt{Command: "test.closed", Reverses: true})
}
