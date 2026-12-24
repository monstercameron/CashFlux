// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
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

type fakeSharedStore struct {
	mu      sync.Mutex
	lockMu  sync.Mutex
	files   []page.SharedFile
	refused []page.SharedRefusal
	saveErr error
	onRead  func()
	onSave  func()

	hasCalls    atomic.Int32
	lockCalls   atomic.Int32
	readCalls   atomic.Int32
	removeCalls atomic.Int32
	saveCalls   atomic.Int32
}

func newFakeSharedStore(files []page.SharedFile, refused []page.SharedRefusal) *fakeSharedStore {
	return &fakeSharedStore{files: slices.Clone(files), refused: slices.Clone(refused)}
}

func (f *fakeSharedStore) Has(context.Context) (bool, error) {
	f.hasCalls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.files) > 0 || len(f.refused) > 0, nil
}

func (f *fakeSharedStore) WithLock(ctx context.Context, fn func(context.Context) error) error {
	f.lockCalls.Add(1)
	f.lockMu.Lock()
	defer f.lockMu.Unlock()
	return fn(ctx)
}

func (f *fakeSharedStore) Read(context.Context) (page.SharedBatch, error) {
	f.readCalls.Add(1)
	if f.onRead != nil {
		f.onRead()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return page.SharedBatch{Files: slices.Clone(f.files), Refused: slices.Clone(f.refused)}, nil
}

func (f *fakeSharedStore) Remove(_ context.Context, fileIDs, refusalIDs []string) error {
	f.removeCalls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files = slices.DeleteFunc(f.files, func(item page.SharedFile) bool { return slices.Contains(fileIDs, item.ID) })
	f.refused = slices.DeleteFunc(f.refused, func(item page.SharedRefusal) bool { return slices.Contains(refusalIDs, item.ID) })
	return nil
}

func (f *fakeSharedStore) Save(context.Context) error {
	f.saveCalls.Add(1)
	if f.onSave != nil {
		f.onSave()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saveErr
}

func (f *fakeSharedStore) pendingIDs() (files, refused []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, item := range f.files {
		files = append(files, item.ID)
	}
	for _, item := range f.refused {
		refused = append(refused, item.ID)
	}
	return files, refused
}

func (f *fakeSharedStore) addFile(item page.SharedFile) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files = append(f.files, item)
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
	store := newFakeSharedStore([]page.SharedFile{{ID: "f1", Name: "bank.csv", MIME: "text/csv", Data: []byte("Date,Description,Amount\n")}}, nil)
	var gotID string
	area := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, file documents.File) (documents.Outcome, error) {
			gotID = id
			if file.Name != "bank.csv" || string(file.Data) != "Date,Description,Amount\n" {
				t.Errorf("unexpected shared file: %+v", file)
			}
			return documents.Outcome{ImportID: id, Finished: false}, nil
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", page.WithShared(store)(area), page.Copy)
	s.WaitFor("saved", func() bool { return store.saveCalls.Load() == 1 })
	s.WaitFor("removed", func() bool { files, _ := store.pendingIDs(); return len(files) == 0 })
	s.WaitFor("review opened", func() bool { return area.reviews.Load() >= 1 })
	if gotID != "share-f1" {
		t.Errorf("expected deterministic import id share-f1, got %q", gotID)
	}
	if area.smart.Load() {
		t.Error("shared file must not enable Smart+ automatically")
	}
}

func TestSharedNothingWaitingSkipsLockAndRead(t *testing.T) {
	store := newFakeSharedStore(nil, nil)
	area := &shareArea{API: page.Example()}
	s := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s.WaitFor("checked has", func() bool { return store.hasCalls.Load() == 1 })
	if store.lockCalls.Load() != 0 || store.readCalls.Load() != 0 {
		t.Fatalf("empty share store must not lock or read: lock=%d read=%d", store.lockCalls.Load(), store.readCalls.Load())
	}
}

func TestSharedKeptWhenSaveFailsAndDeduplicatedOnReload(t *testing.T) {
	store := newFakeSharedStore([]page.SharedFile{{ID: "keep1", Name: "bank.csv", MIME: "text/csv", Data: []byte("a,b\n")}}, nil)
	store.saveErr = errors.New("disk full")
	area := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, _ documents.File) (documents.Outcome, error) {
			return documents.Outcome{ImportID: id}, nil
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s.WaitFor("save failed", func() bool { return store.saveCalls.Load() == 1 })
	s.WaitFor("error shown", func() bool { return strings.Contains(s.Text(), "disk full") || store.removeCalls.Load() == 0 })
	if files, _ := store.pendingIDs(); !slices.Equal(files, []string{"keep1"}) {
		t.Fatalf("file must remain waiting after save failure, got %v", files)
	}

	// Simulate reopening after the earlier attempt already durably wrote share-keep1.
	store.mu.Lock()
	store.saveErr = nil
	store.mu.Unlock()
	area2 := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, _ documents.File) (documents.Outcome, error) {
			if id != "share-keep1" {
				t.Errorf("expected retry id share-keep1, got %q", id)
			}
			return documents.Outcome{}, &kernel.InvalidError{Problems: []kernel.Problem{{Code: documents.ProblemFinished}}}
		},
	}
	s2 := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area2), page.Copy)
	s2.WaitFor("cleaned after already saved", func() bool { files, _ := store.pendingIDs(); return len(files) == 0 })
	if area2.reviews.Load() != 0 {
		t.Error("already-saved shared file must not open a duplicate review")
	}
}

