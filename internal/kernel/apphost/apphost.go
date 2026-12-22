// SPDX-License-Identifier: MIT

// Package apphost runs the kernel on the app's real dataset. It is the only package that knows
// both internal/kernel and the storage behind it.
package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Host is the kernel with every area on top of it. Pages receive the area interfaces they need
// from here and nothing else.
type Host struct {
	Kernel *kernel.Kernel

	Events events.API
}

// Options are the parts of the host that depend on the platform.
type Options struct {
	// MemberID returns the id of the member using the app, or "" when none is chosen.
	MemberID func() string
	// Observers are told about each commit after the App itself.
	Observers []kernel.Observer
}

// New returns a Host over app.
func New(app *appstate.App, options Options) (*Host, error) {
	if app == nil || app.Store() == nil {
		return nil, errors.New("apphost: there is no dataset to run on")
	}
	k, err := kernel.New(kernel.Config{
		Storage:   storage{app.Store()},
		Clock:     clock{app},
		Identity:  identity{app: app, memberID: options.MemberID},
		Log:       app.Log(),
		Observers: append([]kernel.Observer{follower{app}}, options.Observers...),
	})
	if err != nil {
		return nil, err
	}
	return &Host{
		Kernel: k,
		Events: events.New(k),
	}, nil
}

type clock struct{ app *appstate.App }

func (c clock) Now() time.Time { return c.app.ClockNow() }

type identity struct {
	app      *appstate.App
	memberID func() string
}

func (i identity) Actor() kernel.Actor {
	actor := kernel.Actor{Role: i.app.ActiveRole()}
	if i.memberID != nil {
		actor.MemberID = i.memberID()
	}
	return actor
}

// follower keeps the App's remaining caches and follow-up work in step with kernel commits.
type follower struct{ app *appstate.App }

func (f follower) Committed(ctx context.Context, receipt kernel.Receipt) {
	if err := f.app.AfterKernelCommit(recordChanges(receipt.Changes)); err != nil {
		f.app.Log().ErrorContext(ctx, "follow-up after a command failed", "command", receipt.Command, "err", err)
	}
}

// storage adapts the SQLite store to kernel.Storage.
type storage struct{ db *store.SQLiteStore }

func (s storage) Version(context.Context) (kernel.Version, error) {
	cursor, err := s.db.ChangeCursor()
	return kernel.Version(cursor), err
}

func (s storage) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	rows, cursor, err := s.db.ListRecords(ctx, table)
	if err != nil {
		return nil, err
	}
	if kernel.Version(cursor) != at {
		return nil, kernel.ErrStale
	}
	records := make([]kernel.Record, len(rows))
	for i, row := range rows {
		records[i] = kernel.Record{ID: row.ID, Data: row.Data}
	}
	return records, nil
}

func (s storage) Get(ctx context.Context, at kernel.Version, table, id string) (json.RawMessage, error) {
	row, cursor, err := s.db.GetRecord(ctx, table, id)
	if err != nil {
		return nil, err
	}
	if kernel.Version(cursor) != at {
		return nil, kernel.ErrStale
	}
	return row.Data, nil
}

func (s storage) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	next, err := s.db.CommitAt(ctx, uint64(base), recordChanges(changes))
	if errors.Is(err, store.ErrStaleCommit) {
		return 0, kernel.ErrStale
	}
	return kernel.Version(next), err
}

func recordChanges(changes []kernel.Change) []store.RecordChange {
	out := make([]store.RecordChange, len(changes))
	for i, c := range changes {
		out[i] = store.RecordChange{Table: c.Table, ID: c.ID, Before: c.Before, After: c.After}
	}
	return out
}
