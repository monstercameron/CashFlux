// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestStartupWorkDefersFirstSaveAndRoutinesUntilSettled(t *testing.T) {
	var scheduled []func()
	var waits []time.Duration
	base := make(chan struct{})
	started := 0
	w := newStartupWork(func(ctx context.Context) error {
		select {
		case <-base:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, func(d time.Duration, fn func()) {
		waits = append(waits, d)
		scheduled = append(scheduled, fn)
	})
	w.SetOpened(false)
	w.SetStartRoutines(func() { started++ })

	// Calling Drawn schedules one startup settle timer and does not run routines yet.
	w.Drawn()
	w.Drawn()
	if len(scheduled) != 1 || waits[0] != startupSettle {
		t.Fatalf("scheduled=%d waits=%v, want 1 at %v", len(scheduled), waits, startupSettle)
	}
	if started != 0 {
		t.Fatalf("routines started before settle: %d", started)
	}

	// Ready still waits for baseReady first, then waits for startupSettle.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := w.Ready(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Ready before baseReady = %v, want DeadlineExceeded", err)
	}
	close(base)
	ctx2, cancel2 := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel2()
	if err := w.Ready(ctx2); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Ready before settle = %v, want DeadlineExceeded", err)
	}

	// Once the settle callback runs, both Ready and routines proceed exactly once.
	scheduled[0]()
	if err := w.Ready(t.Context()); err != nil {
		t.Fatalf("Ready after settle = %v", err)
	}
	if started != 1 {
		t.Fatalf("routines started = %d, want 1", started)
	}
}

func TestStartupWorkOpensSaveOnUserEditAndExistingHousehold(t *testing.T) {
	t.Run("existing household", func(t *testing.T) {
		w := newStartupWork(nil, func(time.Duration, func()) {})
		w.SetOpened(true)
		if err := w.Ready(t.Context()); err != nil {
			t.Fatalf("Ready on existing household = %v", err)
		}
	})

	t.Run("user edit after drawn", func(t *testing.T) {
		w := newStartupWork(nil, func(time.Duration, func()) {})
		w.SetOpened(false)

		// Startup commits before Drawn do not release initial saving.
		w.Committed(t.Context(), kernel.Receipt{Command: "app.seed", Changes: []kernel.Change{{ID: "1"}}})
		w.Drawn()
		// No-op or device enter/follow commits do not release initial saving either.
		w.Committed(t.Context(), kernel.Receipt{Command: "user.noop"})
		w.Committed(t.Context(), kernel.Receipt{Command: device.CommandEnter, Changes: []kernel.Change{{ID: "1"}}})
		w.Committed(t.Context(), kernel.Receipt{Command: device.CommandFollow, Changes: []kernel.Change{{ID: "1"}}})
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if err := w.Ready(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Ready after non-user commits = %v, want DeadlineExceeded", err)
		}

		// Real user commit after Drawn opens saving immediately.
		w.Committed(t.Context(), kernel.Receipt{Command: "transactions.add", Changes: []kernel.Change{{ID: "t1"}}})
		if err := w.Ready(t.Context()); err != nil {
			t.Fatalf("Ready after user edit = %v", err)
		}
	})
}