func TestSharedSecondShareDuringTakingIsKept(t *testing.T) {
	store := newFakeSharedStore([]page.SharedFile{{ID: "first", Name: "first.csv", MIME: "text/csv", Data: []byte("1\n")}}, nil)
	var added atomic.Bool
	area := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, _ documents.File) (documents.Outcome, error) {
			if added.CompareAndSwap(false, true) {
				store.addFile(page.SharedFile{ID: "second", Name: "second.csv", MIME: "text/csv", Data: []byte("2\n")})
			}
			return documents.Outcome{ImportID: id}, nil
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s.WaitFor("first removed", func() bool {
		files, _ := store.pendingIDs()
		return slices.Equal(files, []string{"second"})
	})
}

func TestSharedRefusalsShowPlainWordsAndCorruptOnce(t *testing.T) {
	store := newFakeSharedStore(nil, []page.SharedRefusal{
		{ID: "r1", Code: "size", Name: "huge.pdf"},
		{ID: "r2", Code: "kind", Name: "page.html"},
		{ID: "r3", Code: "empty", Name: "blank.csv"},
		{ID: "r4", Code: "room", Name: "photo.jpg"},
		{ID: "r5", Code: "many", Name: "eleventh.csv"},
		{ID: "r6", Code: "expired", Name: "old.csv"},
		{ID: "r7", Code: "corrupt", Name: ""},
	})
	area := &shareArea{
		API: page.Example(),
		pageMod: func(p *documents.Page) {
			p.Limits = documents.Limits{Bytes: 10_000_000, Files: 10}
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s.WaitFor("refusals cleared", func() bool { _, refused := store.pendingIDs(); return len(refused) == 0 })
	for _, want := range []string{
		"huge.pdf is larger than 10 MB.",
		"page.html is not a kind of file we can read.",
		"There is nothing in blank.csv.",
		"There is not enough room on this device to keep photo.jpg.",
		"Choose at most 10 files at a time.",
		"Shared files are removed after 7 days. old.csv waited too long and was removed from this device.",
		"Files shared to CashFlux could not be read and were removed from this device.",
	} {
		s.WaitFor(want, func() bool { return strings.Contains(s.Text(), want) })
	}
}

func TestSharedDamagedFileShowsPlainErrorAndRemoves(t *testing.T) {
	store := newFakeSharedStore([]page.SharedFile{{ID: "bad1", Name: "broken.pdf", MIME: "application/pdf", Data: []byte("bad")}}, nil)
	area := &shareArea{
		API: page.Example(),
		read: func(context.Context, string, documents.File) (documents.Outcome, error) {
			return documents.Outcome{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "file", Code: documents.ProblemDamaged, Args: []any{"broken.pdf"}}}}
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s.WaitFor("damaged message", func() bool { return strings.Contains(s.Text(), "broken.pdf is damaged.") })
	s.WaitFor("removed after showing error", func() bool { files, _ := store.pendingIDs(); return len(files) == 0 })
}

func TestSharedWaitsBehindAppLockWithoutQueryParam(t *testing.T) {
	locked := rx.New(true)
	store := newFakeSharedStore([]page.SharedFile{{ID: "l1", Name: "receipt.csv", MIME: "text/csv", Data: []byte("a,b\n")}}, nil)
	area := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, _ documents.File) (documents.Outcome, error) {
			return documents.Outcome{ImportID: id}, nil
		},
	}
	gated := gate.Page(gate.Options{Locked: locked.Get}, page.WithShared(store)(area))
	s := webuitest.New(t).Open(t, "/documents", "/documents", gated, mergedCatalog(page.Copy, gate.Copy))
	s.WaitFor("lock screen", func() bool { return strings.Contains(s.Text(), "CashFlux is locked") })
	if store.readCalls.Load() != 0 || store.removeCalls.Load() != 0 || area.reads.Load() != 0 {
		t.Fatal("shared file must not be read or removed while CashFlux is locked")
	}
	locked.Set(false)
	s.WaitFor("shared read after unlock", func() bool { return area.reads.Load() == 1 && store.removeCalls.Load() == 1 })
}

