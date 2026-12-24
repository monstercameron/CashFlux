// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// startupSettle keeps the initial sample-household export and background routines off the browser
// main thread during the first moment after the page is shown (#755). Any real change committed
// after the page is drawn opens saving immediately so user edits are never delayed.
const startupSettle = 3 * time.Second

type startupWork struct {
	baseReady func(context.Context) error
	after     func(time.Duration, func())

	mu            sync.Mutex
	drawn         bool
	startRoutines func()

	saveOpen  chan struct{}
	saveOnce  sync.Once
	drawOnce  sync.Once
	startOnce sync.Once
}

func newStartupWork(baseReady func(context.Context) error, after func(time.Duration, func())) *startupWork {
	if after == nil {
		after = func(wait time.Duration, fn func()) { time.AfterFunc(wait, fn) }
	}
	return &startupWork{
		baseReady: baseReady,
		after:     after,
		saveOpen:  make(chan struct{}),
	}
}

// SetOpened opens initial saving immediately when an existing household was loaded from the
// device. On a brand-new sample household, saving waits until startupSettle after Drawn or the
// first real change.
func (w *startupWork) SetOpened(opened bool) {
	if opened {
		w.OpenSave()
	}
}

// SetStartRoutines registers the background routine starter to run after startupSettle.
func (w *startupWork) SetStartRoutines(fn func()) {
	w.mu.Lock()
	w.startRoutines = fn
	w.mu.Unlock()
}

// OpenSave allows the initial household save to proceed immediately.
func (w *startupWork) OpenSave() {
	w.saveOnce.Do(func() { close(w.saveOpen) })
}

// Ready blocks until baseReady completes and saving is open, or ctx is cancelled.
func (w *startupWork) Ready(ctx context.Context) error {
	if w.baseReady != nil {
		if err := w.baseReady(ctx); err != nil {
			return err
		}
	}
	select {
	case <-w.saveOpen:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Committed implements kernel.Observer. Once the page is drawn, any changing command other than
// loading/following from the device opens saving right away so user edits are not delayed.
func (w *startupWork) Committed(_ context.Context, receipt kernel.Receipt) {
	if !receipt.Changed() || receipt.Command == device.CommandEnter || receipt.Command == device.CommandFollow {
		return
	}
	w.mu.Lock()
	drawn := w.drawn
	w.mu.Unlock()
	if drawn {
		w.OpenSave()
	}
}

// Drawn marks the first page draw complete and schedules the initial save and background routines
// after startupSettle. Safe to call more than once.
func (w *startupWork) Drawn() {
	w.drawOnce.Do(func() {
		w.mu.Lock()
		w.drawn = true
		w.mu.Unlock()
		w.after(startupSettle, func() {
			w.OpenSave()
			w.startOnce.Do(func() {
				w.mu.Lock()
				fn := w.startRoutines
				w.mu.Unlock()
				if fn != nil {
					fn()
				}
			})
		})
	})
}
