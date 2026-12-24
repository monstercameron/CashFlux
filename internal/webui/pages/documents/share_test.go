// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type shareArea struct {
	documents.API
	read    func(context.Context, string, documents.File) (documents.Outcome, error)
	pageMod func(*documents.Page)
	reads   atomic.Int32
	reviews atomic.Int32
	smart   atomic.Bool
}

func (a *shareArea) Page(ctx context.Context, view documents.View) (documents.Page, error) {
	p, err := a.API.Page(ctx, view)
	if a.pageMod != nil {
		a.pageMod(&p)
	}
	return p, err
}

func (a *shareArea) Read(ctx context.Context, id string, file documents.File) (documents.Outcome, error) {
	a.reads.Add(1)
	if file.Smart {
		a.smart.Store(true)
	}
	if a.read != nil {
		return a.read(ctx, id, file)
	}
	return a.API.Read(ctx, id, file)
}

func (a *shareArea) Review(ctx context.Context, id string) (documents.Review, error) {
	a.reviews.Add(1)
	return a.API.Review(ctx, id)
}

func mergedCatalog(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

func TestSharedFileOpensInReviewWithoutBookingOrSmartSend(t *testing.T) {
	var cleared atomic.Bool
	area := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, file documents.File) (documents.Outcome, error) {
			if file.Name != "bank.csv" || string(file.Data) != "Date,Description,Amount\n" {
				t.Errorf("unexpected shared file: %+v", file)
			}
			return documents.Outcome{ImportID: id, Finished: false}, nil
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", page.WithShared(func(context.Context) (page.SharedBatch, error) {
		return page.SharedBatch{
			Files: []page.SharedFile{{Name: "bank.csv", MIME: "text/csv", Data: []byte("Date,Description,Amount\n")}},
			Clear: func(context.Context) error { cleared.Store(true); return nil },
		}, nil
	})(area), page.Copy)
	s.WaitFor("cleared", cleared.Load)
	s.WaitFor("read called", func() bool { return area.reads.Load() == 1 })
	s.WaitFor("review opened", func() bool { return area.reviews.Load() >= 1 })
	if area.smart.Load() {
		t.Error("shared file must not enable Smart+ automatically")
	}
}

func TestSharedRefusalsShowPlainWords(t *testing.T) {
	var cleared atomic.Bool
	area := &shareArea{
		API: page.Example(),
		pageMod: func(p *documents.Page) {
			p.Limits = documents.Limits{Bytes: 10_000_000, Files: 10}
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", page.WithShared(func(context.Context) (page.SharedBatch, error) {
		return page.SharedBatch{
			Refused: []page.SharedRefusal{
				{Code: "size", Name: "huge.pdf"},
				{Code: "kind", Name: "page.html"},
				{Code: "empty", Name: "blank.csv"},
				{Code: "room", Name: "photo.jpg"},
				{Code: "many", Name: "eleventh.csv"},
			},
			Clear: func(context.Context) error { cleared.Store(true); return nil },
		}, nil
	})(area), page.Copy)
	s.WaitFor("cleared", cleared.Load)
	for _, want := range []string{
		"huge.pdf is larger than 10 MB.",
		"page.html is not a kind of file we can read.",
		"There is nothing in blank.csv.",
		"There is not enough room on this device to keep photo.jpg.",
		"Choose at most 10 files at a time.",
	} {
		s.WaitFor(want, func() bool { return strings.Contains(s.Text(), want) })
	}
}

func TestSharedDamagedFileShowsPlainErrorToast(t *testing.T) {
	area := &shareArea{
		API: page.Example(),
		read: func(context.Context, string, documents.File) (documents.Outcome, error) {
			return documents.Outcome{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "file", Code: documents.ProblemDamaged, Args: []any{"broken.pdf"}}}}
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", page.WithShared(func(context.Context) (page.SharedBatch, error) {
		return page.SharedBatch{
			Files: []page.SharedFile{{Name: "broken.pdf", MIME: "application/pdf", Data: []byte("bad")}},
			Clear: func(context.Context) error { return nil },
		}, nil
	})(area), page.Copy)
	s.WaitFor("damaged message", func() bool { return strings.Contains(s.Text(), "broken.pdf is damaged.") })
}

func TestSharedWaitsBehindAppLock(t *testing.T) {
	locked := rx.New(true)
	var called, cleared atomic.Bool
	area := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, _ documents.File) (documents.Outcome, error) {
			return documents.Outcome{ImportID: id}, nil
		},
	}
	gated := gate.Page(gate.Options{Locked: locked.Get}, page.WithShared(func(context.Context) (page.SharedBatch, error) {
		called.Store(true)
		return page.SharedBatch{
			Files: []page.SharedFile{{Name: "receipt.csv", MIME: "text/csv", Data: []byte("a,b\n")}},
			Clear: func(context.Context) error { cleared.Store(true); return nil },
		}, nil
	})(area))
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", gated, mergedCatalog(page.Copy, gate.Copy))
	s.WaitFor("lock screen", func() bool { return strings.Contains(s.Text(), "CashFlux is locked") })
	if called.Load() || cleared.Load() || area.reads.Load() != 0 {
		t.Fatal("shared file must not be read or cleared while CashFlux is locked")
	}
	locked.Set(false)
	s.WaitFor("shared read after unlock", func() bool { return called.Load() && cleared.Load() && area.reads.Load() == 1 })
}

func TestSharedViewerDoesNotConsume(t *testing.T) {
	var called atomic.Bool
	area := &shareArea{
		API:     page.Example(),
		pageMod: func(p *documents.Page) { p.CanEdit = false },
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", page.WithShared(func(context.Context) (page.SharedBatch, error) {
		called.Store(true)
		return page.SharedBatch{}, errors.New("must not be called")
	})(area), page.Copy)
	s.WaitFor("view only", func() bool { return strings.Contains(s.Text(), "You can look at this page, but not change it.") })
	if called.Load() {
		t.Error("viewer must not consume shared files")
	}
}

func TestSharedWithoutAccountsKeepsPending(t *testing.T) {
	var called atomic.Bool
	area := &shareArea{
		API:     page.Example(),
		pageMod: func(p *documents.Page) { p.Accounts = nil },
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", page.WithShared(func(context.Context) (page.SharedBatch, error) {
		called.Store(true)
		return page.SharedBatch{}, nil
	})(area), page.Copy)
	s.WaitFor("add account prompt", func() bool { return strings.Contains(s.Text(), "Add an account") })
	if called.Load() {
		t.Error("shared files must stay pending until an account exists")
	}
}