func TestSharedViewerExplainsAndRemoves(t *testing.T) {
	store := newFakeSharedStore([]page.SharedFile{{ID: "v1", Name: "stmt.csv", MIME: "text/csv", Data: []byte("a,b\n")}}, nil)
	area := &shareArea{
		API:     page.Example(),
		pageMod: func(p *documents.Page) { p.CanEdit = false },
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s.WaitFor("viewer message", func() bool {
		return strings.Contains(s.Text(), "Shared files were not added because you can only look at this page, not change it. They were removed from this device.")
	})
	s.WaitFor("removed for viewer", func() bool { files, _ := store.pendingIDs(); return len(files) == 0 })
	if area.reads.Load() != 0 {
		t.Error("viewer must not import shared files")
	}
}

func TestSharedWithoutAccountsWaitsThenImportsWhenAccountExists(t *testing.T) {
	store := newFakeSharedStore([]page.SharedFile{{ID: "a1", Name: "first.csv", MIME: "text/csv", Data: []byte("a,b\n")}}, nil)
	var noAccounts atomic.Bool
	noAccounts.Store(true)
	area := &shareArea{
		API: page.Example(),
		pageMod: func(p *documents.Page) {
			if noAccounts.Load() {
				p.Accounts = nil
			}
		},
		read: func(_ context.Context, id string, _ documents.File) (documents.Outcome, error) {
			return documents.Outcome{ImportID: id}, nil
		},
	}
	s := webuitest.New(t).Open(t, "/documents", "/documents?shared=1", page.WithShared(store)(area), page.Copy)
	s.WaitFor("add account prompt", func() bool { return strings.Contains(s.Text(), "Add an account") })
	if store.readCalls.Load() != 0 || store.removeCalls.Load() != 0 {
		t.Fatal("shared files must stay waiting until an account exists")
	}
	noAccounts.Store(false)
	s2 := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s2.WaitFor("imported after account created", func() bool {
		files, _ := store.pendingIDs()
		return area.reads.Load() == 1 && len(files) == 0
	})
}

func TestSharedTwoWindowsSerializedByLock(t *testing.T) {
	store := newFakeSharedStore([]page.SharedFile{{ID: "w1", Name: "shared.csv", MIME: "text/csv", Data: []byte("a,b\n")}}, nil)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var imports atomic.Int32
	area := &shareArea{
		API: page.Example(),
		read: func(_ context.Context, id string, _ documents.File) (documents.Outcome, error) {
			if imports.Add(1) == 1 {
				entered <- struct{}{}
				<-release
			}
			return documents.Outcome{ImportID: id}, nil
		},
	}
	s1 := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s1.WaitFor("window 1 entered read", func() bool {
		select {
		case <-entered:
			return true
		default:
			return false
		}
	})
	s2 := webuitest.New(t).Open(t, "/documents", "/documents", page.WithShared(store)(area), page.Copy)
	s2.WaitFor("window 2 waiting on lock", func() bool { return store.lockCalls.Load() == 2 })
	close(release)
	s2.WaitFor("window 2 completed read", func() bool { return store.readCalls.Load() == 2 })
	s1.WaitFor("file removed", func() bool { files, _ := store.pendingIDs(); return len(files) == 0 })
	if got := imports.Load(); got != 1 {
		t.Fatalf("expected exactly 1 import across two windows, got %d", got)
	}
}
